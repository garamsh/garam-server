package cli

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
)

// TestIdentityIssuer_RefusesTwoIssuersThatDiffer holds ADR-0129 item 3:
// the policy service trusts one issuer, so the identity's issuer and
// the feed's, both set, are the same name or start-up fails.
func TestIdentityIssuer_RefusesTwoIssuersThatDiffer(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	t.Setenv(string(envPolicySigningKeyFile), "")

	t.Setenv(string(envIdentityIssuer), "https://garam.test/api")
	t.Setenv(string(envPolicyTokenIssuer), "https://other.test/api")
	_, err := identityIssuer(nil, logger)
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))
	assert.Contains(t, err.Error(), string(envPolicyTokenIssuer))

	t.Setenv(string(envPolicyTokenIssuer), "https://garam.test/api")
	issuer, err := identityIssuer(nil, logger)
	require.NoError(t, err, "the same name is one issuer")
	assert.Nil(t, issuer, "with no key the issuer is off")

	t.Setenv(string(envPolicyTokenIssuer), "")
	_, err = identityIssuer(nil, logger)
	assert.NoError(t, err, "the feed's issuer unset names no second one")
}

func TestIdentityServiceKeys_ReadTheJWKSURLs(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	t.Setenv(string(envIdentityServiceKeysFile), "")

	t.Setenv(string(envIdentityServiceJWKSURLs), "")
	keys, err := identityServiceKeys(logger)
	require.NoError(t, err)
	assert.Nil(t, keys, "neither set")

	t.Setenv(string(envIdentityServiceJWKSURLs), `{"billing":"https://billing.example/jwks"}`)
	keys, err = identityServiceKeys(logger)
	require.NoError(t, err)
	assert.NotNil(t, keys, "the URLs alone are a source")

	t.Setenv(string(envIdentityServiceJWKSURLs), `{"billing":"http://billing.example/jwks"}`)
	_, err = identityServiceKeys(logger)
	assert.ErrorContains(t, err, string(envIdentityServiceJWKSURLs))
}

// TestIdentitySecondKey_ReadsTheKeyAndItsTime holds ADR-0334's second
// key: none where neither variable is set, the key with or without a
// time, and a time with no key or one that does not parse refused.
func TestIdentitySecondKey_ReadsTheKeyAndItsTime(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	keyFile := filepath.Join(t.TempDir(), "second.pem")
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))

	t.Setenv(string(envIdentitySecondKeyFile), "")
	t.Setenv(string(envIdentitySecondKeyUntil), "")
	opts, err := identitySecondKey()
	require.NoError(t, err)
	assert.Empty(t, opts)

	t.Setenv(string(envIdentitySecondKeyFile), keyFile)
	opts, err = identitySecondKey()
	require.NoError(t, err)
	assert.Len(t, opts, 1, "the key alone is the one that signs next")

	t.Setenv(string(envIdentitySecondKeyUntil), "2026-12-18T00:00:00Z")
	opts, err = identitySecondKey()
	require.NoError(t, err)
	assert.Len(t, opts, 1)

	t.Setenv(string(envIdentitySecondKeyUntil), "tomorrow")
	_, err = identitySecondKey()
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))

	t.Setenv(string(envIdentitySecondKeyFile), "")
	t.Setenv(string(envIdentitySecondKeyUntil), "2026-12-18T00:00:00Z")
	_, err = identitySecondKey()
	require.Error(t, err, "a time with no key ends nothing")
}

// TestConsoleOrigin: the console's origin is that of its registered
// redirect URI, written as a browser writes Origin.
func TestConsoleOrigin(t *testing.T) {
	tests := []struct{ name, redirect, origin string }{
		{"a host in capitals", "https://Console.garam.example/auth/callback", "https://console.garam.example"},
		{"the scheme's own port", "https://console.garam.example:443/auth/callback", "https://console.garam.example"},
		{"another port", "http://console.garam.localhost:3000/auth/callback", "http://console.garam.localhost:3000"},
		{"no client registered", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clients := ""
			if tt.redirect != "" {
				clients = `[{"id":"console","kind":"web","redirectUris":["` + tt.redirect + `"]}]`
			}
			t.Setenv(string(envIdentityClients), clients)

			got, err := consoleOrigin()

			require.NoError(t, err)
			assert.Equal(t, tt.origin, got)
		})
	}
}

// TestCheckChatSessionTTL holds ADR-0460 decision 2: a chat client is
// served only where sessions live under 30 days.
func TestCheckChatSessionTTL(t *testing.T) {
	const day = 24 * time.Hour
	t.Setenv(string(envIdentityClients),
		`[{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback"]}]`)
	require.NoError(t, checkChatSessionTTL(30*day-time.Second))
	err := checkChatSessionTTL(30 * day)
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument))

	t.Setenv(string(envIdentityClients),
		`[{"id":"console","kind":"web","redirectUris":["https://console.garam.test/auth/callback"]}]`)
	require.NoError(t, checkChatSessionTTL(90*day))
}

// The chat's sign-out is at its origin, and there is one chat.
func TestChatSignOutAddress(t *testing.T) {
	const chat = `{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback"]}`
	const console = `{"id":"console","kind":"web","redirectUris":["https://console.garam.test/auth/callback"]}`
	const second = `{"id":"other","kind":"chat","redirectUris":["https://other.garam.test/auth/callback"]}`
	for registered, want := range map[string]string{
		"[" + console + "]":              "",
		"[" + console + "," + chat + "]": "https://chat.garam.test/auth/sign-out",
	} {
		t.Setenv(string(envIdentityClients), registered)
		address, err := chatSignOutAddress()
		require.NoError(t, err, registered)
		assert.Equal(t, want, address, registered)
	}
	const origins = `{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback",` +
		`"https://old.garam.test/auth/callback"]}`
	t.Setenv(string(envIdentityClients), "["+origins+"]")
	_, err := chatSignOutAddress()
	assert.ErrorContains(t, err, "more than one origin")
	const paths = `{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback",` +
		`"https://CHAT.garam.test:443/other"]}`
	t.Setenv(string(envIdentityClients), "["+paths+"]")
	address, err := chatSignOutAddress()
	require.NoError(t, err, "one origin written two ways")
	assert.Equal(t, "https://chat.garam.test/auth/sign-out", address)
	t.Setenv(string(envIdentityClients), "["+chat+","+second+"]")
	_, err = chatSignOutAddress()
	assert.ErrorContains(t, err, "more than one chat client")
}
