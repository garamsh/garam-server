package integration_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestDefaultCluster_EveryOrganizationHoldsItsOwnInstance holds
// ADR-0246 decision 1 at the store where the deployment turned the
// default cluster on: creating an organization writes an installation
// of garam-default-cluster and one instance of it, each organization
// its own, beside its automatic installations.
func TestDefaultCluster_EveryOrganizationHoldsItsOwnInstance(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p).WithDefaultCluster(true)
	apps := apppg.New(p)
	for _, slug := range []string{"acme", "globex"} {
		require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN(slug), slug)))
	}

	instances := map[string]grn.GRN{}
	for _, slug := range []string{"acme", "globex"} {
		installation := installationOf(slug, defaultClusterSlug)
		rows, err := apps.ListInstances(ctx, installation)
		require.NoError(t, err)
		require.Len(t, rows, 1, "one instance for each organization")
		assert.Equal(t, slug, rows[0].GRN.Organization)
		instances[slug] = rows[0].GRN
	}
	assert.NotEqual(t, instances["acme"], instances["globex"])

	// The connector's own installation is the organization's to make.
	rows, err := apps.ListInstallations(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	var slugs []string
	for _, i := range rows {
		slugs = append(slugs, i.GRN.Identifier)
	}
	assert.ElementsMatch(t, []string{codehubSlug, defaultClusterSlug}, slugs)
}

// TestDefaultCluster_ABotPlacedOnItsInstanceExchangesAToken holds
// ADR-0246 decision 1: a Bot declaration placed on the default
// cluster's instance mints its bot token. Nothing is counted for it
// (ADR-0326).
func TestDefaultCluster_ABotPlacedOnItsInstanceExchangesAToken(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p).WithDefaultCluster(true)
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(orgRootGRN("acme"), "acme")))
	rows, err := apppg.New(p).ListInstances(ctx, installationOf("acme", defaultClusterSlug))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	a := connectedOn(t, p, []grn.GRN{rows[0].GRN})[0]

	s := botpg.New(p)
	_, _, err = s.Declare(ctx, a.g, "reviewer", object(t, "reviewer"))
	require.NoError(t, err)
	require.NoError(t, a.mint(ctx, s, "reviewer", "garam_bt_default_cluster"))
	assert.Equal(t, []string{app.HashSecret("garam_bt_default_cluster")}, botTokenHashes(t, p))
}

// TestDefaultCluster_OffAnOrganizationRunsItsBotsOnItsRegisteredClusterAlone
// holds ADR-0325 decision 1 at the store: with the default cluster off,
// as a deployment that sets no GARAM_DEFAULT_CLUSTER runs it, creating
// an organization writes no installation of garam-default-cluster and no
// instance of it, so the one place its bots run is a cluster it
// registered, where a declaration is placed and its bot token minted.
// The same organization written with it on is the control.
func TestDefaultCluster_OffAnOrganizationRunsItsBotsOnItsRegisteredClusterAlone(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	apps := apppg.New(p)
	require.NoError(t, orgpg.New(p).WithDefaultCluster(true).CreateOrg(ctx, org.NewOrganization(orgRootGRN("globex"), "globex")))
	on, err := apps.ListInstances(ctx, installationOf("globex", defaultClusterSlug))
	require.NoError(t, err)
	require.Len(t, on, 1, "the control: on, the organization holds its default instance")

	require.NoError(t, orgpg.New(p).CreateOrg(ctx, org.NewOrganization(orgRootGRN("acme"), "acme")))
	installed, err := apps.ListInstallations(ctx, orgRootGRN("acme"))
	require.NoError(t, err)
	var slugs []string
	for _, i := range installed {
		slugs = append(slugs, i.GRN.Identifier)
	}
	assert.Equal(t, []string{codehubSlug}, slugs, "off, the default cluster is not installed")
	none, err := apps.ListInstances(ctx, installationOf("acme", defaultClusterSlug))
	require.NoError(t, err)
	assert.Empty(t, none, "off, no default instance")

	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	i, err := app.NewInstallation(orgRootGRN("acme"), connector, scopedGRN("acme", "user", "ada"), app.Scope{})
	require.NoError(t, err)
	own, err := apps.CreateInstallation(ctx, i)
	require.NoError(t, err)
	registered := instancesOf(t, p, own, 1)
	a := connectedOn(t, p, registered)[0]
	s := botpg.New(p)
	_, _, err = s.Declare(ctx, a.g, "reviewer", object(t, "reviewer"))
	require.NoError(t, err)
	require.NoError(t, a.mint(ctx, s, "reviewer", "garam_bt_registered_cluster"))
	assert.Equal(t, []string{app.HashSecret("garam_bt_registered_cluster")}, botTokenHashes(t, p))
}

// TestDefaultCluster_TheMigrationGivesAnExistingOrganizationTheSame
// runs migration 000106 over a database holding two organizations made
// before it, and holds that each gains the installation and one
// instance a new organization is written with, and that an installation
// it already held is left as it was.
func TestDefaultCluster_TheMigrationGivesAnExistingOrganizationTheSame(t *testing.T) {
	const schema = "default_cluster_migration_test"
	ctx := context.Background()
	p := pool(t)
	databaseURL := isolatedSchema(t, p, schema)

	before, after := t.TempDir(), t.TempDir()
	files, err := filepath.Glob("../../migrations/*.sql")
	require.NoError(t, err)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		name := filepath.Base(f)
		writeMigration(t, after, name, string(raw))
		if name < "000106_" {
			writeMigration(t, before, name, string(raw))
		}
	}
	require.NoError(t, runMigrate(t, before, databaseURL))

	for _, slug := range []string{"acme", "globex"} {
		_, err := p.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.orgs (grn, name, created_at, updated_at)
			VALUES ($1, $2, now(), now())`, schema), orgRootGRN(slug).String(), slug)
		require.NoError(t, err)
	}
	// An organization's own installation of the connector, made before.
	own := installationOf("acme", connectorSlug).String()
	_, err = p.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.installations (grn, org_grn, app_grn, scope, created_by, created_at)
		VALUES ($1, $2, 'grn:root/iam/app/garam-bot-connector', 'organization', $3, now())`, schema),
		own, orgRootGRN("acme").String(), scopedGRN("acme", "user", "ada").String())
	require.NoError(t, err)
	count := func(where string, args ...any) int {
		var n int
		require.NoError(t, p.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM %s.installations WHERE `, schema)+where, args...).Scan(&n))
		return n
	}
	require.Zero(t, count(`app_grn = 'grn:root/iam/app/garam-default-cluster'`), "the control: none before the migration")

	require.NoError(t, runMigrate(t, after, databaseURL))

	for _, slug := range []string{"acme", "globex"} {
		var installations, instances int
		require.NoError(t, p.QueryRow(ctx, fmt.Sprintf(`
			SELECT count(DISTINCT n.grn), count(i.grn)
			FROM %[1]s.installations n LEFT JOIN %[1]s.instances i ON i.installation_grn = n.grn
			WHERE n.org_grn = $1 AND n.app_grn = 'grn:root/iam/app/garam-default-cluster'`, schema),
			orgRootGRN(slug).String()).Scan(&installations, &instances))
		assert.Equal(t, 1, installations, slug)
		assert.Equal(t, 1, instances, slug)
	}
	assert.Equal(t, 1, count(`grn = $1 AND created_by = $2`, own, scopedGRN("acme", "user", "ada").String()),
		"the organization's own installation of the connector is unchanged")
}
