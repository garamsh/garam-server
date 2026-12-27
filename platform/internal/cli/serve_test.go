package cli_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/health"
	"github.com/garamsh/garam/lib/errorx"
)

// unreachableDatabase is a well-formed URL nothing answers on. A pool
// is built from it without dialling, so a serve command gets as far as
// its first query.
const unreachableDatabase = "postgres://garam@127.0.0.1:1/garam"

// policyFiles writes the trust anchor and the signing key a decision
// client is built from. Nothing dials the service at a start, so what
// they hold only has to load.
func policyFiles(t *testing.T) (caFile, keyFile string) {
	t.Helper()
	dir := t.TempDir()
	certPEM, _ := selfSigned(t, "policy")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	caFile, keyFile = filepath.Join(dir, "ca.pem"), filepath.Join(dir, "signing.pem")
	require.NoError(t, os.WriteFile(caFile, certPEM, 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))
	return caFile, keyFile
}

// keyEncryptionKey writes a key the Cowork's space keys are wrapped
// under.
func keyEncryptionKey(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kek.hex")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("07", 32)), 0o600))
	return path
}

// serveAPIEnv sets what `serve api` reads to a start that opens no
// connection, with overrides applied over it.
func serveAPIEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	caFile, keyFile := policyFiles(t)
	env := map[string]string{
		"GARAM_POLICY_ADDR":             "127.0.0.1:1",
		"GARAM_POLICY_CA_FILE":          caFile,
		"GARAM_POLICY_SIGNING_KEY_FILE": keyFile,
		"GARAM_POLICY_TOKEN_ISSUER":     "https://garam.test",
		"GARAM_DATABASE_URL":            unreachableDatabase,
		"GARAM_HTTP_ADDR":               "",
		"GARAM_METRICS_ADDR":            "127.0.0.1:0",
		"GARAM_COWORK_DEV_KEY_FILE":     keyEncryptionKey(t),
		"GARAM_COWORK_SEALING":          "",
		"GARAM_TRANSIT_ADDR":            "",
		"GARAM_SESSION_TTL":             "",
		"GARAM_COOKIE_SECURE":           "",
		"GARAM_MACHINE_TOKEN_URL":       "",
		"GOOGLE_CLIENT_ID":              "",
		"GOOGLE_CLIENT_SECRET":          "",
		"GOOGLE_REDIRECT_URL":           "",
		"APPLE_CLIENT_ID":               "",
		"APPLE_TEAM_ID":                 "",
		"APPLE_KEY_ID":                  "",
		"APPLE_PRIVATE_KEY_FILE":        "",
		"APPLE_REDIRECT_URL":            "",
		"APPLE_APP_CLIENT_ID":           "",
		"GOOGLE_APP_CLIENT_IDS":         "",
	}
	for name, value := range overrides {
		env[name] = value
	}
	for name, value := range env {
		t.Setenv(name, value)
	}
}

// refusedStart runs `serve api` over overrides, which are expected to
// stop it before it listens, and answers the error it stopped with. An
// unreadable GARAM_SESSION_TTL is set beneath them unless they name it,
// so a start nothing refused earlier still ends, on that variable.
func refusedStart(t *testing.T, overrides map[string]string) error {
	t.Helper()
	if _, named := overrides["GARAM_SESSION_TTL"]; !named {
		overrides["GARAM_SESSION_TTL"] = "a week"
	}
	serveAPIEnv(t, overrides)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := runRootContext(ctx, t, "serve", "api")
	require.Error(t, err)
	return err
}

// unusedAddr is a loopback address nothing listens on.
func unusedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

// servedAPI runs `serve api` on two loopback ports until the test ends
// and answers the base URLs of the port requests come to and of the
// probes' and metrics' once each answers.
func servedAPI(t *testing.T) (url, ops string) {
	t.Helper()
	addr, opsAddr := unusedAddr(t), unusedAddr(t)
	serveAPIEnv(t, map[string]string{"GARAM_HTTP_ADDR": addr, "GARAM_METRICS_ADDR": opsAddr})

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		_, err := runRootContext(ctx, t, "serve", "api")
		stopped <- err
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-stopped, "a requested stop is not a failure")
	})

	url, ops = "http://"+addr, "http://"+opsAddr
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		for _, probed := range []string{ops + health.LivePath, url + "/v1/auth/providers"} {
			resp, err := http.Get(probed)
			if !assert.NoError(c, err) {
				return
			}
			_ = resp.Body.Close()
			assert.Equal(c, http.StatusOK, resp.StatusCode)
		}
	}, 10*time.Second, 10*time.Millisecond, "serve api never answered")
	return url, ops
}

