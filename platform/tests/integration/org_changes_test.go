package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	feedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// orgChangesMigration is the migration that makes org_changes.
const orgChangesMigration = 256

// Each row of the four earlier tables is in org_changes once and each
// row of their kinds in org_changes is in its table once, whichever
// release wrote it, and going back and coming up again neither loses
// nor doubles one (ADR-0473 decision 9).
func TestMigrate_OrgChangesAndTheFourTablesStayInStep(t *testing.T) {
	const schema = "migrate_org_changes_test"
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), schema)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	to := func(version uint) {
		t.Helper()
		if err := m.Migrate(version); !errors.Is(err, migrate.ErrNoChange) {
			require.NoError(t, err)
		}
	}
	// back goes to the schema of the release before.
	back := func() {
		t.Helper()
		to(orgChangesMigration)
		require.NoError(t, m.Steps(-1))
	}
	back()
	p := connect(t, databaseURL, nil)
	exec := func(sql string) {
		t.Helper()
		_, err := p.Exec(ctx, sql)
		require.NoError(t, err)
	}
	// What the release before writes.
	exec(`INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:old', 'old', now(), now())`)
	asOld := func() {
		exec(`INSERT INTO audit_connection_events (org_grn, connection, event) VALUES ('grn:old', 'mail', 'reconnect_needed')`)
		exec(`INSERT INTO audit_skill_events (org_grn, page_id, version, event)
			VALUES ('grn:old', '00000000-0000-0000-0000-000000000001', 2, 'applied')`)
		exec(`INSERT INTO audit_bot_reach_changes (org_grn, actor_grn, bot_internet, bot_hosts)
			VALUES ('grn:old', 'grn:someone', 'open', '{}')`)
	}
	asOld()
	to(orgChangesMigration)

	inStep := func(want int) {
		t.Helper()
		for table, events := range map[string]string{
			"audit_change_events":     `'org_created'`,
			"audit_connection_events": `'reconnect_needed', 'disconnected'`,
			"audit_skill_events":      `'skill_applied'`,
			"audit_bot_reach_changes": `'bot_reach_changed'`,
		} {
			var old, changes, linked int
			require.NoError(t, p.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM `+table+`),
				(SELECT count(*) FROM org_changes WHERE event IN (`+events+`)),
				(SELECT count(*) FROM `+table+` o JOIN org_changes c ON c.id = o.org_change_id AND c.old_id = o.id
					WHERE c.event IN (`+events+`))`).Scan(&old, &changes, &linked))
			n := want
			if table == "audit_change_events" {
				n = 1
			}
			assert.Equal(t, []int{n, n, n}, []int{old, changes, linked}, table)
		}
	}
	// Copied by the migration.
	inStep(1)
	// The release before, serving beside this one.
	asOld()
	inStep(2)
	// This release writes org_changes alone.
	exec(`INSERT INTO org_changes (org_grn, event, kind, item, actor_kind) VALUES ('grn:old', 'disconnected', 'connectors', 'mail', 'garam')`)
	exec(`INSERT INTO org_changes (org_grn, event, kind, item, after)
		VALUES ('grn:old', 'skill_applied', 'skills', '00000000-0000-0000-0000-000000000001', '{"version": 3}')`)
	exec(`INSERT INTO org_changes (org_grn, event, kind, item, after)
		VALUES ('grn:old', 'bot_reach_changed', 'organization', 'grn:old', '{"botInternet": "none", "botHosts": ["a.example"]}')`)
	inStep(3)

	// Down: the four hold everything of their kinds. Up again: nothing
	// is copied twice.
	back()
	var held int
	require.NoError(t, p.QueryRow(ctx, `SELECT count(*) FROM audit_connection_events`).Scan(&held))
	assert.Equal(t, 3, held)
	asOld()
	to(orgChangesMigration)
	inStep(4)
}

// A change names whoever the context it was made under names, and
// nobody where it names none; a connection keeps no setting of a
// request before. The tests' setting fails a write nobody is named for.
func TestOrgChanges_NamesWhoActed(t *testing.T) {
	ctx := context.Background()
	pool(t)
	one := func(require_ bool) *pgxpool.Pool {
		return connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
			cfg.MaxConns = 1
			cfg.PrepareConn = orgchange.Prepare
			if require_ {
				cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
			}
		})
	}
	p := one(false)
	group := func(ctx context.Context, p *pgxpool.Pool, slug string) error {
		_, err := p.Exec(ctx, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at)
			VALUES ($1, 'grn:acme', $2, '{}', '{}', now(), now())`, "grn:acme/"+slug, slug)
		return err
	}
	_, err := p.Exec(ctx, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	require.NoError(t, err)

	request := orgchange.With(ctx, orgchange.Act{Operation: "createGroup", Kind: "teams", Tables: []string{"groups"}, Request: "r1"})
	orgchange.By(request, orgchange.Person, "grn:someone", "")
	require.NoError(t, group(request, p, "named"))
	require.NoError(t, group(ctx, p, "unnamed"))

	var rows []string
	require.NoError(t, p.QueryRow(ctx, `SELECT array_agg(concat_ws(' ', coalesce(operation, event), actor_kind, actor_grn, item) ORDER BY id)
		FROM org_changes WHERE org_grn = 'grn:acme'`).Scan(&rows))
	// The write under no context names no operation, so it is no row.
	assert.Equal(t, []string{"org_created unknown grn:acme", "createGroup person grn:someone grn:acme/named"}, rows)

	strict := one(true)
	_, err = strict.Exec(ctx, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:nobody', 'nobody', now(), now())`)
	assert.ErrorContains(t, err, "nobody is set")
	_, err = strict.Exec(orgchange.ByGaram(ctx), `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:ours', 'ours', now(), now())`)
	assert.NoError(t, err)
}

// A skill made by a request is a line of its page, and one made by no
// request is none.
func TestOrgChanges_ASkillMadeIsALine(t *testing.T) {
	ctx := context.Background()
	pool(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	acme := orgRootGRN("acme")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, acme.String())
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	request := orgchange.With(ctx, orgchange.Act{Operation: "createOrgSkill", Kind: "skills", Request: "r1"})
	orgchange.By(request, orgchange.Person, "grn:someone", "")

	made, err := store.CreateSkill(request, acme, "ada", "Refunds")
	require.NoError(t, err)
	_, err = store.CreateSkill(ctx, acme, "ada", "Returns")
	require.NoError(t, err)

	var rows []string
	require.NoError(t, p.QueryRow(ctx, `SELECT array_agg(concat_ws(' ', operation, kind, actor_grn, item) ORDER BY id)
		FROM org_changes WHERE operation IS NOT NULL`).Scan(&rows))
	assert.Equal(t, []string{"createOrgSkill skills grn:someone " + made.ID}, rows)
}

// Of rows a write deletes and inserts again, a line says what came and
// what went, and there is none of what stayed.
func TestOrgChanges_ASetSaysWhatCameAndWent(t *testing.T) {
	ctx := context.Background()
	pool(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	replace := func(request string, repositories ...string) {
		t.Helper()
		rctx := orgchange.With(ctx, orgchange.Act{Operation: "putPlugins", Kind: "organization",
			Tables: []string{"plugin_references"}, Request: request})
		orgchange.By(rctx, orgchange.Person, "grn:someone", "")
		tx, err := p.Begin(rctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(rctx) }()
		_, err = tx.Exec(rctx, `DELETE FROM plugin_references WHERE org_grn = 'grn:acme'`)
		require.NoError(t, err)
		for i, repository := range repositories {
			_, err = tx.Exec(rctx, `INSERT INTO plugin_references (org_grn, repository, position) VALUES ('grn:acme', $1, $2)`,
				repository, i)
			require.NoError(t, err)
		}
		require.NoError(t, tx.Commit(rctx))
	}
	replace("r1", "kept", "removed")
	replace("r2", "kept", "added")

	var lines []string
	require.NoError(t, p.QueryRow(ctx, `SELECT array_agg(concat_ws(' ', request_id, item,
			coalesce(before ->> 'state', '-'), coalesce(after ->> 'state', '-')) ORDER BY request_id, item)
		FROM org_changes WHERE kind = 'organization' AND request_id IN ('r1', 'r2')`).Scan(&lines))
	assert.Equal(t, []string{"r1 kept - present", "r1 removed - present", "r2 added - present", "r2 removed present -"}, lines)
}

// An invitation a request makes and takes back leaves no line, and one
// a person revokes is that person's act, though it had expired.
func TestOrgChanges_InvitationsSayWhatHappened(t *testing.T) {
	ctx := context.Background()
	pool(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	require.NoError(t, userpg.New(p).Create(ctx, user.New(grn.New(grn.RootOwner, user.ServiceType, "ada"), "Ada")))
	invite := func(ctx context.Context, token, lasts string) {
		t.Helper()
		_, err := p.Exec(ctx, `INSERT INTO invitations (token_hash, org_grn, role, created_by, created_at, expires_at)
			VALUES ($1, 'grn:acme', 'member', $2, now(), now() + $3::interval)`,
			token, grn.New(grn.RootOwner, user.ServiceType, "ada").String(), lasts)
		require.NoError(t, err)
	}
	remove := func(ctx context.Context, token string) {
		t.Helper()
		_, err := p.Exec(ctx, `DELETE FROM invitations WHERE token_hash = $1`, token)
		require.NoError(t, err)
	}
	as := func(operation, request string) context.Context {
		rctx := orgchange.With(ctx, orgchange.Act{Operation: operation, Kind: "members",
			Tables: []string{"invitations"}, Request: request})
		orgchange.By(rctx, orgchange.Person, "grn:someone", "")
		return rctx
	}
	create := as("createInvitation", "r1")
	invite(create, "taken-back", "1 hour")
	remove(create, "taken-back")
	invite(ctx, "lapsed", "-1 hour")
	remove(as("revokeInvitation", "r2"), "lapsed")

	var lines []string
	require.NoError(t, p.QueryRow(ctx, `SELECT array_agg(concat_ws(' ', coalesce(operation, event), actor_kind) ORDER BY id)
		FROM org_changes WHERE kind = 'members' AND (request_id IN ('r1', 'r2') OR event = 'invitation_expired')`).Scan(&lines))
	assert.Equal(t, []string{"revokeInvitation person"}, lines)
}

// An organization is deleted with its lines, and each deleted line is
// looked for among those that name it as its undoing: without an index
// that reads the whole table once a line.
func TestOrgChanges_AReferenceToALineIsIndexed(t *testing.T) {
	var unindexed []string
	require.NoError(t, pool(t).QueryRow(context.Background(), `
		SELECT coalesce(array_agg(c.conname::text), '{}') FROM pg_constraint c
		WHERE c.contype = 'f' AND c.confrelid = 'org_changes'::regclass
			AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.conrelid AND i.indkey[0] = c.conkey[1])`).Scan(&unindexed))
	assert.Empty(t, unindexed)
}

// An invitation accepted by the release before while the migration runs
// does not deadlock with it: the two take their locks in one order.
func TestMigrate_OrgChangesWaitsForAnInvitationBeingAccepted(t *testing.T) {
	const schema = "migrate_org_changes_lock_test"
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), schema)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(orgChangesMigration))
	require.NoError(t, m.Steps(-1))
	p := connect(t, databaseURL, nil)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:old', 'old', now(), now())`)
	ada := grn.New(grn.RootOwner, user.ServiceType, "ada").String()
	require.NoError(t, userpg.New(p).Create(ctx, user.New(grn.New(grn.RootOwner, user.ServiceType, "ada"), "Ada")))
	execSQL(t, p, `INSERT INTO invitations (token_hash, org_grn, role, created_by, created_at, expires_at)
		VALUES ('t', 'grn:old', 'member', $1, now(), now() + interval '1 hour')`, ada)

	accept, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = accept.Rollback(ctx) }()
	_, err = accept.Exec(ctx, `UPDATE invitations SET accepted_by = $1, accepted_at = now() WHERE token_hash = 't'`, ada)
	require.NoError(t, err)
	migrated := make(chan error, 1)
	go func() { migrated <- m.Steps(1) }()
	require.Eventually(t, func() bool {
		var waiting bool
		require.NoError(t, p.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			JOIN pg_namespace n ON n.oid = c.relnamespace WHERE NOT l.granted AND n.nspname = $1)`, schema).Scan(&waiting))
		return waiting
	}, 4*time.Second, 10*time.Millisecond, "the migration waits for the acceptance")
	_, err = accept.Exec(ctx, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ('grn:old', $1, 'member', now())`, ada)
	require.NoError(t, err)
	require.NoError(t, accept.Commit(ctx))
	require.NoError(t, <-migrated)
}

