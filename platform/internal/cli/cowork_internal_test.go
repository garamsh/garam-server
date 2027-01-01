package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// TestCoworkKeys_NeedsOneRootKeyNamedWhole holds that no process serves
// or changes the Cowork without one root key named: neither the Transit
// key nor the development key file, both, or a part of the first is
// refused at start, and the key file of serve machine is neither.
func TestCoworkKeys_NeedsOneRootKeyNamedWhole(t *testing.T) {
	dir := t.TempDir()
	root := writeServerRoot(t, dir)
	kek := filepath.Join(dir, "kek.hex")
	require.NoError(t, os.WriteFile(kek, []byte(strings.Repeat("07", 32)), 0o600))
	wide := filepath.Join(dir, "wide.hex")
	require.NoError(t, os.WriteFile(wide, []byte(strings.Repeat("07", 32)), 0o600))
	require.NoError(t, os.Chmod(wide, 0o644))
	transit := map[envName]string{
		envTransitAddr: "https://openbao.example:8200", envTransitCAFile: root,
		envTransitTokenFile: filepath.Join(dir, "token"), envTransitCoworkKey: "cowork-root",
	}
	identity := filepath.Join(dir, "identity")
	require.NoError(t, os.WriteFile(identity, []byte("eyJ.projected"), 0o600))
	require.NoError(t, os.Chmod(identity, 0o640))
	login := map[envName]string{
		envTransitAddr: "https://openbao.example:8200", envTransitCAFile: root, envTransitCoworkKey: "cowork-root",
		envTransitNamespace: "garam", envTransitIdentityFile: identity,
		envTransitAuthMount: "kubernetes", envTransitAuthRole: "garam-api",
	}
	without := func(name envName) map[envName]string {
		out := map[envName]string{}
		for k, v := range transit {
			if k != name {
				out[k] = v
			}
		}
		return out
	}
	both := without("")
	both[envCoworkDevKeyFile] = kek
	for name, c := range map[string]struct {
		env     map[envName]string
		refused string
	}{
		"transit":                  {env: transit},
		"a login in a namespace":   {env: login},
		"the development key":      {env: map[envName]string{envCoworkDevKeyFile: kek}},
		"neither":                  {refused: "GARAM_COWORK_DEV_KEY_FILE"},
		"the machine's key":        {env: map[envName]string{envCAKeyFile: kek}, refused: "GARAM_COWORK_DEV_KEY_FILE"},
		"both":                     {env: both, refused: "GARAM_COWORK_DEV_KEY_FILE"},
		"no key":                   {env: without(envTransitCoworkKey), refused: "GARAM_TRANSIT_COWORK_KEY"},
		"no address, but the rest": {env: without(envTransitAddr), refused: "GARAM_TRANSIT_ADDR"},
		"a key file others read":   {env: map[envName]string{envCoworkDevKeyFile: wide}, refused: "GARAM_COWORK_DEV_KEY_FILE"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, n := range []envName{
				envTransitAddr, envTransitCAFile, envTransitTokenFile, envTransitSigningKey, envTransitCoworkKey,
				envTransitMount, envTransitIdentityFile, envTransitAuthMount, envTransitAuthRole, envTransitNamespace, envCAKeyFile, envCoworkDevKeyFile,
			} {
				t.Setenv(string(n), c.env[n])
			}
			keys, err := coworkKeys()
			if c.refused == "" {
				require.NoError(t, err)
				assert.NotNil(t, keys)
				return
			}
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument) || errorx.IsKind(err, errorx.KindPermissionDenied) || errorx.IsKind(err, errorx.KindFailedPrecondition), "%v", err)
			assert.Contains(t, err.Error(), c.refused)
		})
	}
}

// TestCoworkKeys_SealWordsOnlyWhereToldTo: a release from before reads a
// sealed word as missing, so a deployment that says nothing seals none.
func TestCoworkKeys_SealWordsOnlyWhereToldTo(t *testing.T) {
	kek := filepath.Join(t.TempDir(), "kek.hex")
	require.NoError(t, os.WriteFile(kek, []byte(strings.Repeat("07", 32)), 0o600))
	t.Setenv(string(envTransitAddr), "")
	t.Setenv(string(envCoworkDevKeyFile), kek)
	for value, want := range map[string]bool{"": false, "false": false, "true": true} {
		t.Setenv(string(envSealWords), value)
		keys, err := coworkKeys()
		require.NoError(t, err)
		assert.Equal(t, want, keys.SealsWords(), "GARAM_SEAL_WORDS=%q", value)
	}

	t.Setenv(string(envSealWords), "sometimes")
	_, err := coworkKeys()
	assert.ErrorContains(t, err, "GARAM_SEAL_WORDS")
}
