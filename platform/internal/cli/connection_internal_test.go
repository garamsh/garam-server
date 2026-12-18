package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// TestInstanceConnection_IsReadWholeOrNotAtAll holds that `serve api`
// answers a connector's connection only where the deployment names all
// of it: the root file and the machine issuer. With no root file it
// answers none; with the root file and the issuer missing or malformed,
// or a file holding no certificate, the start is refused. The whole
// setting is the control: the issuer is read as the listener's URL and
// origin, and the file as its root.
func TestInstanceConnection_IsReadWholeOrNotAtAll(t *testing.T) {
	dir := t.TempDir()
	root := writeServerRoot(t, dir)
	notPEM := filepath.Join(dir, "not.pem")
	require.NoError(t, os.WriteFile(notPEM, []byte("not a certificate"), 0o600))

	t.Setenv(string(envMachineServerRootFile), root)
	t.Setenv(string(envMachineIssuer), "https://machine.garam.test")
	got, err := instanceConnection()
	require.NoError(t, err)
	require.NotNil(t, got)
	held, err := os.ReadFile(root)
	require.NoError(t, err)
	assert.Equal(t, "https://machine.garam.test", got.Url)
	assert.Equal(t, "https://machine.garam.test", got.MachineOrigin)
	assert.Equal(t, string(held), got.RootCertificate)

	for name, setting := range map[string]struct {
		root, issuer string
	}{
		"no issuer":                       {root, ""},
		"an issuer with a path":           {root, "https://machine.garam.test/x"},
		"a root file that does not open":  {filepath.Join(dir, "absent.pem"), "https://machine.garam.test"},
		"a root file with no certificate": {notPEM, "https://machine.garam.test"},
	} {
		t.Setenv(string(envMachineServerRootFile), setting.root)
		t.Setenv(string(envMachineIssuer), setting.issuer)
		got, err := instanceConnection()
		assert.Nil(t, got, name)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%s: %v", name, err)
	}

	t.Setenv(string(envMachineServerRootFile), "")
	t.Setenv(string(envMachineIssuer), "")
	got, err = instanceConnection()
	require.NoError(t, err)
	assert.Nil(t, got, "no root file answers no connection")
}

// TestDefaultClusterOn_IsOffUnlessSet holds ADR-0325 decision 1 at the
// setting: unset is off, true and false are read as written, and any
// other value stops the start.
func TestDefaultClusterOn_IsOffUnlessSet(t *testing.T) {
	t.Setenv(string(envDefaultCluster), "")
	on, err := defaultClusterOn()
	require.NoError(t, err)
	assert.False(t, on, "unset is off")

	t.Setenv(string(envDefaultCluster), "true")
	on, err = defaultClusterOn()
	require.NoError(t, err)
	assert.True(t, on, "the control: set, it is on")

	t.Setenv(string(envDefaultCluster), "yes")
	_, err = defaultClusterOn()
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
}
