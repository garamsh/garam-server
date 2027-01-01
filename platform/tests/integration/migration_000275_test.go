package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A mark that waits while the migration runs keeps its number, and nothing
// of its organization is told until it was carried. A call of the function
// of before that the migration overtook says no since, and is taken.
func TestMigration000275_AMarkThatWaitsIsCarriedBeforeItsNumberIsTold(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000275_org_marks_carried")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(268))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	const acme = "grn:root/iam/org/acme"
	const waits = `SELECT count(*) FROM org_marks WHERE org_grn = '` + acme + `' AND generation IS NOT NULL`
	mark := func(team string) {
		execSQL(t, p, "SELECT policy_outbox_mark('Iam::Team', $1, $2)", "grn:acme/iam/group/"+team, acme)
	}
	execSQL(t, p, "UPDATE policy_feed SET enabled = true")
	mark("one")
	mark("two")
	execSQL(t, p, "UPDATE org_marks SET generation = NULL, settled_at = now() WHERE entity_id = 'grn:acme/iam/group/two'")

	require.NoError(t, m.Migrate(275))
	assert.Equal(t, 1, countRows(t, p, waits+" AND number = 1 AND since = 1"))
	execSQL(t, p, `INSERT INTO org_marks (org_grn, entity_type, entity_id, number, generation) VALUES ($1, 'Iam::Team', 'overtaken', 2, 1)`, acme)
	mark("one")
	mark("two")
	assert.Equal(t, 1, countRows(t, p, waits+" AND number = 3 AND since = 1"), "the first change of a thing that changed again")
	assert.Equal(t, 1, countRows(t, p, waits+" AND number = 4 AND since = 4"), "one that was carried waits anew")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM org_fences WHERE marks = 4 AND told = 0"))

	require.NoError(t, m.Migrate(268))
	assert.Equal(t, 3, countRows(t, p, waits))
	mark("one")
	assert.Equal(t, 1, countRows(t, p, waits+" AND number = 5"))
	require.NoError(t, m.Migrate(275))
	assert.Equal(t, 3, countRows(t, p, waits+" AND since = 1"))
}
