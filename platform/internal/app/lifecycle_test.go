package app_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// goneInstallationStore answers every read of an installation as the
// store does once the installation was deleted.
type goneInstallationStore struct{ app.Store }

func (goneInstallationStore) GetInstallation(context.Context, grn.GRN) (*app.Installation, error) {
	return nil, app.ErrInstallationNotFound
}

// presentInstallationStore answers every read of an installation with
// the installation.
type presentInstallationStore struct {
	app.Store
	installation *app.Installation
}

func (s presentInstallationStore) GetInstallation(context.Context, grn.GRN) (*app.Installation, error) {
	return s.installation, nil
}

// recordingPolicies records what the lifecycle writes and purges.
type recordingPolicies struct {
	policyrelay.Service
	created, activated int
	purged             [][]grn.GRN
}

func (p *recordingPolicies) Create(context.Context, policyrelay.Write, string, policyrelay.Body) error {
	p.created++
	return nil
}

func (p *recordingPolicies) Activate(context.Context, policyrelay.Write) error {
	p.activated++
	return nil
}

func (p *recordingPolicies) Purge(_ context.Context, purge policyrelay.Purge) ([]string, error) {
	p.purged = append(p.purged, purge.Entities)
	return nil, nil
}

func grantedInstallation(t *testing.T) (*app.Installation, []app.Grant) {
	t.Helper()
	acme := grn.Org("acme")
	deployer := &app.App{GRN: grn.New("globex", app.AppType, "deployer"), Slug: "deployer",
		Visibility: app.VisibilityPublic, RequestedActions: []string{"iam:org.read"}}
	installation, err := app.NewInstallation(acme, deployer, grn.New("acme", "user", "ada"), app.Scope{})
	require.NoError(t, err)
	grants, err := installation.Grants(deployer, declared)
	require.NoError(t, err)
	require.NotEmpty(t, grants)
	return installation, grants
}

// TestGrantInstallation_PurgesGrantsWrittenForAnInstallationDeletedMeanwhile
// holds that an install racing the deletion of its app leaves no permit
// behind: the purge of the deletion ran before the grants, so the
// install purges them itself.
func TestGrantInstallation_PurgesGrantsWrittenForAnInstallationDeletedMeanwhile(t *testing.T) {
	installation, grants := grantedInstallation(t)
	policies := &recordingPolicies{}
	l := app.Lifecycle{Store: goneInstallationStore{}, Policies: policies}

	err := l.GrantInstallation(context.Background(), installation.CreatedBy, installation, grants, false)

	assert.ErrorIs(t, err, app.ErrInstallationNotFound)
	assert.Equal(t, len(grants), policies.created)
	assert.Equal(t, [][]grn.GRN{{installation.GRN}}, policies.purged)
}

// TestGrantInstallation_KeepsGrantsOfAnInstallationThatStands holds the
// other side: nothing is purged while the installation is there.
func TestGrantInstallation_KeepsGrantsOfAnInstallationThatStands(t *testing.T) {
	installation, grants := grantedInstallation(t)
	policies := &recordingPolicies{}
	l := app.Lifecycle{Store: presentInstallationStore{installation: installation}, Policies: policies}

	err := l.GrantInstallation(context.Background(), installation.CreatedBy, installation, grants, false)

	require.NoError(t, err)
	assert.Equal(t, len(grants), policies.activated)
	assert.Empty(t, policies.purged)
}
