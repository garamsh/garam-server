package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// staffWorld is an organization with a team, a project and a task, whose
// owner and administrator are told what garam's staff may read.
type staffWorld struct {
	registrationWorld
	grants              *staffaccesspg.Store
	team, project, task grn.GRN
}

func newStaffWorld(t *testing.T, name string) staffWorld {
	t.Helper()
	return staffWorldOf(t, newRegistrationWorld(t, name))
}

func staffWorldOf(t *testing.T, r registrationWorld) staffWorld {
	t.Helper()
	ctx := context.Background()
	w := staffWorld{registrationWorld: r, grants: staffaccesspg.New(keySpace(t, r.pool).Scoped(seal.StaffGrants))}
	w.role(t, w.owner, org.RoleOwner)
	w.role(t, w.sender, org.RoleAdmin)
	w.team, w.project = grn.New(w.org.Identifier, org.ServiceTypeGroup, "support"), grn.New(w.org.Identifier, org.ServiceTypeProject, "launch")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(w.team, "Support", w.org)))
	require.NoError(t, w.orgs.CreateProject(ctx, org.NewProject(w.project, "Launch", w.org)))
	made, err := taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks)).
		Make(ctx, w.org, task.Actor{ID: w.owner.String()}, task.Draft{ID: uuid.NewString(), Title: "Slow pages", Assignee: w.sender.String()})
	require.NoError(t, err)
	w.task = grn.New(w.org.Identifier, "task", made.ID)
	execSQL(t, w.pool, `DELETE FROM inbox_rows`)
	return w
}

func (w staffWorld) role(t *testing.T, who grn.GRN, role org.Role) {
	t.Helper()
	execSQL(t, w.pool, `UPDATE org_members SET role = $3 WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), who.String(), string(role))
}

func (w staffWorld) all() []staffaccess.Scope {
	return []staffaccess.Scope{
		{Thing: w.team, Opens: staffaccess.Bots}, {Thing: w.team, Opens: staffaccess.Documents},
		{Thing: w.project, Opens: staffaccess.Documents}, {Thing: w.task, Opens: staffaccess.Task},
	}
}

func (w staffWorld) allow(t *testing.T, by grn.GRN) staffaccess.Grant {
	t.Helper()
	g, err := w.grants.Allow(context.Background(), w.org, by, staffaccess.Request{Reason: "Pages are slow", Days: 3, Scopes: w.all()})
	require.NoError(t, err)
	return g
}

func (w staffWorld) list(t *testing.T) []staffaccess.Grant {
	t.Helper()
	out, err := w.grants.List(context.Background(), w.org, listfilter.Filter{})
	require.NoError(t, err)
	return out
}

// told is who was told what of which grant, the earliest first.
func (w staffWorld) told(t *testing.T) []string {
	t.Helper()
	rows, err := w.pool.Query(context.Background(),
		`SELECT company || ' ' || grn_id(owner_grn) || ' ' || link || ' ' || (link = $2 || of_id) FROM inbox_rows WHERE org_grn = $1 ORDER BY at, owner_grn`,
		w.org.String(), "grn:"+w.org.Identifier+"/iam/staff-grant/")
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

// tells is what told answers where who runs the organization was told
// each of acts, as "act id".
func (w staffWorld) tells(acts ...[2]string) []string {
	var out []string
	for _, a := range acts {
		for _, who := range []grn.GRN{w.owner, w.sender} {
			out = append(out, a[0]+" "+who.Identifier+" grn:"+w.org.Identifier+"/iam/staff-grant/"+a[1]+" true")
		}
	}
	return out
}

func TestStaffGrants_AnOwnerAllowsChangesAndEndsIt(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffallow")
	before := time.Now()

	first := w.allow(t, w.owner)
	changed, err := w.grants.Change(ctx, w.org, w.owner, first.ID, staffaccess.Request{
		Reason: "Only the task now", Days: 7, Scopes: []staffaccess.Scope{{Thing: w.task, Opens: staffaccess.Task}},
	})
	require.NoError(t, err)
	_, err = w.grants.Change(ctx, w.org, w.owner, first.ID, staffaccess.Request{Reason: "again", Days: 1, Scopes: w.all()})
	assert.ErrorIs(t, err, staffaccess.ErrOver)

	assert.Equal(t, 72*time.Hour, first.EndsAt.Sub(first.StartedAt))
	assert.Equal(t, 168*time.Hour, changed.EndsAt.Sub(changed.StartedAt))
	assert.WithinDuration(t, before, first.StartedAt, time.Minute)
	list := w.list(t)
	require.Len(t, list, 2)
	assert.Equal(t, changed.ID, list[0].ID)
	assert.True(t, list[0].Active)
	assert.Nil(t, list[0].EndedAt)
	assert.True(t, list[0].EndedBy.IsZero())
	assert.Equal(t, "Only the task now", list[0].Reason)
	assert.Equal(t, []staffaccess.Scope{{Thing: w.task, Opens: staffaccess.Task}}, list[0].Scopes)
	assert.False(t, list[1].Active)
	assert.NotNil(t, list[1].EndedAt)
	assert.Equal(t, w.owner, list[1].EndedBy)
	assert.Equal(t, "Pages are slow", list[1].Reason)
	assert.ElementsMatch(t, w.all(), list[1].Scopes)

	// Another owner ends it, once.
	w.role(t, w.sender, org.RoleOwner)
	require.NoError(t, w.grants.End(ctx, w.org, w.sender, changed.ID))
	ended := w.list(t)[0]
	assert.False(t, ended.Active)
	assert.Equal(t, w.sender, ended.EndedBy)
	require.NoError(t, w.grants.End(ctx, w.org, w.owner, changed.ID), "one that has ended stays as it is")
	assert.Equal(t, ended, w.list(t)[0])
	assert.Equal(t, w.tells([2]string{"staff_allowed", first.ID}, [2]string{"staff_changed", changed.ID}, [2]string{"staff_ended", changed.ID}), w.told(t))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM staff_grants WHERE position('slow'::bytea IN reason) > 0 OR position('task'::bytea IN reason) > 0`),
		"a reason is kept sealed")

	// A page goes on from the grant before it.
	page, err := w.grants.List(ctx, w.org, listfilter.Filter{Limit: 1})
	require.NoError(t, err)
	require.Len(t, page, 1)
	rest, err := w.grants.List(ctx, w.org, listfilter.Filter{After: listfilter.At(page[0].StartedAt, page[0].ID)})
	require.NoError(t, err)
	require.Len(t, rest, 1)
	assert.Equal(t, first.ID, rest[0].ID)
}

