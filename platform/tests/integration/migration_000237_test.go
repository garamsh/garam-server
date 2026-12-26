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

// before237 is a schema at migration 236 holding two records, with its
// migrator.
func before237(t *testing.T, name string) (*migrate.Migrate, *pgxpool.Pool, []actor) {
	t.Helper()
	url := isolatedSchema(t, pool(t), name)
	m, err := migrate.New("file://"+migrationsDir(t), url)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(236))
	p, err := pgxpool.New(context.Background(), url)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	return m, p, connectedActors(t, p, 2)
}

func declared237(t *testing.T, s *botpg.Store, a actor, id, object string) {
	t.Helper()
	o, err := bot.ParseDeclaredObject([]byte(object))
	require.NoError(t, err)
	_, _, err = s.Declare(context.Background(), a.g, id, o)
	require.NoError(t, err)
}

// rewritten237 puts a declaration and its log into the form of the
// earlier release, which no code of this one writes.
func rewritten237(t *testing.T, p *pgxpool.Pool, id, expression string) {
	t.Helper()
	execSQL(t, p, `UPDATE bot_declarations SET object = `+expression+` WHERE id = $1`, id)
	execSQL(t, p, `UPDATE bot_declaration_changes SET object = `+expression+` WHERE declaration_id = $1 AND op = 'apply'`, id)
}

type row237 struct {
	ID         string
	Generation int64
	Object     string
}

func rows237(t *testing.T, p *pgxpool.Pool) []row237 {
	t.Helper()
	rows, err := p.Query(context.Background(),
		`SELECT id, generation, object::text FROM bot_declarations WHERE NOT tombstoned ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var out []row237
	for rows.Next() {
		var r row237
		require.NoError(t, rows.Scan(&r.ID, &r.Generation, &r.Object))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

// admitted237 holds every apply of page to the parser a connector of
// release 0.18.0 reads with.
func admitted237(t *testing.T, page bot.Page) []string {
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

// TestMigration000237_RewritesTheDeclarationsOnceAndBack applies 000237
// over declarations of the earlier release (ADR-0431 decision 1): each
// keeps its identifier and takes its next generation, what a connector
// is then handed is admitted by release 0.18.0, and down and up again
// leave the same objects.
func TestMigration000237_RewritesTheDeclarationsOnceAndBack(t *testing.T) {
	ctx := context.Background()
	m, p, actors := before237(t, "migrate_000237")
	s := botpg.New(p)
	a, b := actors[0], actors[1]
	declared237(t, s, a, "reviewer", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},
			"workspaces":[{"name":"main","template":{"lifetime":"Bot"}},{"name":"files","ref":{"name":"files"}}],
			"permissions":{"tools":[{"name":"other","server":"https://other.example.net/mcp"}]}}}`)
	declared237(t, s, a, "files", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Workspace",
		"metadata":{"namespace":"team-a","name":"files"},"spec":{}}`)
	declared237(t, s, a, "plain", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"plain"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	declared237(t, s, b, "elsewhere", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"elsewhere"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
	rewritten237(t, p, "reviewer", `jsonb_set(jsonb_set(object, '{spec,workspaces,0,template,class}', '"standard"'), '{spec,pool}', '"shared"')`)
	rewritten237(t, p, "files", `jsonb_set(object, '{spec,class}', '"standard"')`)
	rewritten237(t, p, "elsewhere", `jsonb_set(object, '{spec,pool}', '"shared"')`)
	execSQL(t, p, `INSERT INTO bot_reports (instance_grn, observed_at, received_at, report) VALUES ($1, now(), now(),
		'{"objects":[{"kind":"BotPool","name":"a"},{"kind":"Bot","name":"b"},{"kind":"WorkspaceClass","name":"c"}]}')`, a.g.String())
	before := rows237(t, p)
	cursor := page(t, s, a.g, "", 100).Cursor

	require.NoError(t, m.Migrate(237))

	after := rows237(t, p)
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
	assert.ElementsMatch(t, []string{"reviewer", "files"}, admitted237(t, page(t, s, a.g, cursor, 100)),
		"the log hands out what changed")
	assert.ElementsMatch(t, []string{"reviewer", "files", "plain"}, admitted237(t, page(t, s, a.g, "", 100)))
	assert.ElementsMatch(t, []string{"reviewer", "files", "plain", "reviewer", "files"},
		admitted237(t, page(t, s, a.g, "c.0", 100)), "a connector behind in the log reads no removed form")
	assert.ElementsMatch(t, []string{"elsewhere"}, admitted237(t, page(t, s, b.g, "", 100)))
	var kept json.RawMessage
	require.NoError(t, p.QueryRow(ctx, `SELECT report -> 'objects' FROM bot_reports WHERE instance_grn = $1`, a.g.String()).Scan(&kept))
	assert.JSONEq(t, `[{"kind":"Bot","name":"b"}]`, string(kept))

	execSQL(t, p, `UPDATE orgs SET bot_internet = 'listed', bot_hosts = '{a.example.com}' WHERE grn = $1`,
		"grn:root/iam/org/"+a.g.Organization)
	listed := page(t, s, a.g, "", 100)
	admitted237(t, listed)
	for _, c := range listed.Changes {
		assert.NotContains(t, string(c.Object), `"class"`, c.ID)
		assert.NotContains(t, string(c.Object), `"pool"`, c.ID)
		assert.NotContains(t, string(c.Object), "other.example.net", c.ID)
	}

	_, err := p.Exec(ctx, `UPDATE bot_declarations SET object = jsonb_set(object, '{spec,pool}', '"x"') WHERE id = 'plain'`)
	assert.ErrorContains(t, err, "bot_declarations_release_018", "a server of the earlier release stores no old form")

	require.NoError(t, m.Migrate(236), "000237 rolls back")
	for _, r := range rows237(t, p) {
		if r.ID == "reviewer" || r.ID == "files" {
			assert.Contains(t, r.Object, `"class": "standard"`, r.ID)
		}
	}
	require.NoError(t, m.Migrate(237))
	again := rows237(t, p)
	require.Len(t, again, len(after))
	for i, r := range again {
		assert.Equal(t, after[i].ID, r.ID)
		assert.Equal(t, after[i].Object, r.Object, "%s is the same after down and up", r.ID)
	}
}

// What the migration cannot rewrite stops it, by name.
func TestMigration000237_StopsOnWhatItCannotRewrite(t *testing.T) {
	for name, c := range map[string]struct{ schema, expression string }{
		"a live declaration of a removed kind": {"migrate_000237_kind", `jsonb_set(object, '{kind}', '"BotPool"')`},
		"a service with no scope": {"migrate_000237_scope",
			`jsonb_set(object, '{spec,permissions}', '{"services":[{"name":"codehub","server":"https://a.example.com","audience":"codehub"}]}')`},
	} {
		t.Run(name, func(t *testing.T) {
			m, p, actors := before237(t, c.schema)
			declared237(t, botpg.New(p), actors[0], "held-back", `{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
				"metadata":{"namespace":"team-a","name":"held"},
				"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"}}}`)
			rewritten237(t, p, "held-back", c.expression)
			execSQL(t, p, `UPDATE bot_declarations SET kind = object ->> 'kind'`)

			assert.ErrorContains(t, m.Migrate(237), "held-back")
		})
	}
}
