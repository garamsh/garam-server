package machine_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam/lib/grn"
)

const proxyHeader = "PROXY TCP4 203.0.113.9 10.0.0.1 5555 8443\r\n"

// accepted dials ln, sends first, and answers what the accepting side
// read and the remote address it saw.
func accepted(t *testing.T, ln net.Listener, first string) (string, string, error) {
	t.Helper()
	type result struct {
		remote string
		body   string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- result{err: err}
			return
		}
		defer conn.Close()
		buf := make([]byte, 5)
		_, err = io.ReadFull(conn, buf)
		done <- result{remote: conn.RemoteAddr().String(), body: string(buf), err: err}
	}()
	client, err := net.Dial("tcp", ln.Addr().String())
	require.NoError(t, err)
	defer client.Close()
	_, err = client.Write([]byte(first + "hello"))
	require.NoError(t, err)
	got := <-done
	return got.remote, got.body, got.err
}

func listen(t *testing.T, trusted string) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	prefixes, err := machine.ParseTrustedProxies(trusted)
	require.NoError(t, err)
	return machine.TrustProxies(ln, prefixes)
}

func TestTrustProxiesTakesTheSourceFromATrustedProxysHeader(t *testing.T) {
	remote, body, err := accepted(t, listen(t, "127.0.0.0/8"), proxyHeader)
	require.NoError(t, err)
	require.Equal(t, "203.0.113.9:5555", remote)
	require.Equal(t, "hello", body)
}

func TestTrustProxiesRefusesATrustedPeerThatSendsNoHeader(t *testing.T) {
	_, _, err := accepted(t, listen(t, "127.0.0.1"), "")
	require.Error(t, err)
}

func TestTrustProxiesRefusesAHeaderFromAPeerThatIsNotTrusted(t *testing.T) {
	_, _, err := accepted(t, listen(t, "10.0.0.0/8"), proxyHeader)
	require.Error(t, err)
}

func TestTrustProxiesLeavesAnUntrustedPeerItsOwnAddress(t *testing.T) {
	remote, body, err := accepted(t, listen(t, "10.0.0.0/8"), "")
	require.NoError(t, err)
	require.Contains(t, remote, "127.0.0.1:")
	require.Equal(t, "hello", body)
}

func TestTrustProxiesWithNoProxyReadsNoHeader(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	require.Same(t, ln, machine.TrustProxies(ln, nil))
}

func TestParseTrustedProxies(t *testing.T) {
	got, err := machine.ParseTrustedProxies(" 10.1.2.3/8, 192.0.2.7 ,,2001:db8::/32")
	require.NoError(t, err)
	require.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
	}, got)

	_, err = machine.ParseTrustedProxies("10.0.0.0/8,proxy.example")
	require.Error(t, err)

	none, err := machine.ParseTrustedProxies("")
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestAwaitIssuanceSharesOneCellAcrossNestedMiddleware(t *testing.T) {
	outer, outerRead := machine.AwaitIssuance(httptest.NewRequest(http.MethodPost, "/", nil))
	inner, innerRead := machine.AwaitIssuance(outer)
	subject := grn.New("acme", "operator", "manager")

	machine.ReportIssuance(inner, machine.Issuance{Subject: subject})

	for name, read := range map[string]func() (machine.Issuance, bool){"outer": outerRead, "inner": innerRead} {
		got, ok := read()
		require.True(t, ok, name)
		require.Equal(t, subject, got.Subject, name)
	}
}