func TestStaffGrants_OneThatEndedByItselfIsOver(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffover")
	g := w.allow(t, w.owner)
	w.age(t, g.ID)

	got := w.list(t)[0]
	assert.False(t, got.Active)
	assert.Nil(t, got.EndedAt, "nobody ended it")
	_, err := w.grants.Change(ctx, w.org, w.owner, g.ID, staffaccess.Request{Reason: "again", Days: 1, Scopes: w.all()})
	assert.ErrorIs(t, err, staffaccess.ErrOver)
	require.NoError(t, w.grants.End(ctx, w.org, w.owner, g.ID))
	assert.Equal(t, got, w.list(t)[0])
	w.role(t, w.owner, org.RoleMember)
	assert.Equal(t, got, w.list(t)[0])
	assert.Equal(t, w.tells([2]string{"staff_allowed", g.ID}), w.told(t))
}

// age makes the grant id four days older, which nothing but a hand on the
// database does.
func (w staffWorld) age(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `UPDATE staff_grants SET started_at = started_at - interval '96 hours', ends_at = ends_at - interval '96 hours' WHERE id = $1`, id)
		return err
	}))
}

// What is not the organization's is not there, and nothing of a grant
// that names it is kept.
func TestStaffGrants_NameOnlyWhatTheOrganizationHas(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffnames")
	other := staffWorldOf(t, registrationWorldIn(t, w.pool, "staffothers"))
	theirs := other.allow(t, other.owner)
	g := w.allow(t, w.owner)
	before := w.list(t)

	for name, scope := range map[string]staffaccess.Scope{
		"another's team":             {Thing: other.team, Opens: staffaccess.Documents},
		"another's project":          {Thing: other.project, Opens: staffaccess.Bots},
		"another's task":             {Thing: grn.New(w.org.Identifier, "task", other.task.Identifier), Opens: staffaccess.Task},
		"a team there is not":        {Thing: grn.New(w.org.Identifier, "group", "gone"), Opens: staffaccess.Documents},
		"a task there is not":        {Thing: grn.New(w.org.Identifier, "task", uuid.NewString()), Opens: staffaccess.Task},
		"a task for its documents":   {Thing: w.task, Opens: staffaccess.Documents},
		"a team as if it was a task": {Thing: w.team, Opens: staffaccess.Task},
		"the organization":           {Thing: w.org, Opens: staffaccess.Documents},
	} {
		r := staffaccess.Request{Reason: "why", Days: 1, Scopes: append(w.all(), scope)}
		_, err := w.grants.Allow(ctx, w.org, w.owner, r)
		assert.ErrorIs(t, err, staffaccess.ErrNoThing, name)
		_, err = w.grants.Change(ctx, w.org, w.owner, g.ID, r)
		assert.ErrorIs(t, err, staffaccess.ErrNoThing, name)
	}
	_, err := w.grants.Change(ctx, w.org, w.owner, theirs.ID, staffaccess.Request{Reason: "why", Days: 1, Scopes: w.all()})
	assert.ErrorIs(t, err, staffaccess.ErrNotFound)
	for _, id := range []string{theirs.ID, uuid.NewString(), "x"} {
		assert.ErrorIs(t, w.grants.End(ctx, w.org, w.owner, id), staffaccess.ErrNotFound)
	}
	assert.Equal(t, before, w.list(t))
	assert.True(t, other.list(t)[0].Active)
	assert.Equal(t, w.tells([2]string{"staff_allowed", g.ID}), w.told(t))
}

