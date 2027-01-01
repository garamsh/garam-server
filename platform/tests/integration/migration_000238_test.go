package integration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam/bot/api/declaration/v1alpha1/manifest"
)

// before238 is a schema at migration 237 holding two records, with its
// migrator.
func before238(t *testing.T, name string) (*migrate.Migrate, *pgxpool.Pool, []actor) {
	t.Helper()
	url := isolatedSchema(t, pool(t), name)
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(237))
	p, err := pgxpool.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	putWordColumns(t, p)
	orgRow(t, p, orgRootGRN("acme"), "acme")
	records := instancesOf(t, p, connectorIn(t, p, "acme"), 2)
	return m, p, connectedOn(t, p, records)
}

func declared238(t *testing.T, s *botpg.Store, a actor, id, object string) {
	t.Helper()
	o, err := bot.ParseDeclaredObject([]byte(object))
	require.NoError(t, err)
	_, _, err = s.Declare(context.Background(), a.g, id, o)
	require.NoError(t, err)
}

// rewritten238 puts a declaration and its log into the form of the
// earlier release, which no code of this one writes.
func rewritten238(t *testing.T, p *pgxpool.Pool, id, expression string) {
	t.Helper()
	execSQL(t, p, `UPDATE bot_declarations SET object = `+expression+` WHERE id = $1`, id)
	execSQL(t, p, `UPDATE bot_declaration_changes SET object = `+expression+` WHERE declaration_id = $1 AND op = 'apply'`, id)
}

type row238 struct {
	ID         string
	Generation int64
	Object     string
}

