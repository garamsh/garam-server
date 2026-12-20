package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000164_RemovesThePCPlaces applies 000164 (ADR-0349, garam
// ADR-0331) over three organizations' installations of
// garam-bot-connector: one that holds only a PC place, one that holds a
// PC place beside a cluster, and one that holds a cluster alone, and
// over an instance of kind `pc` of another app. The PC places go with
// their keys, and so does the installation they alone held; the cluster
// installations, their clusters and the other app's instance stay. The
// way down keeps them removed.
func TestMigration000164_RemovesThePCPlaces(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000164_pc_places_removed")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(163))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	const connector = "grn:root/iam/app/garam-bot-connector"
	installation := func(org, app, slug string) string {
		g := "grn:" + org + "/iam/installation/" + slug
		execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, $2, now(), now()) ON CONFLICT DO NOTHING",
			"grn:root/iam/org/"+org, org)
		execSQL(t, p, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
			VALUES ($1, $2, $3, 'organization', $4, now())`,
			g, "grn:root/iam/org/"+org, app, "grn:"+org+"/iam/user/ada")
		return g
	}
	instance := func(org, inst, id, kind string) string {
		g := "grn:" + org + "/iam/instance/" + id
		execSQL(t, p, `INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, kind)
			VALUES ($1, $2, $3, $4, now(), $5, $6)`,
			g, "grn:root/iam/org/"+org, inst, "grn:"+org+"/iam/user/ada", id, kind)
		execSQL(t, p, `INSERT INTO instance_keys (instance_grn, kid, public_jwk, created_at)
			VALUES ($1, 'k1', '{}', now())`, g)
		return g
	}

	pcOnly := installation("mig164a", connector, "garam-bot-connector")
	pcOnlyPlace := instance("mig164a", pcOnly, "pc1", "pc")
	mixed := installation("mig164b", connector, "garam-bot-connector")
	mixedPlace := instance("mig164b", mixed, "pc2", "pc")
	mixedCluster := instance("mig164b", mixed, "c2", "cluster")
	cluster := installation("mig164c", connector, "garam-bot-connector")
	clusterOnly := instance("mig164c", cluster, "c3", "")
	other := installation("mig164c", "grn:root/iam/app/codehub", "codehub")
	otherPC := instance("mig164c", other, "o3", "pc")

	require.NoError(t, m.Migrate(164))

	exists := func(table, g string) bool {
		return countRows(t, p, "SELECT count(*) FROM "+table+" WHERE grn = '"+g+"'") == 1
	}
	keys := func(g string) int {
		return countRows(t, p, "SELECT count(*) FROM instance_keys WHERE instance_grn = '"+g+"'")
	}
	assert.False(t, exists("instances", pcOnlyPlace), "a PC place goes")
	assert.False(t, exists("instances", mixedPlace), "a PC place beside a cluster goes")
	assert.Zero(t, keys(pcOnlyPlace)+keys(mixedPlace), "a PC place's keys go with it")
	assert.False(t, exists("installations", pcOnly), "the installation only a PC place held goes")
	for name, g := range map[string]string{"mixed": mixed, "cluster": cluster, "other": other} {
		assert.True(t, exists("installations", g), "the %s installation stays", name)
	}
	for name, g := range map[string]string{"cluster beside a PC": mixedCluster, "cluster": clusterOnly, "another app's pc": otherPC} {
		assert.True(t, exists("instances", g), "the %s instance stays", name)
		assert.Equal(t, 1, keys(g), "the %s instance keeps its key", name)
	}
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM apps WHERE grn = $1 AND description NOT LIKE '%PC%'`, connector),
		"the connector's description names no PC")

	require.NoError(t, m.Migrate(163), "000164 rolls back")
	assert.False(t, exists("instances", pcOnlyPlace), "no PC place comes back")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM apps WHERE grn = $1 AND description LIKE '%a PC%'`, connector),
		"the description comes back")
}