func TestStaffGrants_OnlyAnActiveOwnerWritesThem(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffowner")
	g := w.allow(t, w.owner)
	stranger := grnOf("user", "staff-stranger")
	refused := func(who grn.GRN, want error) {
		t.Helper()
		_, err := w.grants.Allow(ctx, w.org, who, staffaccess.Request{Reason: "why", Days: 1, Scopes: w.all()})
		assert.ErrorIs(t, err, want)
		_, err = w.grants.Change(ctx, w.org, who, g.ID, staffaccess.Request{Reason: "why", Days: 1, Scopes: w.all()})
		assert.ErrorIs(t, err, want)
		assert.ErrorIs(t, w.grants.End(ctx, w.org, who, g.ID), want)
	}
	refused(stranger, staffaccess.ErrNotOwner)
	refused(w.sender, staffaccess.ErrNotOwner)
	execSQL(t, w.pool, `UPDATE org_members SET role = 'owner', suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
	refused(w.sender, staffaccess.ErrNotOwner)
	require.Len(t, w.list(t), 1)
	assert.True(t, w.list(t)[0].Active)

	execSQL(t, w.pool, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at) VALUES ($1, 'x', '{}', now() + interval '1 hour')`, w.org.String())
	refused(w.owner, staffaccess.ErrNotFound)
	_, err := w.grants.List(ctx, w.org, listfilter.Filter{})
	assert.ErrorIs(t, err, staffaccess.ErrNotFound)
	_, err = w.pool.Exec(ctx, `INSERT INTO staff_grants (id, org_grn, allowed_by, started_at, ends_at, reason, key_version)
		SELECT gen_random_uuid(), org_grn, allowed_by, now(), now() + interval '24 hours', reason, key_version FROM staff_grants WHERE id = $1`, g.ID)
	assert.ErrorContains(t, err, "is being deleted")
}