func rows238(t *testing.T, p *pgxpool.Pool) []row238 {
	t.Helper()
	rows, err := p.Query(context.Background(),
		`SELECT id, generation, object::text FROM bot_declarations WHERE NOT tombstoned ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var out []row238
	for rows.Next() {
		var r row238
		require.NoError(t, rows.Scan(&r.ID, &r.Generation, &r.Object))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

// admitted238 holds every apply of page to the parser a connector of
// release 0.18.0 reads with.
func admitted238(t *testing.T, page bot.Page) []string {
	t.Helper()
	var ids []string
	for _, c := range page.Changes {
		if c.Op != bot.OpApply {
			continue
		}
		_, err := manifest.Parse(c.Object)
		require.NoError(t, err, "%s: %s", c.ID, c.Object)
		ids = append(ids, c.ID)
	}
	return ids
}

// TestMigration000238_RewritesTheDeclarationsOnceAndBack applies 000238
// over declarations of the earlier release (ADR-0431 decision 1): each
// keeps its identifier and takes its next generation, what a connector
// is then handed is admitted by release 0.18.0, and down and up again
// leave the same objects.
func TestMigration000238_RewritesTheDeclarationsOnceAndBack(t *testing.T) {
	ctx := context.Background()
	m, p, actors := before238(t, "migrate_000238")
	s := botpg.New(p, plainKeySpace(t, p))
	a, b := actors[0], actors[1]
	declared238(t, s, a, "reviewer", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
			"workspaces":[{"name":"main","template":{"lifetime":"Bot"}},{"name":"files","ref":{"name":"files"}}],
			"permissions":{"tools":[{"name":"other","server":"https://other.example.net/mcp"}]}}}`)
	declared238(t, s, a, "files", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",
		"metadata":{"namespace":"team-a","name":"files"},"spec":{}}`)
	declared238(t, s, a, "plain", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"plain"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	declared238(t, s, b, "elsewhere", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"elsewhere"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	declared238(t, s, b, "gone", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"gone"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	rewritten238(t, p, "gone", `jsonb_set(object, '{spec,pool}', '"shared"')`)
	_, err := s.Tombstone(ctx, b.g, "gone")
	require.NoError(t, err)
	rewritten238(t, p, "reviewer", `jsonb_set(jsonb_set(object, '{spec,workspaces,0,template,class}', '"large"'), '{spec,pool}', '"shared"')`)
	rewritten238(t, p, "files", `jsonb_set(object, '{spec,class}', '"fast"')`)
	rewritten238(t, p, "elsewhere", `jsonb_set(object, '{spec,pool}', '"shared"')`)
	execSQL(t, p, `INSERT INTO bot_reports (instance_grn, observed_at, received_at, report) VALUES ($1, now(), now(),
		'{"connector":{"definitions":{"release":"0.18.0"}},"objects":[{"kind":"BotPool","name":"a"},{"kind":"Bot","name":"b"},{"kind":"WorkspaceClass","name":"c"}]}')`, a.g.String())
	before := rows238(t, p)
	cursor := page(t, s, a.g, "", 100).Cursor

	require.NoError(t, m.Migrate(238))

	after := rows238(t, p)
	require.Len(t, after, len(before))
	for i, r := range after {
		assert.Equal(t, before[i].ID, r.ID)
		want := before[i].Generation + 1
		if r.ID == "plain" {
			want = before[i].Generation
		}
		assert.Equal(t, want, r.Generation, "%s takes a generation only where it changes", r.ID)
		for _, removed := range []string{`"class"`, `"pool"`} {
			assert.NotContains(t, r.Object, removed, r.ID)
		}
	}
	assert.ElementsMatch(t, []string{"reviewer", "files"}, admitted238(t, page(t, s, a.g, cursor, 100)),
		"the log hands out what changed")
	assert.ElementsMatch(t, []string{"reviewer", "files", "plain"}, admitted238(t, page(t, s, a.g, "", 100)))
	assert.ElementsMatch(t, []string{"reviewer", "files", "plain", "reviewer", "files"},
		admitted238(t, page(t, s, a.g, "c.0", 100)), "a connector behind in the log reads no removed form")
	assert.ElementsMatch(t, []string{"elsewhere"}, admitted238(t, page(t, s, b.g, "", 100)))
	var kept json.RawMessage
	require.NoError(t, p.QueryRow(ctx, `SELECT report -> 'objects' FROM bot_reports WHERE instance_grn = $1`, a.g.String()).Scan(&kept))
	assert.JSONEq(t, `[{"kind":"Bot","name":"b"}]`, string(kept))

	execSQL(t, p, `UPDATE orgs SET bot_internet = 'listed', bot_hosts = '{a.example.com}' WHERE grn = $1`,
		"grn:root/iam/org/"+a.g.Organization)
	listed := page(t, s, a.g, "", 100)
	admitted238(t, listed)
	for _, c := range listed.Changes {
		assert.NotContains(t, string(c.Object), `"class"`, c.ID)
		assert.NotContains(t, string(c.Object), `"pool"`, c.ID)
		assert.NotContains(t, string(c.Object), "other.example.net", c.ID)
	}

	_, err = p.Exec(ctx, `UPDATE bot_declarations SET object = jsonb_set(object, '{spec,pool}', '"x"') WHERE id = 'plain'`)
	assert.ErrorContains(t, err, "bot_declarations_release_018", "a server of the earlier release stores no old form")

	execSQL(t, p, `UPDATE orgs SET bot_internet = 'open', bot_hosts = '{}'`)
	declared238(t, s, a, "later", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"later"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
			"workspaces":[{"name":"main","template":{"lifetime":"Bot","resources":{"cpu":50}}}],
			"permissions":{"services":[{"name":"codehub","server":"https://a.example.com","audience":"codehub","scope":["iam:bot.read"]}]}}}`)
	declared238(t, s, a, "big", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",
		"metadata":{"namespace":"team-a","name":"big"},"spec":{"resources":{"cpu":50}}}`)

	require.NoError(t, m.Migrate(237), "000238 rolls back")
	down := rows238(t, p)
	objects := map[string]string{}
	for _, r := range down {
		objects[r.ID] = r.Object
	}
	for _, r := range before {
		assert.JSONEq(t, r.Object, objects[r.ID], "%s is what it was", r.ID)
	}
	// What the earlier parser requires of one made since, and refuses.
	assert.Contains(t, objects["later"], `"class": "standard"`)
	assert.Contains(t, objects["big"], `"class": "standard"`)
	for _, id := range []string{"later", "big"} {
		assert.NotContains(t, objects[id], `"resources"`, id)
		assert.NotContains(t, objects[id], `"scope"`, id)
	}
	// The earlier form holds no scope, so a service declared since is
	// taken out before the migration runs again.
	rewritten238(t, p, "later", `object #- '{spec,permissions,services}'`)
	require.NoError(t, m.Migrate(238))
	again := rows238(t, p)
	require.Len(t, again, len(after)+2)
	for _, want := range after {
		for _, r := range again {
			if r.ID == want.ID {
				assert.Equal(t, want.Object, r.Object, "%s is the same after down and up", r.ID)
			}
		}
	}
}

// untouched238 is all the migration writes of p, to hold that a stop
// wrote none of it.
func untouched238(t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	var held []string
	require.NoError(t, p.QueryRow(context.Background(), `SELECT ARRAY[
		(SELECT string_agg(to_jsonb(d)::text, ',' ORDER BY id) FROM bot_declarations d),
		(SELECT string_agg(to_jsonb(c)::text, ',' ORDER BY instance_grn, seq) FROM bot_declaration_changes c),
		(SELECT string_agg(to_jsonb(h)::text, ',' ORDER BY instance_grn) FROM bot_declaration_heads h),
		COALESCE(to_regclass('bot_declarations_before_018')::text, '')]`).Scan(&held))
	return held
}

