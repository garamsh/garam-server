package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/health"
	"github.com/garamsh/garam-server/platform/internal/signer"
)

// TestServeAPI_AnswersWithTheSmallestDefaultPool holds that what the
// process listens to leaves the pool to its requests. pgx gives a
// machine of four processors or fewer a pool of four, so `serve api`
// over such a pool must still answer readiness once every channel is
// heard, and hear them all over one connection.
func TestServeAPI_AnswersWithTheSmallestDefaultPool(t *testing.T) {
	const application = "serve_api_pool_test"
	database, err := url.Parse(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	query := database.Query()
	query.Set("pool_max_conns", "4")
	query.Set("application_name", application)
	database.RawQuery = query.Encode()

	keys := newServeKeys(t)
	keys.env["GARAM_DATABASE_URL"] = database.String()
	_, opsAddr := serving(t, "api", keys)

	watching := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var listening int
		if !assert.NoError(c, watching.QueryRow(t.Context(),
			`SELECT count(*) FROM pg_stat_activity
			 WHERE datname = current_database() AND application_name = $1 AND query LIKE 'LISTEN %'`,
			application).Scan(&listening)) {
			return
		}
		assert.Equal(c, 1, listening, "every channel is heard over one connection")
	}, 10*time.Second, 20*time.Millisecond)

	client := &http.Client{Timeout: 5 * time.Second}
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		resp, err := client.Get("http://" + opsAddr + health.ReadyPath)
		if !assert.NoError(c, err) {
			return
		}
		_ = resp.Body.Close()
		assert.Equal(c, http.StatusOK, resp.StatusCode)
	}, 10*time.Second, 20*time.Millisecond)
}

// serveKeys is what `serve api` and `serve machine` are started with for a
// test, and the key both sign tokens with.
type serveKeys struct {
	env     map[string]string
	signing *signer.Key
}

func newServeKeys(t *testing.T) serveKeys {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, content []byte) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, content, 0o600))
		return path
	}
	encoded := func(key any) []byte {
		der, err := x509.MarshalPKCS8PrivateKey(key)
		require.NoError(t, err)
		return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	}
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signing, err := signer.ParseKey(encoded(private))
	require.NoError(t, err)
	certificate := loopbackCertificate(t)
	root := write("ca.pem", certificatePEM(certificate))
	sealing, _ := keyEncryptionKey(t)
	return serveKeys{signing: signing, env: map[string]string{
		"GARAM_DATABASE_URL":             os.Getenv("GARAM_TEST_DATABASE_URL"),
		"GARAM_POLICY_ADDR":              "127.0.0.1:1",
		"GARAM_POLICY_TOKEN_ISSUER":      issuerURL,
		"GARAM_IDENTITY_ISSUER":          issuerURL,
		"GARAM_MACHINE_ISSUER":           string(testIssuer),
		"GARAM_MACHINE_TOKEN_URL":        testTokenURL,
		"GARAM_POLICY_CA_FILE":           root,
		"GARAM_POLICY_SIGNING_KEY_FILE":  write("signing.pem", encoded(private)),
		"GARAM_COWORK_DEV_KEY_FILE":      write("kek.hex", []byte(strings.Repeat("07", 32))),
		"GARAM_MACHINE_TLS_CERT_FILE":    root,
		"GARAM_MACHINE_TLS_KEY_FILE":     write("tls.pem", encoded(certificate.PrivateKey)),
		"GARAM_MACHINE_SERVER_ROOT_FILE": root,
		"GARAM_CA_KEY_FILE":              sealing,
	}}
}

// serving runs `garam serve` for command until the test ends, with what
// keys set, and answers where it listens for requests and for its
// probes.
func serving(t *testing.T, command string, keys serveKeys) (addr, opsAddr string) {
	t.Helper()
	free := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer func() { _ = ln.Close() }()
		return ln.Addr().String()
	}
	addr, opsAddr = free(), free()
	set := map[string]string{"GARAM_HTTP_ADDR": addr, "GARAM_MACHINE_ADDR": addr, "GARAM_MACHINE_HEALTH_ADDR": free(), "GARAM_METRICS_ADDR": opsAddr}
	maps.Copy(set, keys.env)
	for name, value := range set {
		t.Setenv(name, value)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		root := cli.NewRootCommand()
		root.SetArgs([]string{"serve", command})
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		stopped <- root.ExecuteContext(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-stopped, "a requested stop is not a failure")
	})
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if assert.NoError(c, err) {
			_ = conn.Close()
		}
	}, 10*time.Second, 20*time.Millisecond, "serve %s does not listen", command)
	return addr, opsAddr
}
