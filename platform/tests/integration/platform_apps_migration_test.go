package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000097_ReplacesServicePrincipalsWithInstallations
// applies 000097 over an organization holding the principals of cowork
// and codehub: it holds an installation of each, no principal table is
// left, and cowork's alone feeds the policy service iam:message.send.
// The way down writes the principals back and takes the installations.
func TestMigration000097_ReplacesServicePrincipalsWithInstallations(t *testing.T) {
	const schema = "migrate_000097_apps"
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), schema)
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(96))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	root := orgRootGRN("aged").String()
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'aged', now(), now())", root)
	execSQL(t, p, `INSERT INTO service_principals (grn, org_grn)
		VALUES ('grn:aged/iam/service/cowork', $1), ('grn:aged/iam/service/codehub', $1)`, root)

	require.NoError(t, m.Migrate(97))
	assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM installations
		WHERE org_grn = $1 AND grn IN ('grn:aged/iam/installation/cowork', 'grn:aged/iam/installation/codehub')`, root))
	assert.False(t, tableExists(t, p, schema, "service_principals"))
	sends := `SELECT count(*) FROM policy_entity_state('Iam::Installation', $1), unnest(operations) AS o
		WHERE o = 'iam:message.send'`
	assert.Equal(t, 1, countRows(t, p, sends, "grn:aged/iam/installation/cowork"))
	assert.Zero(t, countRows(t, p, sends, "grn:aged/iam/installation/codehub"))

	require.NoError(t, m.Migrate(96), "000097 rolls back")
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM service_principals WHERE org_grn = $1", root))
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM installations WHERE org_grn = $1", root))
}
