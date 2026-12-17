package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestDeployments_AreRegisteredWhereTheAppIsInstalled reads the
// configured codehub deployment through an organization's installation:
// registered while it stands, and not once it is revoked, under another
// audience or in an organization that does not exist.
func TestDeployments_AreRegisteredWhereTheAppIsInstalled(t *testing.T) {
	s := newIssuerStack(t)
	store := apppg.New(s.pool)
	deployments, err := app.ParseDeployments(
		[]byte(`{"codehub":{"server":"https://codehub.example.com","audience":"codehub-prod"}}`))
	require.NoError(t, err)
	installation := s.codehubID
	orgGRN := grn.New(installation.Organization, "org", installation.Organization)

	found, err := deployments.Registered(t.Context(), store, orgGRN, "codehub-prod")
	require.NoError(t, err)
	assert.Equal(t, "codehub", found.App())
	assert.Equal(t, "https://codehub.example.com", found.Server())

	_, err = deployments.Registered(t.Context(), store, orgGRN, "elsewhere")
	require.ErrorIs(t, err, app.ErrDeploymentNotFound)
	_, err = deployments.Registered(t.Context(), store, grn.New("absent", "org", "absent"), "codehub-prod")
	require.ErrorIs(t, err, app.ErrDeploymentNotFound)

	require.NoError(t, store.SetInstallationRevoked(t.Context(), installation, true))
	_, err = deployments.Registered(t.Context(), store, orgGRN, "codehub-prod")
	assert.ErrorIs(t, err, app.ErrDeploymentNotFound)
}
