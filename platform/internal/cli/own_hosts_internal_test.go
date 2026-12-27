package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOwnHosts_AreTheIssuersAndTheDeploymentsHosts(t *testing.T) {
	t.Setenv(string(envIdentityIssuer), "https://garam.example.org/api")
	t.Setenv(string(envMachineIssuer), "https://machine.example.org:8443")
	t.Setenv(string(envAppDeployments), `{"codehub":{"server":"https://codehub.example.com/api","audience":"codehub"}}`)
	hosts, err := ownHosts()
	require.NoError(t, err)
	assert.Equal(t, []string{"garam.example.org", "machine.example.org", "codehub.example.com"}, hosts)

	t.Setenv(string(envAppDeployments), `{"codehub":{}}`)
	_, err = ownHosts()
	assert.ErrorContains(t, err, string(envAppDeployments))

	t.Setenv(string(envIdentityIssuer), "")
	t.Setenv(string(envMachineIssuer), "")
	t.Setenv(string(envAppDeployments), "")
	hosts, err = ownHosts()
	require.NoError(t, err)
	assert.Empty(t, hosts)
}
