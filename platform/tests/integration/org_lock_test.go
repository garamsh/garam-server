package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	orgdb "github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// heldOrgs has the test database refuse a change of who is in an
// organization, or of what they may do, by a transaction that does not
// hold the organization's lock (ADR-0473 decision 7). It looks at the
// statements sqlc wrote, which begin with their name, so that a test may
// put a row in place by its own SQL. Only the invitations put in are
// looked at: making one also deletes the expired ones of others. What a
// renewal writes of a connection is not: it changes nobody's rights.
const heldOrgs = `
CREATE OR REPLACE FUNCTION test_org_is_held() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb := to_jsonb(COALESCE(NEW, OLD));
    v_org text := COALESCE(v_row->>'org_grn',
        'grn:root/iam/org/' || grn_org(COALESCE(v_row->>'group_grn', v_row->>'project_grn', v_row->>'instance_grn')));
    v_key bigint := hashtextextended(v_org, 0);
BEGIN
    IF current_query() LIKE '-- name:%' AND NOT EXISTS (
        SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()
            AND mode = 'ExclusiveLock' AND granted AND objsubid = 1
            AND classid::bigint = (v_key >> 32) & 4294967295 AND objid::bigint = v_key & 4294967295
    ) THEN
        RAISE EXCEPTION '% of % without the lock of %', TG_OP, TG_TABLE_NAME, v_org;
    END IF;
    RETURN NULL;
END
$$;
DO $$
DECLARE
    v_table text;
BEGIN
    FOREACH v_table IN ARRAY ARRAY['org_members', 'groups', 'group_members', 'group_grants', 'projects', 'project_members',
        'bot_declarations', 'bot_switch_offs', 'connection_allowed_bots', 'org_trust_policies'] LOOP
        EXECUTE format('CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT OR UPDATE OR DELETE ON %I
            FOR EACH ROW EXECUTE FUNCTION test_org_is_held()', v_table);
    END LOOP;
END
$$;
CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT ON invitations
    FOR EACH ROW EXECUTE FUNCTION test_org_is_held();
CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT OR DELETE OR UPDATE OF allow_all_bots, connected_by ON connections
    FOR EACH ROW EXECUTE FUNCTION test_org_is_held();`

// requireHeldOrgs puts heldOrgs in the test database.
func requireHeldOrgs(t testing.TB, url string) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	require.NoError(t, err)
	defer func() { _ = conn.Close(context.Background()) }()
	_, err = conn.Exec(context.Background(), heldOrgs)
	require.NoError(t, err)
}

// lockedOrg is an organization with an owner, a member, a team and a
// project, an invitation nobody has used, a cluster's place with a bot
// declared on it as "rev", and a connection "tracker".
type lockedOrg struct {
	pool                         *pgxpool.Pool
	store                        *orgpg.Store
	org, owner, member, newcomer grn.GRN
	team, project, place         grn.GRN
	invitation                   *org.Invitation
}

func newLockedOrg(t *testing.T) lockedOrg {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	w := lockedOrg{pool: p, store: orgpg.New(p), org: grn.Org("acme")}
	for name, g := range map[string]*grn.GRN{"ada": &w.owner, "ben": &w.member, "cho": &w.newcomer} {
		*g = grn.New(grn.RootOwner, user.ServiceType, name)
		require.NoError(t, userpg.New(p).Create(ctx, user.New(*g, name)))
	}
	require.NoError(t, w.store.CreateOrg(ctx, org.NewOrganization(w.org, "Acme")))
	require.NoError(t, w.store.AddMember(ctx, org.NewMembership(w.org, w.owner, org.RoleOwner)))
	require.NoError(t, w.store.AddMember(ctx, org.NewMembership(w.org, w.member, org.RoleMember)))
	w.team, w.project = grn.New("acme", org.ServiceTypeGroup, "core"), grn.New("acme", org.ServiceTypeProject, "web")
	require.NoError(t, w.store.CreateGroup(ctx, org.NewGroup(w.team, "Core", w.org)))
	require.NoError(t, w.store.CreateProject(ctx, org.NewProject(w.project, "Web", w.org)))
	w.invitation = org.NewInvitation("token-acme", w.org, org.RoleMember, w.owner, time.Now().Add(time.Hour))
	require.NoError(t, w.store.CreateInvitation(ctx, w.invitation))
	w.place = instancesOf(t, p, connectorIn(t, p, "acme"), 1)[0]
	_, _, err := botpg.New(p).Declare(ctx, w.place, "rev", object(t, "reviewer"))
	require.NoError(t, err)
	_, err = connectionpg.New(p).Connect(ctx, w.connection("tracker"), connection.Sealed{AccessToken: []byte("sealed")})
	require.NoError(t, err)
	return w
}

