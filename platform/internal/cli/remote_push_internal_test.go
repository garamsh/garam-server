package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
)

func TestRemotePushers_AServiceIsOffOrWhole(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "AuthKey.p8")
	require.NoError(t, os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))
	apple := map[envName]string{envAPNsKeyFile: file, envAPNsKeyID: "KEY", envAPNsTeamID: "TEAM",
		envAPNsTopic: "sh.garam.app", envAPNsEnvironment: "production"}
	google := []envName{envFCMCredentialsFile, envFCMCredentialsType, envFCMProjectID}
	set := func(t *testing.T, values map[envName]string) {
		t.Helper()
		for name := range apple {
			t.Setenv(string(name), values[name])
		}
		for _, name := range google {
			t.Setenv(string(name), values[name])
		}
	}

	var said []string
	read := func() map[device.Platform]device.Pusher {
		said = nil
		return remotePushers(func(err error) { said = append(said, err.Error()) })
	}

	set(t, nil)
	assert.Empty(t, read())
	assert.Empty(t, said)

	set(t, apple)
	pushers := read()
	assert.Contains(t, pushers, device.PlatformIOS)
	assert.Len(t, pushers, 1)
	assert.Empty(t, said)

	for name := range apple {
		set(t, apple)
		t.Setenv(string(name), "")
		assert.Empty(t, read(), "part of APNs: %s", name)
		require.Len(t, said, 1)
		assert.Contains(t, said[0], string(name))
	}
	for _, name := range google {
		values := maps.Clone(apple)
		values[name] = file
		set(t, values)
		assert.Contains(t, read(), device.PlatformIOS, "part of FCM leaves APNs on: %s", name)
		assert.Len(t, said, 1, "part of FCM: %s", name)
	}
	require.NoError(t, os.Chmod(file, 0o640))
	set(t, apple)
	assert.Empty(t, read(), "a key others can read")
	require.Len(t, said, 1)
	assert.Contains(t, said[0], string(envAPNsKeyFile))
}