// The port requests come to answers neither /metrics nor a probe.
func TestServeAPI_AnswersMetricsAndProbesOnTheirOwnPortAlone(t *testing.T) {
	url, ops := servedAPI(t)
	for _, path := range []string{"/metrics", health.LivePath, health.ReadyPath} {
		resp, err := http.Get(url + path)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, path)
	}
	for _, path := range []string{"/metrics", health.LivePath} {
		resp, err := http.Get(ops + path)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusOK, resp.StatusCode, path)
	}
	resp, err := http.Get(ops + "/metrics")
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Contains(t, string(body), "\ngaram_sign_in_starts_table_full_total 0\n")
}

// TestServeAPI_RefusesToStartWithoutAPolicyService holds that a
// listener serving delegated authority has a decision client or does
// not start, naming the variable that would give it one. The start
// with the address is its control: it goes past the client.
func TestServeAPI_RefusesToStartWithoutAPolicyService(t *testing.T) {
	err := refusedStart(t, map[string]string{"GARAM_POLICY_ADDR": ""})
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "got %v", err)
	assert.Contains(t, err.Error(), "GARAM_POLICY_ADDR")

	err = refusedStart(t, map[string]string{})
	assert.NotContains(t, err.Error(), "GARAM_POLICY_ADDR")
}

func TestGoogleProvider_NotConfigured(t *testing.T) {
	// No credentials: no provider, and no discovery round trip, so the
	// start reaches the variable read after the provider.
	err := refusedStart(t, map[string]string{})
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "got %v", err)
	assert.Contains(t, err.Error(), "GARAM_SESSION_TTL")
}

// TestGoogleProvider_RefusesPartialCredentials is read against
// TestGoogleProvider_NotConfigured: with neither credential the same
// start goes past the provider, so the refusal is the credential check.
func TestGoogleProvider_RefusesPartialCredentials(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"client id without secret", map[string]string{"GOOGLE_CLIENT_ID": "client-id"}},
		{"secret without client id", map[string]string{"GOOGLE_CLIENT_SECRET": "secret"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := refusedStart(t, tc.env)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "kind: %v", err)
			assert.Contains(t, err.Error(), "GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET")
		})
	}
}

// TestAppleProvider_RefusesPartialCredentials is read against
// TestGoogleProvider_NotConfigured, which sets no Apple value either:
// the same start goes past the provider there, so the refusal here is
// the credential check.
func TestAppleProvider_RefusesPartialCredentials(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"client id alone", map[string]string{"APPLE_CLIENT_ID": "sh.garam.signin"}},
		{"key file missing", map[string]string{
			"APPLE_CLIENT_ID": "sh.garam.signin",
			"APPLE_TEAM_ID":   "TEAMID0000",
			"APPLE_KEY_ID":    "KEYID00000",
		}},
		{"key file alone", map[string]string{"APPLE_PRIVATE_KEY_FILE": "/nonexistent/AuthKey.p8"}},
		{"redirect url missing", map[string]string{
			"APPLE_CLIENT_ID":        "sh.garam.signin",
			"APPLE_TEAM_ID":          "TEAMID0000",
			"APPLE_KEY_ID":           "KEYID00000",
			"APPLE_PRIVATE_KEY_FILE": "/nonexistent/AuthKey.p8",
		}},
		{"redirect url alone", map[string]string{"APPLE_REDIRECT_URL": "https://garam.sh/v1/auth/oauth/apple/callback"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := refusedStart(t, tc.env)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "kind: %v", err)
			assert.Contains(t, err.Error(), "APPLE_CLIENT_ID, APPLE_TEAM_ID, APPLE_KEY_ID, APPLE_PRIVATE_KEY_FILE and APPLE_REDIRECT_URL")
		})
	}
}

