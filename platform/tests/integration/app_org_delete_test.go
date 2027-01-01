package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// purgeRecorder is the policy service as far as an uninstall reaches
// it: it records each purge.
type purgeRecorder struct {
	policyrelay.Service
	purges []policyrelay.Purge
}

func (p *purgeRecorder) Purge(_ context.Context, purge policyrelay.Purge) ([]string, error) {
	p.purges = append(p.purges, purge)
	return nil, nil
}

// purgedIn reports whether a purge in orgGRN named entity.
func (p *purgeRecorder) purgedIn(orgGRN, entity grn.GRN) bool {
	for _, purge := range p.purges {
		if purge.Org != orgGRN {
			continue
		}
		for _, e := range purge.Entities {
			if e == entity {
				return true
			}
		}
	}
	return false
}

// TestEndOrg_PurgesThePermitsAnotherOrganizationWroteForItsAppsInstallation
// holds that deleting an organization whose public app another
// organization installed takes the permits that organization wrote,
// which the cascade of the rows alone leaves in the policy store.
func TestEndOrg_PurgesThePermitsAnotherOrganizationWroteForItsAppsInstallation(t *testing.T) {
	p := pool(t)
	s, a := registered(t, p, "reports")
	public := app.VisibilityPublic
	pending, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Apply(app.Change{Visibility: &public}, grn.Actions())
	})
	require.NoError(t, err)
	approved, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Approve(pending.Review.Number)
	})
	require.NoError(t, err)
	installed := install(t, s, "globex", approved)
	policies := &purgeRecorder{}
	lifecycle := app.Lifecycle{Store: s, Policies: policies}

	removed, err := lifecycle.EndOrg(t.Context(), grn.New("acme", "user", "ada"), orgRootGRN("acme"))
	require.NoError(t, err)
	require.NoError(t, deleteOrg(t.Context(), orgpg.New(p).WithKeys(keySpace(t, p)), orgRootGRN("acme")))

	// Every organization holds an installation of each platform app
	// installed automatically, so acme's own leave with it beside
	// globex's of the deleted app.
	var gone []grn.GRN
	for _, r := range removed {
		gone = append(gone, r.Installation)
	}
	assert.ElementsMatch(t, []grn.GRN{
		installed.GRN, grn.New("acme", "installation", "codehub"),
	}, gone)
	assert.True(t, policies.purgedIn(orgRootGRN("globex"), installed.GRN),
		"globex's permits for the installation were purged in globex")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM installations WHERE org_grn = $1 OR app_grn = $2",
		orgRootGRN("acme").String(), a.GRN.String()))
	_, err = orgpg.New(p).WithKeys(keySpace(t, p)).GetOrg(t.Context(), orgRootGRN("acme"))
	assert.ErrorIs(t, err, org.ErrOrgNotFound)
}

// TestEndOrg_UninstallsWhatTheOrganizationInstalledOfAnotherOrganizationsApp
// holds the same for the organization's own installations, which end
// with their permits while the app that other organization owns stands.
func TestEndOrg_UninstallsWhatTheOrganizationInstalledOfAnotherOrganizationsApp(t *testing.T) {
	p := pool(t)
	s, a := registered(t, p, "reports")
	public := app.VisibilityPublic
	pending, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Apply(app.Change{Visibility: &public}, grn.Actions())
	})
	require.NoError(t, err)
	approved, err := s.ChangeApp(t.Context(), a.GRN, false, func(held *app.App) error {
		return held.Approve(pending.Review.Number)
	})
	require.NoError(t, err)
	installed := install(t, s, "globex", approved)
	policies := &purgeRecorder{}

	_, err = app.Lifecycle{Store: s, Policies: policies}.EndOrg(t.Context(), grn.New("globex", "user", "ada"), orgRootGRN("globex"))
	require.NoError(t, err)
	require.NoError(t, deleteOrg(t.Context(), orgpg.New(p).WithKeys(keySpace(t, p)), orgRootGRN("globex")))

	assert.True(t, policies.purgedIn(orgRootGRN("globex"), installed.GRN))
	_, err = s.GetApp(t.Context(), a.GRN)
	assert.NoError(t, err, "acme's app stands")
}
