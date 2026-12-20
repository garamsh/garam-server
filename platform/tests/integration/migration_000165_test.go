package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000165_RemovesTheDefaultCluster applies 000165 (garam
// ADR-0350) over two organizations that hold the default cluster's
// installation and instance, and one that holds an instance of another
// app. The default cluster's app, installations and instances go, with
// the instances' keys, and the record of its operator's table goes; the
// other app's installation and instance stay with their key. The way
// down brings the table back empty.
func TestMigration000165_RemovesTheDefaultCluster(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000165_default_cluster_removed")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(164))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	const defaultCluster = "grn:root/iam/app/garam-default-cluster"
	installation := func(org, app, slug string) string {
		g := "grn:" + org + "/iam/installation/" + slug
		execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, $2, now(), now()) ON CONFLICT DO NOTHING",
			"grn:root/iam/org/"+org, org)
		execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
			VALUES ($1, $2, $3, 'organization', $4, now())`,
			g, "grn:root/iam/org/"+org, app, "grn:"+org+"/iam/user/ada")
		return g
	}
	instance := func(org, inst, id string) string {
		g := "grn:" + org + "/iam/instance/" + id
		execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, kind)
			VALUES ($1, $2, $3, $4, now(), $5, '')`,
			g, "grn:root/iam/org/"+org, inst, "grn:"+org+"/iam/user/ada", id)
		execSQL(t, p, `INSERT INTO instance_keys (instance_grn, kid, public_jwk, created_at)
			VALUES ($1, 'k1', '{}', now())`, g)
		return g
	}

	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM apps WHERE grn = '"+defaultCluster+"'"),
		"the control: 000106 wrote the default cluster's app")
	a := installation("mig165a", defaultCluster, "garam-default-cluster")
	aInstance := instance("mig165a", a, "d1")
	b := installation("mig165b", defaultCluster, "garam-default-cluster")
	bInstance := instance("mig165b", b, "d2")
	other := installation("mig165b", "grn:root/iam/app/codehub", "codehub")
	otherInstance := instance("mig165b", other, "o1")

	require.NoError(t, m.Migrate(165))

	exists := func(table, g string) bool {
		return countRows(t, p, "SELECT count(*) FROM "+table+" WHERE grn = '"+g+"'") == 1
	}
	keys := func(g string) int {
		return countRows(t, p, "SELECT count(*) FROM instance_keys WHERE instance_grn = '"+g+"'")
	}
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM apps WHERE grn = '"+defaultCluster+"'"), "the app goes")
	for name, g := range map[string]string{"a": a, "b": b} {
		assert.False(t, exists("installations", g), "the default cluster's installation %s goes", name)
	}
	for name, g := range map[string]string{"a": aInstance, "b": bInstance} {
		assert.False(t, exists("instances", g), "the default instance %s goes", name)
		assert.Zero(t, keys(g), "its key goes with it")
	}
	assert.True(t, exists("installations", other), "another app's installation stays")
	assert.True(t, exists("instances", otherInstance), "another app's instance stays")
	assert.Equal(t, 1, keys(otherInstance), "and keeps its key")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM pg_tables WHERE tablename = 'default_cluster_operator' AND schemaname = current_schema()"),
		"the operator's table goes")

	require.NoError(t, m.Migrate(164), "000165 rolls back")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM pg_tables WHERE tablename = 'default_cluster_operator' AND schemaname = current_schema()"),
		"the table comes back")
	assert.False(t, exists("instances", aInstance), "no default instance comes back")
}