// earlier238 is a schema at 237 holding one declaration of the earlier
// form, "held-back".
func earlier238(t *testing.T, schema, expression string) (*migrate.Migrate, *pgxpool.Pool, actor) {
	t.Helper()
	m, p, actors := before238(t, schema)
	declared238(t, botpg.New(p, plainKeySpace(t, p)), actors[0], "held-back", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"held"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	rewritten238(t, p, "held-back", expression)
	execSQL(t, p, `UPDATE bot_declarations SET kind = object ->> 'kind'`)
	return m, p, actors[0]
}

func reported238(t *testing.T, p *pgxpool.Pool, a actor, age, connector string) {
	t.Helper()
	execSQL(t, p, `INSERT INTO bot_reports (instance_grn, observed_at, received_at, report)
		VALUES ($1, now(), now() - $2::interval, jsonb_build_object('connector', $3::jsonb, 'objects', '[]'::jsonb))`,
		a.g.String(), age, connector)
}

func deleting238(t *testing.T, p *pgxpool.Pool, a actor) {
	t.Helper()
	execSQL(t, p, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at)
		VALUES ($1, 'x', '{}', now() + interval '1 hour')`, "grn:root/iam/org/"+a.g.Organization)
}

const pooled238 = `jsonb_set(object, '{spec,pool}', '"shared"')`

// What the migration cannot rewrite stops it, by name, with nothing
// written.
func TestMigration000238_StopsOnWhatItCannotRewrite(t *testing.T) {
	for name, c := range map[string]struct {
		schema, expression string
		held               func(t *testing.T, p *pgxpool.Pool, a actor)
		names              func(a actor) string
	}{
		"a live declaration of a removed kind": {schema: "migrate_000238_kind",
			expression: `jsonb_set(object, '{kind}', '"BotPool"')`},
		"a service with no scope": {schema: "migrate_000238_scope",
			expression: `jsonb_set(object, '{spec,permissions}', '{"services":[{"name":"codehub","server":"https://a.example.com","audience":"codehub"}]}')`},
		"an organization being deleted": {schema: "migrate_000238_deleting", expression: pooled238,
			held: deleting238},
		"a connector of an earlier release": {schema: "migrate_000238_earlier", expression: pooled238,
			held: func(t *testing.T, p *pgxpool.Pool, a actor) {
				reported238(t, p, a, "29 days", `{"definitions":{"release":"0.17.0"}}`)
			},
			names: func(a actor) string { return a.g.String() }},
		"a connector naming no release": {schema: "migrate_000238_unnamed", expression: pooled238,
			held:  func(t *testing.T, p *pgxpool.Pool, a actor) { reported238(t, p, a, "1 hour", `{}`) },
			names: func(a actor) string { return a.g.String() }},
	} {
		t.Run(name, func(t *testing.T) {
			m, p, a := earlier238(t, c.schema, c.expression)
			if c.held != nil {
				c.held(t, p, a)
			}
			want := "held-back"
			if c.names != nil {
				want = c.names(a)
			}
			untouched := untouched238(t, p)

			assert.ErrorContains(t, m.Migrate(238), want)
			assert.Equal(t, untouched, untouched238(t, p))
		})
	}
}

// An instance that serves no bot, or whose connector is current, holds
// nothing back.
func TestMigration000238_RewritesPastAnInstanceThatHoldsNothingBack(t *testing.T) {
	for name, c := range map[string]struct{ schema, age, release string }{
		"silent for over 30 days": {"migrate_000238_silent", "31 days", "0.17.0"},
		"at the release":          {"migrate_000238_current", "1 hour", "0.18.0"},
		"past it":                 {"migrate_000238_past", "1 hour", "0.100.0"},
	} {
		t.Run(name, func(t *testing.T) {
			m, p, a := earlier238(t, c.schema, pooled238)
			reported238(t, p, a, c.age, `{"definitions":{"release":"`+c.release+`"}}`)

			require.NoError(t, m.Migrate(238))
			assert.NotContains(t, rows238(t, p)[0].Object, `"pool"`)
		})
	}
}

func TestMigration000238_DownStopsOnAnOrganizationBeingDeleted(t *testing.T) {
	m, p, a := earlier238(t, "migrate_000238_down_deleting", pooled238)
	require.NoError(t, m.Migrate(238))
	deleting238(t, p, a)
	held := rows238(t, p)

	assert.ErrorContains(t, m.Migrate(237), "held-back")
	assert.Equal(t, held, rows238(t, p))
}