func (w lockedOrg) connection(name string) connection.Record {
	return connection.Record{Org: w.org, Name: name, Provider: "tracker", ConnectedBy: w.owner.String(),
		ConnectedAt: time.Now().UTC(), Status: connection.StatusConnected}
}

// TestOrgStore_ChangesOfOneOrganizationLineUp has somebody hold the lock
// of the organization, and finds each change of it waiting before it holds
// a row: one that held a row by then could wait for the holder in a circle.
func TestOrgStore_ChangesOfOneOrganizationLineUp(t *testing.T) {
	name := "Renamed"
	for what, change := range map[string]func(ctx context.Context, w lockedOrg) error{
		"an update of the organization": func(ctx context.Context, w lockedOrg) error {
			_, err := w.store.UpdateOrg(ctx, w.org, org.Patch{Name: &name})
			return err
		},
		"a member added": func(ctx context.Context, w lockedOrg) error {
			return w.store.AddMember(ctx, org.NewMembership(w.org, w.newcomer, org.RoleMember))
		},
		"a team made": func(ctx context.Context, w lockedOrg) error {
			return w.store.CreateGroup(ctx, org.NewGroup(grn.New("acme", org.ServiceTypeGroup, "ops"), "Ops", w.org))
		},
		"a team's roles": func(ctx context.Context, w lockedOrg) error {
			_, err := w.store.UpdateGroup(ctx, w.team, org.GroupPatch{Roles: []string{"role-member"}})
			return err
		},
		"a grant given": func(ctx context.Context, w lockedOrg) error {
			return w.store.PutGroupGrant(ctx, &org.GroupGrant{Group: w.team, Resource: w.project, Role: org.RoleMember,
				GrantedBy: w.owner, GrantedAt: time.Now().UTC()})
		},
		"a grant taken back": func(ctx context.Context, w lockedOrg) error {
			return w.store.DeleteGroupGrant(ctx, w.team, w.project)
		},
		"a project made": func(ctx context.Context, w lockedOrg) error {
			return w.store.CreateProject(ctx, org.NewProject(grn.New("acme", org.ServiceTypeProject, "app"), "App", w.org))
		},
		"a project's roles": func(ctx context.Context, w lockedOrg) error {
			_, err := w.store.UpdateProject(ctx, w.project, org.ProjectPatch{Roles: []string{"role-member"}})
			return err
		},
		"an invitation made": func(ctx context.Context, w lockedOrg) error {
			return w.store.CreateInvitation(ctx,
				org.NewInvitation("token-new", w.org, org.RoleMember, w.owner, time.Now().Add(time.Hour)))
		},
		"an invitation revoked": func(ctx context.Context, w lockedOrg) error {
			return w.store.RevokeInvitation(ctx, w.org, w.invitation.ID)
		},
		"an invitation accepted": func(ctx context.Context, w lockedOrg) error {
			_, err := w.store.AcceptInvitation(ctx, w.invitation.Token, w.newcomer)
			return err
		},
		"a bot declared": func(ctx context.Context, w lockedOrg) error {
			_, _, err := botpg.New(w.pool).Declare(ctx, w.place, "new", object(t, "new"))
			return err
		},
		"a declaration withdrawn": func(ctx context.Context, w lockedOrg) error {
			_, err := botpg.New(w.pool).Tombstone(ctx, w.place, "rev")
			return err
		},
		"every declaration withdrawn": func(ctx context.Context, w lockedOrg) error {
			return botpg.New(w.pool).TombstoneAll(ctx, w.place)
		},
		"a bot switched off": func(ctx context.Context, w lockedOrg) error {
			_, err := botrecordpg.New(w.pool).SetSwitch(ctx, w.org, bot.BotGRN("acme", "rev"), true)
			return err
		},
		"a connection made": func(ctx context.Context, w lockedOrg) error {
			_, err := connectionpg.New(w.pool).Connect(ctx, w.connection("new"), connection.Sealed{AccessToken: []byte("sealed")})
			return err
		},
		"a connection's bots": func(ctx context.Context, w lockedOrg) error {
			_, err := connectionpg.New(w.pool).SetAllowList(ctx, w.org, "tracker", connection.AllowList{All: true}, w.owner)
			return err
		},
		"a connection ended": func(ctx context.Context, w lockedOrg) error {
			_, err := connectionpg.New(w.pool).Delete(ctx, w.org, "tracker", w.owner)
			return err
		},
		"the trusted signers": func(ctx context.Context, w lockedOrg) error {
			return botpg.New(w.pool).PutTrustPolicy(ctx, w.org, bot.TrustPolicy{RequireSignature: true})
		},
		"no trusted signers": func(ctx context.Context, w lockedOrg) error {
			return botpg.New(w.pool).DeleteTrustPolicy(ctx, w.org)
		},
	} {
		t.Run(what, func(t *testing.T) {
			w := newLockedOrg(t)
			ctx := context.Background()
			if what == "a grant taken back" {
				require.NoError(t, w.store.PutGroupGrant(ctx, &org.GroupGrant{Group: w.team, Resource: w.project,
					Role: org.RoleMember, GrantedBy: w.owner, GrantedAt: time.Now().UTC()}))
			}
			tx, err := w.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(ctx) }()
			require.NoError(t, orgdb.New(tx).LockPages(ctx, w.org.String()))

			done := make(chan error, 1)
			go func() { done <- change(ctx, w) }()
			// A transaction that wrote or locked a row has a number of its
			// own, and one that only read has none.
			var wrote bool
			require.Eventually(t, func() bool {
				err := w.pool.QueryRow(ctx, `SELECT a.backend_xid IS NOT NULL FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
					WHERE l.locktype = 'advisory' AND NOT l.granted AND a.datname = current_database()`).Scan(&wrote)
				return err == nil
			}, 5*time.Second, 10*time.Millisecond, "the change did not wait for the organization")
			assert.False(t, wrote, "the change wrote or locked a row before it held the organization")

			require.NoError(t, tx.Rollback(ctx))
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("the change went on waiting once the organization was free")
			}
		})
	}
}

// The guard of the test database itself: without the lock a change is
// refused, and with it the same one is made.
func TestOrgStore_AChangeWithoutTheLockIsRefusedByTheTestDatabase(t *testing.T) {
	w := newLockedOrg(t)
	ctx := context.Background()
	add := func(q *orgdb.Queries) error {
		_, err := q.AddGroupMember(ctx, orgdb.AddGroupMemberParams{GroupGrn: w.team.String(), MemberGrn: w.member.String()})
		return err
	}
	require.ErrorContains(t, add(orgdb.New(w.pool)), "without the lock of "+w.org.String())
	require.NoError(t, pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		q := orgdb.New(tx)
		if err := q.LockPages(ctx, w.org.String()); err != nil {
			return err
		}
		return add(q)
	}))
}
