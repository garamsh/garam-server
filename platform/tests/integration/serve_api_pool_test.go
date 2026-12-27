package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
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

	_, opsAddr := serveAPIOver(t, database.String())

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

// serveAPIOver runs `serve api` over database on two loopback ports
// until the test ends, and answers them: the one requests come to and
// that of the probes.
func serveAPIOver(t *testing.T, database string) (addr, opsAddr string) {
	t.Helper()
	dir := t.TempDir()
	certificate := loopbackCertificate(t)
	signing, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(signing)
	require.NoError(t, err)
	write := func(name string, content []byte) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, content, 0o600))
		return path
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr = ln.Addr().String()
	require.NoError(t, ln.Close())
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	opsAddr = ln.Addr().String()
	require.NoError(t, ln.Close())
	for name, value := range map[string]string{
		"GARAM_DATABASE_URL":            database,
		"GARAM_HTTP_ADDR":               addr,
		"GARAM_METRICS_ADDR":            opsAddr,
		"GARAM_POLICY_ADDR":             "127.0.0.1:1",
		"GARAM_POLICY_CA_FILE":          write("ca.pem", certificatePEM(certificate)),
		"GARAM_POLICY_SIGNING_KEY_FILE": write("signing.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"GARAM_POLICY_TOKEN_ISSUER":     string(testIssuer),
		"GARAM_COWORK_DEV_KEY_FILE":     write("kek.hex", []byte(strings.Repeat("07", 32))),
	} {
		t.Setenv(name, value)
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() {
		root := cli.NewRootCommand()
		root.SetArgs([]string{"serve", "api"})
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		stopped <- root.ExecuteContext(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-stopped, "a requested stop is not a failure")
	})
	return addr, opsAddr
}
