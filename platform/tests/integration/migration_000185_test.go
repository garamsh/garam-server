package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestMigration000185_APageKeepsItsPastAndIsReadBackFromTheUpgradeOn
// applies 000185 to a page edited live before it: its version and its
// body stand, what is written after is taken back to there, a take-back
// that reaches further is refused rather than guessed, and the way down
// leaves the page and its versions to the older release.
func TestMigration000185_APageKeepsItsPastAndIsReadBackFromTheUpgradeOn(t *testing.T) {
	const page, ada = "b0000000-0000-0000-0000-000000000185", "grn:root/iam/user/ada"
	databaseURL := isolatedSchema(t, pool(t), "migrate_000185")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(180))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	engine := yjsEngine(t)
	state, err := document.Seed(engine, "before\n")
	require.NoError(t, err)
	doc, err := engine.Open(state)
	require.NoError(t, err)
	defer doc.Close()
	update, err := doc.Edit([]document.Op{{Insert: "just "}})
	require.NoError(t, err)
	org := grn.Org("mig185")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig185', now(), now())`, org.String())
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, kind, body, author_grn, editor_grn, size, position, version)
		VALUES ($1, $2, 'Plans', 'page', E'just before\n', $3, $3, 0, 'a', 3)`, page, org.String(), ada)
	for v, body := range map[int]string{1: "before\n", 3: "just before\n"} {
		execSQL(t, p, `INSERT INTO cowork_node_versions (node_id, version, kind, title, body, properties, editor_grn, size, at)
			VALUES ($1, $2, 'live', 'Plans', $3, '{}', $4, 0, now() - interval '1 hour')`, page, v, body, ada)
	}
	execSQL(t, p, `INSERT INTO cowork_live_states (node_id, state, revision) VALUES ($1, $2, 4)`, page, state)
	execSQL(t, p, `INSERT INTO cowork_live_updates (node_id, revision, data, editor_grn) VALUES ($1, 5, $2, $3)`, page, update, ada)

	// The store seals what it writes, which 000186 made room for, and
	// keeps the tasks of 000187.
	require.NoError(t, m.Migrate(187))
	store := documentpg.New(p, engine, spaceKeys(t))
	ctx := t.Context()
	may := liveWorld{store: store, w: registrationWorld{org: org, pool: p}}
	countedBytes(t, may, "the pages from before")
	body := "just before\nafter\n"
	_, err = store.ChangeNode(ctx, org, ada, page, document.NodeChange{Body: &body, Version: 3})
	require.NoError(t, err)
	body = "just before\nafter\nmore\n"
	_, err = store.ChangeNode(ctx, org, ada, page, document.NodeChange{Body: &body, Version: 4})
	require.NoError(t, err)
	versions, err := store.Versions(ctx, org, page, "")
	require.NoError(t, err)
	require.Len(t, versions, 3, "the versions before the upgrade take nothing in")
	fourth, err := store.Version(ctx, org, page, "", 4)
	require.NoError(t, err)
	assert.Equal(t, "just before\nafter\n", fourth.Body)

	_, _, err = may.takeBack(t, ada, page, document.TakeBack{Principal: ada, Since: 1})
	require.ErrorIs(t, err, document.ErrHistory)
	_, _, err = may.takeBack(t, ada, page, document.TakeBack{Principal: ada, Since: 3})
	require.NoError(t, err)
	n, err := store.Node(ctx, org, page)
	require.NoError(t, err)
	assert.Equal(t, "just before\n", n.Body)
	_, err = may.revert(t, ada, page, document.Revert{Version: 1})
	require.NoError(t, err, "a version kept before it is reverted to")

	countedBytes(t, may, "what is written after")

	require.NoError(t, store.Unseal(ctx))
	require.NoError(t, m.Migrate(180))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE body = E'before\n'`))
	assert.Equal(t, 5, countRows(t, p, `SELECT count(*) FROM cowork_node_versions`))
}
