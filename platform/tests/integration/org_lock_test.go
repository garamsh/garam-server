package integration_test

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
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
// renewal writes of a connection is not, nor what a machine writes of
// itself, as the spending of a registration token, a use of a key or the
// key an instance registers with: it changes nobody's rights.
const heldOrgs = `
CREATE OR REPLACE FUNCTION test_org_is_held() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb := to_jsonb(COALESCE(NEW, OLD));
    v_org text := COALESCE(v_row->>'org_grn',
        'grn:root/iam/org/' || grn_org(COALESCE(v_row->>'group_grn', v_row->>'project_grn', v_row->>'instance_grn',
            v_row->>'operator_grn', v_row->>'app_grn', v_row->>'seat_grn')));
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
        'bot_declarations', 'bot_switch_offs', 'connection_allowed_bots', 'org_trust_policies',
        'installations', 'instances', 'app_keys', 'operators', 'operator_delegations',
        'bot_seats', 'bot_seat_rights', 'bot_seat_teams', 'org_skills', 'org_skill_versions'] LOOP
        EXECUTE format('CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT OR UPDATE OR DELETE ON %I
            FOR EACH ROW EXECUTE FUNCTION test_org_is_held()', v_table);
    END LOOP;
END
$$;
CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT OR DELETE OR UPDATE OF revoked_at, retires_at ON operator_keys
    FOR EACH ROW EXECUTE FUNCTION test_org_is_held();
CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT OR DELETE OR UPDATE OF state, seat_grn, owner_grn ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION test_org_is_held();
CREATE OR REPLACE TRIGGER test_org_is_held AFTER INSERT ON instance_registration_tokens
    FOR EACH ROW EXECUTE FUNCTION test_org_is_held();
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
// declared on it as "rev", a connection "tracker", an app of its own that
// is installed, with a key, an operator with a key and a delegation, and
// orgSeats.
type lockedOrg struct {
	pool                         *pgxpool.Pool
	store                        *orgpg.Store
	org, owner, member, newcomer grn.GRN
	team, project, place         grn.GRN
	invitation                   *org.Invitation
	reports                      *app.App
	installed, connector         *app.Installation
	appKey                       string
	hosted, manager              grn.GRN
	operatorKey                  operator.Key
	delegation                   *operator.Grant
	orgSeats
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
	w.connector = connectorIn(t, p, "acme")
	w.place = instancesOf(t, p, w.connector, 1)[0]
	_, _, err := botpg.New(p, keySpace(t, p)).Declare(ctx, w.place, "rev", object(t, "reviewer"))
	require.NoError(t, err)
	_, err = connectionpg.New(p).Connect(ctx, w.connection("tracker"), connection.Sealed{AccessToken: []byte("sealed")})
	require.NoError(t, err)

	apps, key := apppg.New(p), connectorKeys(t)[0]
	w.reports, err = app.NewApp(w.org, app.Registration{Slug: "reports", Name: "Reports", Instances: app.InstancesMany}, grn.Actions())
	require.NoError(t, err)
	w.reports, err = apps.CreateApp(ctx, w.reports)
	require.NoError(t, err)
	w.installed = install(t, apps, "acme", w.reports)
	_, err = apps.AddAppKey(ctx, w.reports.GRN, key)
	require.NoError(t, err)
	require.NoError(t, apps.BindKey(ctx, w.place, key, nil))
	w.appKey = key.KID()
	operators := operatorpg.New(p)
	w.hosted, w.manager = register(t, operators, "hosted"), register(t, operators, "manager")
	w.operatorKey, err = operators.IssueKey(ctx, firstKey(t, w.hosted, w.owner), operator.KeyRotationFirst)
	require.NoError(t, err)
	w.delegation, _, err = operators.WriteGrant(ctx, w.delegate(t, "first", nil), "grant-1")
	require.NoError(t, err)
	w.addSeats(t)
	return w
}

// issuedKey is a new key of an operator, which somebody issues.
// firstKeys keeps the key newLockedOrg gives its operator, by whose it is
// and who asked. Making an RSA pair of the issued size was most of what
// building the organization cost, and one pair serves them all: each
// test starts from emptied tables.
var firstKeys sync.Map

func firstKey(t *testing.T, of, by grn.GRN) *operator.IssuedKey {
	t.Helper()
	whose := of.String() + " " + by.String()
	if k, ok := firstKeys.Load(whose); ok {
		return k.(*operator.IssuedKey)
	}
	k, _ := firstKeys.LoadOrStore(whose, issuedKey(t, of, by))
	return k.(*operator.IssuedKey)
}

func issuedKey(t *testing.T, of, by grn.GRN) *operator.IssuedKey {
	t.Helper()
	k, err := operator.NewIssuedKey(of, by)
	require.NoError(t, err)
	return k
}

// delegate is a write of a delegation of the hosted operator, over the
// one it replaces.
func (w lockedOrg) delegate(t *testing.T, request string, over *operator.GrantID) operator.GrantWrite {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	terms, err := operator.ParseGrantTerms(w.org, w.hosted, []string{w.manager.String()},
		[]string{string(operator.OperationBotCreate)}, now.Add(time.Hour), now)
	require.NoError(t, err)
	return operator.GrantWrite{Org: w.org, Operator: w.hosted, RequestID: operator.RequestID(request),
		Expected: over, Terms: terms, Actor: w.owner, Now: now}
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
	changes := map[string]func(ctx context.Context, w lockedOrg) error{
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
			_, _, err := botpg.New(w.pool, keySpace(t, w.pool)).Declare(ctx, w.place, "new", object(t, "new"))
			return err
		},
		"a declaration withdrawn": func(ctx context.Context, w lockedOrg) error {
			_, err := botpg.New(w.pool, keySpace(t, w.pool)).Tombstone(ctx, w.place, "rev")
			return err
		},
		"every declaration withdrawn": func(ctx context.Context, w lockedOrg) error {
			return botpg.New(w.pool, keySpace(t, w.pool)).TombstoneAll(ctx, w.place)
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
			return botpg.New(w.pool, keySpace(t, w.pool)).PutTrustPolicy(ctx, w.org, bot.TrustPolicy{RequireSignature: true})
		},
		"an app made": func(ctx context.Context, w lockedOrg) error {
			a, err := app.NewApp(w.org, app.Registration{Slug: "charts", Name: "Charts", Instances: app.InstancesOne}, grn.Actions())
			if err != nil {
				return err
			}
			_, err = apppg.New(w.pool).CreateApp(ctx, a)
			return err
		},
		"an app changed": func(ctx context.Context, w lockedOrg) error {
			_, err := apppg.New(w.pool).ChangeApp(ctx, w.reports.GRN, false, func(*app.App) error { return nil })
			return err
		},
		"an app deleted": func(ctx context.Context, w lockedOrg) error {
			return apppg.New(w.pool).DeleteApp(ctx, w.reports.GRN)
		},
		"an app's key added": func(ctx context.Context, w lockedOrg) error {
			_, err := apppg.New(w.pool).AddAppKey(ctx, w.reports.GRN, connectorKeys(t)[1])
			return err
		},
		"an app's key withdrawn": func(ctx context.Context, w lockedOrg) error {
			return apppg.New(w.pool).DeleteAppKey(ctx, w.reports.GRN, w.appKey)
		},
		"an installation's actions": func(ctx context.Context, w lockedOrg) error {
			return apppg.New(w.pool).SetAcceptedActions(ctx, w.installed.GRN, nil)
		},
		"an installation ended": func(ctx context.Context, w lockedOrg) error {
			_, err := apppg.New(w.pool).DeleteInstallation(ctx, w.installed.GRN, app.EndedByItsOrganization)
			return err
		},
		"an instance made": func(ctx context.Context, w lockedOrg) error {
			i, err := app.NewInstance(w.installed, w.owner, app.DetailsPatch{})
			if err != nil {
				return err
			}
			_, err = apppg.New(w.pool).CreateInstance(ctx, i)
			return err
		},
		"an instance renamed": func(ctx context.Context, w lockedOrg) error {
			_, err := apppg.New(w.pool).UpdateInstance(ctx, w.place, app.DetailsPatch{})
			return err
		},
		"an instance deleted": func(ctx context.Context, w lockedOrg) error {
			return apppg.New(w.pool).DeleteInstance(ctx, w.place)
		},
		"a registration token issued": func(ctx context.Context, w lockedOrg) error {
			_, err := apppg.New(w.pool).IssueRegistrationToken(ctx, w.place, "hash", time.Minute)
			return err
		},
		"an instance's key withdrawn": func(ctx context.Context, w lockedOrg) error {
			return apppg.New(w.pool).RevokeKey(ctx, w.place, w.appKey)
		},
		"an operator registered": func(ctx context.Context, w lockedOrg) error {
			o, err := operator.New(w.org, "new", w.owner, operator.DetailsPatch{})
			if err != nil {
				return err
			}
			_, err = operatorpg.New(w.pool).Register(ctx, o)
			return err
		},
		"an operator's manager": func(ctx context.Context, w lockedOrg) error {
			_, err := operatorpg.New(w.pool).SetManager(ctx, w.hosted, w.manager)
			return err
		},
		"an operator renamed": func(ctx context.Context, w lockedOrg) error {
			_, err := operatorpg.New(w.pool).UpdateDetails(ctx, w.hosted, operator.DetailsPatch{})
			return err
		},
		"an operator's endpoint": func(ctx context.Context, w lockedOrg) error {
			_, err := operatorpg.New(w.pool).SetControlEndpoint(ctx, w.hosted, nil)
			return err
		},
		"an operator deleted": func(ctx context.Context, w lockedOrg) error {
			return operatorpg.New(w.pool).Delete(ctx, w.hosted)
		},
		"an operator's key issued": func(ctx context.Context, w lockedOrg) error {
			_, err := operatorpg.New(w.pool).IssueKey(ctx, issuedKey(t, w.hosted, w.owner), operator.KeyRotationPlanned)
			return err
		},
		"an operator's key withdrawn": func(ctx context.Context, w lockedOrg) error {
			return operatorpg.New(w.pool).RevokeKey(ctx, w.hosted, w.operatorKey.KID)
		},
		"a delegation given": func(ctx context.Context, w lockedOrg) error {
			_, _, err := operatorpg.New(w.pool).WriteGrant(ctx, w.delegate(t, "second", &w.delegation.ID), "grant-2")
			return err
		},
		"a delegation ended": func(ctx context.Context, w lockedOrg) error {
			return operatorpg.New(w.pool).EndGrant(ctx, w.org, w.hosted, w.delegation.ID, time.Now())
		},
		"no trusted signers": func(ctx context.Context, w lockedOrg) error {
			return botpg.New(w.pool, keySpace(t, w.pool)).DeleteTrustPolicy(ctx, w.org)
		},
	}
	maps.Copy(changes, seatChanges)
	for what, change := range changes {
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
