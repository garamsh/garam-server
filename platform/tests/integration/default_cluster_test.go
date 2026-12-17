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

// TestDefaultCluster_EveryOrganizationHoldsItsOwnMeteredInstance holds
// ADR-0246 decision 1 at the store: creating an organization writes an
// installation of garam-default-cluster and one metered instance of it,
// each organization its own, beside its automatic installations.
func TestDefaultCluster_EveryOrganizationHoldsItsOwnMeteredInstance(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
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

		var metered bool
		require.NoError(t, p.QueryRow(ctx, `SELECT metered FROM instances WHERE grn = $1`, rows[0].GRN.String()).Scan(&metered))
		assert.True(t, metered, "the default cluster is the one counted")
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

// TestDefaultCluster_ABotPlacedOnItsInstanceExchangesATokenAndCounts
// holds ADR-0246 decision 1 with ADR-0237: a Bot declaration placed on
// the default cluster's instance mints its bot token, and the bot-hour
// it is admitted for is counted for the organization.
func TestDefaultCluster_ABotPlacedOnItsInstanceExchangesATokenAndCounts(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	orgs := orgpg.New(p)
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

	admission, err := s.Admit(ctx, a.g, 2)
	require.NoError(t, err)
	assert.True(t, admission.Metered, "the default cluster is the one counted")
	assert.True(t, admission.Granted)
	assert.Equal(t, 1, admission.Hours)
	usage, err := s.Usage(ctx, grn.Org("acme"), 2)
	require.NoError(t, err)
	assert.Equal(t, 1, usage.Hours, "the bot-hour is the organization's")
}

// TestDefaultCluster_TheMigrationGivesAnExistingOrganizationTheSame
// runs migration 000106 over a database holding two organizations made
// before it, and holds that each gains the installation and one metered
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
		var installations, instances, metered int
		require.NoError(t, p.QueryRow(ctx, fmt.Sprintf(`
			SELECT count(DISTINCT n.grn), count(i.grn), count(i.grn) FILTER (WHERE i.metered)
			FROM %[1]s.installations n LEFT JOIN %[1]s.instances i ON i.installation_grn = n.grn
			WHERE n.org_grn = $1 AND n.app_grn = 'grn:root/iam/app/garam-default-cluster'`, schema),
			orgRootGRN(slug).String()).Scan(&installations, &instances, &metered))
		assert.Equal(t, 1, installations, slug)
		assert.Equal(t, 1, instances, slug)
		assert.Equal(t, 1, metered, slug)
	}
	assert.Equal(t, 1, count(`grn = $1 AND created_by = $2`, own, scopedGRN("acme", "user", "ada").String()),
		"the organization's own installation of the connector is unchanged")
}
