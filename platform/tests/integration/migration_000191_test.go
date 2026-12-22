package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000191_TakesTheIdentifiersThereAre holds what the upgrade
// takes: the identifier of every operator there is, and every operator
// identifier another row names.
func TestMigration000191_TakesTheIdentifiersThereAre(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000191")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(190))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	of := func(id string) string { return "grn:mig191/iam/operator/" + id }
	const org, ada = "grn:root/iam/org/mig191", "grn:root/iam/user/ada"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig191', now(), now())`, org)
	execSQL(t, p, `INSERT INTO operators (grn, org_grn, registered_by, created_at, name, manager_grn)
		VALUES ($1, $2, $3, now(), 'here', $4)`, of("here"), org, ada, of("managing"))
	execSQL(t, p, `INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, created_at)
		VALUES (gen_random_uuid(), $1, $2, 'k', 'hi', now())`, of("addressed"), ada)
	execSQL(t, p, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
		VALUES ($1, $2, $3, false, 'hi')`, org, of("sending"), ada)

	require.NoError(t, m.Migrate(191))

	rows, err := p.Query(ctx, `SELECT grn FROM operator_identifiers`)
	require.NoError(t, err)
	var taken []string
	for rows.Next() {
		var g string
		require.NoError(t, rows.Scan(&g))
		taken = append(taken, g)
	}
	require.NoError(t, rows.Err())
	assert.ElementsMatch(t, []string{of("here"), of("managing"), of("addressed"), of("sending")}, taken)
}