// A grant ends at once, and who runs the organization is told, whichever
// way who allowed it stops being an owner who may act.
func TestStaffGrants_EndWithWhoAllowedThem(t *testing.T) {
	for name, leaves := range map[string]string{
		"is an administrator":  `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`,
		"is suspended":         `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		"is no member anymore": `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newStaffWorld(t, "staffleft")
			w.role(t, w.sender, org.RoleOwner)
			over := w.allow(t, w.sender)
			w.age(t, over.ID)
			theirs, mine := w.allow(t, w.sender), w.allow(t, w.owner)
			ended := w.allow(t, w.sender)
			require.NoError(t, w.grants.End(context.Background(), w.org, w.owner, ended.ID))
			execSQL(t, w.pool, `UPDATE org_members SET created_at = now() WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
			require.True(t, slices.ContainsFunc(w.list(t), func(g staffaccess.Grant) bool { return g.ID == theirs.ID && g.Active }), "another change of the row ends nothing")
			execSQL(t, w.pool, `DELETE FROM inbox_rows`)
			before := w.list(t)

			execSQL(t, w.pool, leaves, w.org.String(), w.sender.String())

			after := w.list(t)
			for i, g := range after {
				if g.ID == theirs.ID {
					assert.False(t, g.Active)
					require.NotNil(t, g.EndedAt)
					assert.WithinDuration(t, time.Now(), *g.EndedAt, time.Minute)
					assert.True(t, g.EndedBy.IsZero(), "garam ended it")
					continue
				}
				assert.Equal(t, before[i], g)
				assert.Equal(t, g.ID == mine.ID, g.Active)
			}
			told := w.tells([2]string{"staff_ended", theirs.ID})
			if name != "is an administrator" {
				told = told[:1]
			}
			assert.Equal(t, told, w.told(t))
		})
	}
}

// What a grant opens, and until when, is as its owner allowed it,
// whoever writes to the database by the server's own role.
func TestStaffGrants_TheDatabaseHoldsThem(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffholds")
	g := w.allow(t, w.owner)
	done := w.allow(t, w.owner)
	require.NoError(t, w.grants.End(ctx, w.org, w.owner, done.ID))
	execSQL(t, w.pool, `INSERT INTO staff_reads (org_grn, grant_id, staff_grn, staff_name, item_grn, kind) VALUES ($1, $2, 'grn:root/iam/user/kim', 'Kim', $3, 'task')`,
		w.org.String(), g.ID, w.task.String())
	insert := func(ends string) string {
		return `INSERT INTO staff_grants (id, org_grn, allowed_by, started_at, ends_at, reason, key_version)
			SELECT gen_random_uuid(), org_grn, allowed_by, started_at, ` + ends + `, reason, key_version FROM staff_grants WHERE id = $1`
	}
	for name, statement := range map[string]string{
		"no end":                    insert(`NULL`),
		"never":                     insert(`'infinity'`),
		"a later end":               insert(`started_at + interval '169 hours'`),
		"an end of its own":         insert(`started_at + interval '25 hours'`),
		"an end put off":            `UPDATE staff_grants SET ends_at = started_at + interval '168 hours' WHERE id = $1`,
		"both put off":              `UPDATE staff_grants SET started_at = started_at + interval '24 hours', ends_at = ends_at + interval '24 hours' WHERE id = $1`,
		"somebody else's":           `UPDATE staff_grants SET allowed_by = 'grn:root/iam/user/kim' WHERE id = $1`,
		"ended after its end":       `UPDATE staff_grants SET ended_at = ends_at + interval '1 second' WHERE id = $1`,
		"ended by somebody, or not": `UPDATE staff_grants SET ended_by = allowed_by WHERE id = $1`,
		"a reason in plaintext":     `UPDATE staff_grants SET reason = 'because it is as long as a sealed one is' WHERE id = $1`,
		"begun again":               `UPDATE staff_grants SET ended_at = NULL, ended_by = NULL WHERE id = '` + done.ID + `' AND $1::uuid IS NOT NULL`,
		"deleted":                   `DELETE FROM staff_grants WHERE id = $1`,
		"more opened":               `INSERT INTO staff_grant_scopes (grant_id, thing_grn, opens) VALUES ($1, 'grn:acme/iam/group/board', 'documents')`,
		"something else opened":     `UPDATE staff_grant_scopes SET thing_grn = 'grn:acme/iam/group/board' WHERE grant_id = $1 AND opens = 'task'`,
		"less opened":               `DELETE FROM staff_grant_scopes WHERE grant_id = $1`,
		"a line changed":            `UPDATE staff_reads SET staff_name = 'Lee' WHERE grant_id = $1`,
		"a line deleted":            `DELETE FROM staff_reads WHERE grant_id = $1`,
		"opening what there is not": `WITH g AS (` + insert(`ends_at`) + ` RETURNING id) INSERT INTO staff_grant_scopes SELECT id, 'x', 'chats' FROM g`,
	} {
		_, err := w.pool.Exec(ctx, statement, g.ID)
		assert.Error(t, err, name)
	}
	list := w.list(t)
	assert.True(t, slices.ContainsFunc(list, func(have staffaccess.Grant) bool { return have.ID == g.ID && have.Active }))
	assert.Len(t, list, 2)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM staff_reads WHERE staff_name = 'Kim'`))

	// A reason that does not open keeps no grant from being seen.
	execSQL(t, w.pool, `UPDATE staff_grants SET reason = set_byte(reason, octet_length(reason) - 1, get_byte(reason, octet_length(reason) - 1) # 1) WHERE id = $1`, g.ID)
	spoilt := w.list(t)[1]
	assert.Equal(t, g.ID, spoilt.ID)
	assert.Empty(t, spoilt.Reason)
	assert.True(t, spoilt.Active)
}