// Every write a request makes of an organization names the caller, over
// the server's own routes, on a database that refuses a write nobody is
// named for. A route that changes what it is asked to is one line, with
// the names of the fields it was sent and nothing of their values.
func TestOrgChanges_ARequestNamesItsCaller(t *testing.T) {
	ctx := context.Background()
	fixtures := pool(t)
	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	strict := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.PrepareConn = shipped.PrepareConn
		cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
	})
	acme := orgRootGRN("acme")
	ada, bob := grn.New(grn.RootOwner, user.ServiceType, "ada"), grn.New(grn.RootOwner, user.ServiceType, "bob")
	require.NoError(t, orgpg.New(fixtures).CreateOrg(ctx, org.NewOrganization(acme, "acme")))
	names := map[grn.GRN]string{ada: "ada", bob: "bob"}
	for who, role := range map[grn.GRN]org.Role{ada: org.RoleOwner, bob: org.RoleMember} {
		require.NoError(t, userpg.New(fixtures).Create(ctx, user.New(who, names[who])))
		require.NoError(t, orgpg.New(fixtures).AddMember(ctx, org.NewMembership(acme, who, role)))
	}
	sessions := authnpg.NewSessionStore(fixtures)
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, sessions.Create(ctx, token, authn.NewSession(ada, time.Hour)))
	orgs, users := orgpg.New(strict), userpg.New(strict)
	srv := api.NewServer(users, orgs, botpg.NewExecutionStore(strict), operatorpg.New(strict), nil,
		authnpg.NewSessionStore(strict), nil, nil, nil, nil, newCurrentDecisions(strict),
		cli.NewAuthorityService(strict, newCurrentDecisions(strict)),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithPolicyRelay(&relayed{}).
		WithMemberships(feedpg.NewStore(strict))
	server := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      cli.APIMiddlewares(func(next http.Handler) http.Handler { return next }),
	}))
	t.Cleanup(server.Close)
	var before int64
	require.NoError(t, fixtures.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM org_changes`).Scan(&before))
	do := func(method, path, body string) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		answer, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Less(t, res.StatusCode, 300, "%s %s: %s", method, path, answer)
		return answer
	}

	var group struct {
		Grn string `json:"grn"`
	}
	require.NoError(t, json.Unmarshal(do("POST", "/v1/orgs/acme/groups", `{"name": "ops"}`), &group))
	ops := "/v1/orgs/acme/groups/" + group.Grn[strings.LastIndex(group.Grn, "/")+1:]
	do("POST", ops+"/members", `{"memberGrn": "`+bob.String()+`"}`)
	do("DELETE", ops+"/members/"+url.PathEscape(bob.String()), "")
	// A field the contract does not name is not kept, and fails nothing.
	do("POST", "/v1/orgs/acme/projects", `{"name": "site", "x\u0000": 1, "아무": 2}`)
	do("PATCH", "/v1/orgs/acme/members/"+url.PathEscape(bob.String()), `{"role": "admin"}`)
	do("DELETE", "/v1/orgs/acme/members/"+url.PathEscape(bob.String()), "")

	rows, err := fixtures.Query(ctx, `SELECT operation, actor_kind, actor_grn, coalesce(changed, '{}')
		FROM org_changes WHERE id > $1 ORDER BY id`, before)
	require.NoError(t, err)
	var operations []string
	for rows.Next() {
		var operation, kind, actor string
		var changed []string
		require.NoError(t, rows.Scan(&operation, &kind, &actor, &changed))
		assert.Equal(t, []string{"person", ada.String()}, []string{kind, actor}, operation)
		operations = append(operations, operation)
		if operation == "createProject" {
			assert.Equal(t, []string{"name"}, changed)
		}
		if operation == "updateOrgMember" {
			assert.Equal(t, []string{"role"}, changed)
		}
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{
		"createGroup", "addGroupMember", "removeGroupMember",
		"createProject", "updateOrgMember", "removeOrgMember",
	}, operations)

	// What no one is named for is counted, but not what was carried
	// from the tables before org_changes, which never named them.
	_, err = fixtures.Exec(ctx, `INSERT INTO org_changes (org_grn, actor_kind, event, kind, old_id)
		VALUES ($1, 'unknown', 'changed', 'groups', -1)`, acme.String())
	require.NoError(t, err)
	registry := prometheus.NewRegistry()
	require.NoError(t, orgchange.RegisterMetrics(registry, fixtures))
	var unknown int
	require.NoError(t, fixtures.QueryRow(ctx, `SELECT count(*) FROM org_changes WHERE actor_kind = 'unknown' AND NOT carried`).Scan(&unknown))
	require.Positive(t, unknown)
	assert.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(
		"# HELP "+orgchange.UnknownActorMetric+" Rows of org_changes that name nobody as having made the change.\n"+
			"# TYPE "+orgchange.UnknownActorMetric+" gauge\n"+
			orgchange.UnknownActorMetric+" "+strconv.Itoa(unknown)+"\n"), orgchange.UnknownActorMetric))
}

// A write made with a registered bot's credential or its delegated
// token is the bot's, and the line says whose bot it is (ADR-0473
// decision 9).
func TestOrgChanges_ABotsRequestNamesTheBotAndItsOwner(t *testing.T) {
	ctx := context.Background()
	fixtures := pool(t)
	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	strict := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.PrepareConn = shipped.PrepareConn
		cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
	})
	w := newRegistrationWorld(t, "botchange")
	b := activeRegistration(t, w, w.owner)
	credential := issue(t, w, b)

	decisions := newCurrentDecisions(strict)
	decisions.permit(b.GRN, org.ActionProductManage)
	decisions.permit(w.owner, org.ActionProductManage)
	regs := registrationpg.New(strict, keySpace(t, fixtures))
	orgs, records := orgpg.New(strict), botrecordpg.New(strict)
	issuer, err := identity.NewIssuer(delegatedIdentifier, delegatedKey(t),
		deskOrStored{deskSessions{owner: w.owner}, authnpg.NewSessionStore(fixtures)}, nil,
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)),
		identity.WithBotOwners(regs, orgs, records), identity.WithDevices(apppg.New(fixtures)),
		identity.WithPlacedBots(botpg.New(fixtures, keySpace(t, fixtures))), identity.WithRuns(botrunpg.New(fixtures)))
	require.NoError(t, err)
	srv := api.NewServer(userpg.New(strict), orgs, botpg.NewExecutionStore(strict), operatorpg.New(strict), nil,
		authnpg.NewSessionStore(strict), nil, nil, nil, nil, decisions,
		cli.NewAuthorityService(strict, decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithRegistrations(regs).WithBotRuns(botrunpg.New(strict)).
		WithBotRecords(records, botpg.New(strict, keySpace(t, strict))).
		WithIdentity(issuer).
		WithProducts(productpg.New(strict, keySpace(t, strict)))
	server := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      cli.APIMiddlewares(func(next http.Handler) http.Handler { return next }),
	}))
	t.Cleanup(server.Close)

	const path = "/v1/orgs/botchange/products"
	create := func(name string, authenticate func(*http.Request)) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path,
			strings.NewReader(`{"name": "`+name+`", "manager": "`+w.owner.String()+`"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		authenticate(req)
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		answer, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusCreated, res.StatusCode, "%s", answer)
	}
	create("Widget", func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+credential.Token) })
	create("Gadget", func(req *http.Request) {
		key := dpoptest.NewKey(t)
		issued, err := issuer.IssueDelegation(ctx, identity.Delegation{
			Owner: w.owner, Bot: b.GRN, Scope: []string{org.ActionProductManage},
			ClientID: "grn:botchange/iam/instance/one", SessionID: deskSessionID,
			Audience: delegatedIdentifier, KeyThumbprint: key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime,
		})
		require.NoError(t, err)
		req.Header.Set("Authorization", dpop.TokenType+" "+issued.Token)
		claims := dpoptest.Claims(http.MethodPost, delegatedIdentifier+path, time.Now())
		claims["ath"] = dpop.TokenHash(issued.Token)
		req.Header.Set(dpop.Header, key.Sign(t, key.Header(t), claims))
	})

	var rows []string
	require.NoError(t, fixtures.QueryRow(ctx, `SELECT array_agg(concat_ws(' ', item_name, actor_kind, actor_grn, owner_grn) ORDER BY id)
		FROM org_changes WHERE org_grn = $1 AND operation = 'createProduct'`, w.org.String()).Scan(&rows))
	by := " bot " + b.GRN.String() + " " + w.owner.String()
	assert.Equal(t, []string{"Widget" + by, "Gadget" + by}, rows)
}
