package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/grn"
)

func TestEmailDomains_IsOffWhereNothingIsSetAndRefusesAPartOfIt(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("a value\n"), 0o400))
	empty := filepath.Join(t.TempDir(), "empty")
	require.NoError(t, os.WriteFile(empty, nil, 0o400))
	whole := map[envName]string{
		envEmailDomainsRegion: "eu-test-1", envEmailDomainsAccessKeyFile: secret, envEmailDomainsSecretKeyFile: secret,
	}
	with := func(change map[envName]string) map[envName]string {
		set := map[envName]string{}
		for name, value := range whole {
			set[name] = value
		}
		for name, value := range change {
			set[name] = value
		}
		return set
	}
	for name, c := range map[string]struct {
		set     map[envName]string
		on      bool
		refused bool
		says    string
	}{
		"nothing set":            {set: map[envName]string{}},
		"all set":                {set: whole, on: true},
		"no region":              {set: with(map[envName]string{envEmailDomainsRegion: ""}), refused: true, says: "set in part"},
		"no access key":          {set: with(map[envName]string{envEmailDomainsAccessKeyFile: ""}), refused: true, says: "set in part"},
		"no secret key":          {set: with(map[envName]string{envEmailDomainsSecretKeyFile: ""}), refused: true, says: "set in part"},
		"an empty key file":      {set: with(map[envName]string{envEmailDomainsSecretKeyFile: empty}), refused: true},
		"a limit of none":        {set: with(map[envName]string{envEmailDomainsMaxPending: "0"}), refused: true},
		"a limit alone":          {set: map[envName]string{envEmailDomainsMaxPending: "5"}, refused: true},
		"a region with a slash":  {set: with(map[envName]string{envEmailDomainsRegion: "a.example/"}), refused: true},
		"a From that is not one": {set: with(map[envName]string{envMailFrom: "nobody"}), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			for _, e := range append([]envName{envEmailDomainsMaxPending, envMailFrom}, emailDomainsEnv...) {
				t.Setenv(string(e), c.set[e])
			}

			got, err := emailDomains(nil)

			assert.Equal(t, c.refused, err != nil, "%v", err)
			assert.Equal(t, c.on, got != nil)
			if c.says != "" {
				assert.ErrorContains(t, err, c.says)
			}
		})
	}
}

func TestEmailDomains_ConnectsNoOneToGaramsOwnName(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(secret, []byte("a value"), 0o400))
	t.Setenv(string(envEmailDomainsRegion), "eu-test-1")
	t.Setenv(string(envEmailDomainsAccessKeyFile), secret)
	t.Setenv(string(envEmailDomainsSecretKeyFile), secret)
	t.Setenv(string(envEmailDomainsMaxPending), "")
	t.Setenv(string(envMailFrom), "garam <noreply@Own.example>")
	domains, err := emailDomains(nil)
	require.NoError(t, err)

	_, err = domains.Service.Connect(t.Context(), grn.Org("acme"), grn.New("", "iam:user", "amy"), "own.example", true)

	assert.ErrorIs(t, err, agentemail.ErrName)
}