// TestAppleProvider_RefusesAKeyFileOthersCanRead holds the key to the
// key file rule (ADR-0015) before anything parses it.
func TestAppleProvider_RefusesAKeyFileOthersCanRead(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "AuthKey.p8")
	require.NoError(t, os.WriteFile(keyFile, []byte("not a key"), 0o644))
	err := refusedStart(t, map[string]string{
		"APPLE_CLIENT_ID":        "sh.garam.signin",
		"APPLE_TEAM_ID":          "TEAMID0000",
		"APPLE_KEY_ID":           "KEYID00000",
		"APPLE_PRIVATE_KEY_FILE": keyFile,
		"APPLE_REDIRECT_URL":     "https://garam.sh/v1/auth/oauth/apple/callback",
	})
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "kind: %v", err)
	assert.Contains(t, err.Error(), "readable beyond its owner")
}

// passwordLogin is a sign-in body carrying a password of n bytes. The
// username names no account, so the route's own answer is the same
// whatever the body weighs.
func passwordLogin(n int) string {
	return `{"username":"","password":"` + strings.Repeat("x", n) + `"}`
}

// postTo sends one POST to url and returns the status and body.
func postTo(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(got)
}

// TestAPIHandler_RefusesARequestBodyPastTheBound holds the browser
// listener's bound on what one request may weigh. Nothing after the
// decoder is a bound: `api/openapi.yaml` declares no maxLength at all,
// and where a specification does the check runs on a string already in
// memory, so the refusal has to be the listener's.
//
// The control is the same body well inside the bound. The route refuses
// that too — for the username, which names no account — so a refusal
// alone would hold as readily for a route refusing everything.
func TestAPIHandler_RefusesARequestBodyPastTheBound(t *testing.T) {
	url, _ := servedAPI(t)
	login := url + "/v1/auth/password/login"

	status, body := postTo(t, login, passwordLogin(1024))
	require.Equal(t, http.StatusUnauthorized, status, "the control: refused for what it says")
	require.JSONEq(t, `{"type":"about:blank","title":"Unauthorized","status":401,"detail":"username or password is incorrect","instance":"/v1/auth/password/login","kind":"unauthenticated"}`, body)

	status, body = postTo(t, login, passwordLogin(1<<20))

	assert.Equal(t, http.StatusRequestEntityTooLarge, status, "past the bound the body is not read at all")
	assert.JSONEq(t, `{"type":"about:blank","title":"Request Entity Too Large","status":413,"detail":"the request body is larger than a request may carry","instance":"/v1/auth/password/login","kind":"invalid_argument"}`, body)
}

// connectionsReused sends two GETs of url in turn over one keep-alive
// client, and returns whether each response asked to close its
// connection and whether each request reused one.
func connectionsReused(t *testing.T, url string) (closed, reused []bool) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{}}
	t.Cleanup(client.CloseIdleConnections)
	for range 2 {
		var got httptrace.GotConnInfo
		ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) { got = info },
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		require.NoError(t, resp.Body.Close())
		// net/http moves a Connection: close answer to resp.Close.
		closed = append(closed, resp.Close)
		reused = append(reused, got.Reused)
	}
	return closed, reused
}

func TestAPIServer_ClosesEachConnectionAfterOneResponse(t *testing.T) {
	url, _ := servedAPI(t)
	closed, reused := connectionsReused(t, url+"/v1/auth/providers")
	assert.Equal(t, []bool{true, true}, closed)
	assert.Equal(t, []bool{false, false}, reused, "the second request reused a connection")

	// The control: a server left at net/http's default keeps the
	// connection, so the client above would reuse one it could.
	keeping := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(keeping.Close)
	closed, reused = connectionsReused(t, keeping.URL)
	assert.Equal(t, []bool{false, false}, closed)
	assert.Equal(t, []bool{false, true}, reused)
}

// TestServeAPI_RefusesAChatClientWithSessionsOfThirtyDays holds ADR-0460
// at the start: with nothing to refuse, the lifetime it is given serves.
func TestServeAPI_RefusesAChatClientWithSessionsOfThirtyDays(t *testing.T) {
	const chat = `[{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback"]}]`
	err := refusedStart(t, map[string]string{"GARAM_SESSION_TTL": "720h", "GARAM_IDENTITY_CLIENTS": chat})
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "got %v", err)
	assert.Contains(t, err.Error(), "no chat client")
}