func TestStaffGrants_GoWithTheirOrganization(t *testing.T) {
	w := newStaffWorld(t, "staffgone")
	other := staffWorldOf(t, registrationWorldIn(t, w.pool, "staffstays"))
	for _, each := range []staffWorld{w, other} {
		execSQL(t, w.pool, `INSERT INTO staff_reads (org_grn, grant_id, staff_grn, staff_name, item_grn, kind) VALUES ($1, $2, 'grn:root/iam/user/kim', 'Kim', $3, 'task')`,
			each.org.String(), each.allow(t, each.owner).ID, each.task.String())
	}

	require.NoError(t, deleteOrg(context.Background(), w.orgs, w.org))

	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM staff_grants`))
	assert.Equal(t, 4, countRows(t, w.pool, `SELECT count(*) FROM staff_grant_scopes`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM staff_reads`))
	assert.True(t, other.list(t)[0].Active)
}

// TestStaffGrants_OverTheirRoutes has an owner allow, change and end over
// the server's own routes, on a database that refuses a line of the log
// nobody is named for, and reads each act and each answer to garam's
// staff in the organization's records.
func TestStaffGrants_OverTheirRoutes(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffroutes")
	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	strict := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.PrepareConn = shipped.PrepareConn
		cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
	})
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(w.owner, time.Hour)))
	srv := api.NewServer(userpg.New(strict), orgsOn(strict), botpg.NewExecutionStore(strict), operatorpg.New(strict), nil,
		authnpg.NewSessionStore(strict), nil, nil, nil, nil, newCurrentDecisions(strict),
		cli.NewAuthorityService(strict, newCurrentDecisions(strict)),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithStaffGrants(staffaccesspg.New(keySpace(t, strict).Scoped(seal.StaffGrants)))
	server := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      cli.APIMiddlewares(func(next http.Handler) http.Handler { return next }),
	}))
	t.Cleanup(server.Close)
	do := func(method, path, body string, status int) apigen.StaffGrant {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+"/v1/orgs/"+w.org.Identifier+"/staff-grants"+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "garam_session", Value: token})
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		said, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, status, res.StatusCode, "%s %s: %s", method, path, said)
		var out apigen.StaffGrant
		if status < 300 && len(said) > 0 {
			require.NoError(t, json.Unmarshal(said, &out))
		}
		return out
	}

	first := do("POST", "", `{"reason":"Pages are slow","days":1,"groups":[{"group":"support","opens":["documents"]}]}`, http.StatusCreated)
	assert.Equal(t, "Support", *(*first.Groups)[0].Name)
	second := do("PUT", "/"+first.Id, `{"reason":"The task","days":3,"tasks":["`+w.task.Identifier+`"]}`, http.StatusOK)
	do("PUT", "/"+first.Id, `{"reason":"The task","days":3,"tasks":["`+w.task.Identifier+`"]}`, http.StatusConflict)
	do("DELETE", "/"+second.Id, "", http.StatusNoContent)
	do("POST", "", `{"reason":"Theirs","days":3,"groups":[{"group":"nobodys","opens":["documents"]}]}`, http.StatusNotFound)

	rows, err := w.pool.Query(ctx, `SELECT concat_ws(' ', operation, kind, item, actor_kind, grn_id(actor_grn), session_id IS NOT NULL, asked_by IS NULL)
		FROM org_changes WHERE org_grn = $1 AND operation LIKE '%StaffAccess' ORDER BY id`, w.org.String())
	require.NoError(t, err)
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	by := " person " + w.owner.Identifier + " t t"
	assert.Equal(t, []string{
		"allowStaffAccess organization " + first.Id + by,
		"changeStaffAccess organization " + first.Id + by,
		"changeStaffAccess organization " + second.Id + by,
		"endStaffAccess organization " + second.Id + by,
	}, lines)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE concat(before, after) LIKE '%slow%' OR concat(before, after) LIKE '%The task%'`))
}

func TestAccessLog_SaysWhatGaramsStaffRead(t *testing.T) {
	w := newAccessLogWorld(t)
	s := staffWorldOf(t, registrationWorld{pool: w.p, orgs: orgsOn(w.p).WithKeys(keySpace(t, w.p)), org: w.org, owner: w.ada, sender: w.bob})
	execSQL(t, w.p, `DELETE FROM org_changes`)
	g := s.allow(t, w.ada)
	at := time.Now().Add(-time.Minute).Truncate(time.Microsecond)
	for i, read := range []struct {
		name string
		item grn.GRN
		many any
	}{{"Kim", s.team, 3}, {"Lee", s.task, nil}, {"Kim", s.project, nil}} {
		execSQL(t, w.p, `INSERT INTO staff_reads (org_grn, grant_id, staff_grn, staff_name, item_grn, kind, listed, at) VALUES ($1, $2, 'grn:root/iam/user/x', $3, $4, 'x', $5, $6)`,
			w.org.String(), g.ID, read.name, read.item.String(), read.many, at.Add(time.Duration(i)*time.Second))
	}
	lines := func(query url.Values) (out []string) {
		t.Helper()
		status, page := w.get(t, w.ada, query)
		require.Equal(t, http.StatusOK, status)
		for _, l := range page.Lines {
			if l.Kind != apigen.AccessLogKindStaff {
				continue
			}
			assert.Equal(t, apigen.AccessLogActorStaff, l.Who.Kind)
			assert.Nil(t, l.Who.Grn, "who they are beside their name is garam's")
			said := l.Event + " " + *l.Who.Name + " " + l.Item.Grn
			if l.Count != nil {
				said += " of " + string(rune('0'+*l.Count))
			}
			out = append(out, said)
		}
		return out
	}
	project, one, team := "staff.read Kim "+s.project.String(), "staff.read Lee "+s.task.String(), "staff.listed Kim "+s.team.String()+" of 3"
	assert.Equal(t, []string{project, one, team}, lines(nil))
	assert.Equal(t, []string{project, one, team}, lines(url.Values{"kind": {"staff"}}))
	assert.Empty(t, lines(url.Values{"kind": {"organization"}}))
	assert.Empty(t, lines(url.Values{"kind": {"staff"}, "result": {"denied"}}))
	assert.Equal(t, []string{one}, lines(url.Values{"q": {"lee"}}))
	status, page := w.get(t, w.ada, url.Values{"kind": {"staff"}, "pageSize": {"2"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 2)
	assert.Equal(t, []string{team}, lines(url.Values{"kind": {"staff"}, "pageToken": {*page.NextPageToken}}))
	status, _ = w.get(t, w.bob, url.Values{"kind": {"staff"}})
	assert.Equal(t, http.StatusOK, status, "an administrator reads it too")
}

// An owner who is given another role while they allow is no owner once
// the grant is there, and it ends with that.
func TestStaffGrants_NoneOutlivesAnOwnerWhoLeavesMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newStaffWorld(t, "staffrace")
	w.role(t, w.sender, org.RoleOwner)
	waiting := func(want int) {
		t.Helper()
		require.Eventually(t, func() bool {
			return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == want
		}, 10*time.Second, time.Millisecond)
	}
	// The grant stops before what it opens is written.
	held, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `LOCK TABLE staff_grant_scopes IN EXCLUSIVE MODE`)
	require.NoError(t, err)
	made, left := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := w.grants.Allow(ctx, w.org, w.sender, staffaccess.Request{Reason: "why", Days: 1, Scopes: w.all()})
		made <- err
	}()
	waiting(1)
	go func() {
		_, err := w.pool.Exec(ctx, `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.sender.String())
		left <- err
	}()
	waiting(2)
	require.NoError(t, held.Rollback(ctx))

	require.NoError(t, <-made)
	require.NoError(t, <-left)
	list := w.list(t)
	require.Len(t, list, 1)
	assert.False(t, list[0].Active)
	assert.Equal(t, w.tells([2]string{"staff_allowed", list[0].ID}, [2]string{"staff_ended", list[0].ID}), w.told(t))
}
