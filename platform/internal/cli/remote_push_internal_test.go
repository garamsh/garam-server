package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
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

	set(t, nil)
	pushers, err := remotePushers()
	require.NoError(t, err)
	assert.Empty(t, pushers)

	set(t, apple)
	pushers, err = remotePushers()
	require.NoError(t, err)
	assert.Contains(t, pushers, device.PlatformIOS)
	assert.Len(t, pushers, 1)

	for name := range apple {
		set(t, apple)
		t.Setenv(string(name), "")
		_, err := remotePushers()
		assert.ErrorContains(t, err, string(name), "part of APNs")
	}
	for _, name := range google {
		set(t, map[envName]string{name: file})
		_, err := remotePushers()
		assert.Error(t, err, "part of FCM: %s", name)
	}
	require.NoError(t, os.Chmod(file, 0o640))
	set(t, apple)
	_, err = remotePushers()
	assert.ErrorContains(t, err, string(envAPNsKeyFile), "a key others can read")
}
