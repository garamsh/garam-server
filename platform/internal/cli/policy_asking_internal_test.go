package cli

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
)

// Each client that asks the policy service asks who asked in a bot's run,
// so no service that takes one does it itself.
func TestDialPolicy_EveryDecisionClientAsksWhoAsked(t *testing.T) {
	dir := t.TempDir()
	cert, _ := selfSigned(t, "policy")
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	ca, key := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "key.pem")
	require.NoError(t, os.WriteFile(ca, cert, 0o600))
	require.NoError(t, os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))
	setPolicyEnv(t, "policy:8443", ca, key, "iss")

	one, closeOne, err := dialPolicyDecisions()
	require.NoError(t, err)
	t.Cleanup(closeOne)
	both, _, closeBoth, err := dialPolicyClients()
	require.NoError(t, err)
	t.Cleanup(closeBoth)

	// Wrapping what is wrapped already answers it as it is.
	assert.Equal(t, one, asking.Service(one))
	assert.Equal(t, both, asking.Service(both))
}
