package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOwnHosts_AreTheIssuersHosts(t *testing.T) {
	t.Setenv(string(envIdentityIssuer), "https://garam.example.org/api")
	t.Setenv(string(envMachineIssuer), "https://machine.example.org:8443")
	assert.Equal(t, []string{"garam.example.org", "machine.example.org"}, ownHosts())

	t.Setenv(string(envIdentityIssuer), "")
	t.Setenv(string(envMachineIssuer), "")
	assert.Empty(t, ownHosts())
}
