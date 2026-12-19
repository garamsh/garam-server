package spiffe_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/spiffe"
)

const (
	trustDomain = "garam.test"
	apiID       = "spiffe://garam.test/ns/garam/sa/garam-api"
	machineID   = "spiffe://garam.test/ns/garam/sa/garam-machine"
)

// authority is a CA of one trust domain that signs SVIDs.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	der  []byte
}

func newAuthority(t *testing.T) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "trust domain"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return &authority{cert: cert, key: key, der: der}
}

// source writes an SVID naming id, signed by a, and the bundle of
// bundle, and answers the Source that reads them.
func (a *authority) source(t *testing.T, id string, bundle *authority) *spiffe.Source {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	u, err := url.Parse(id)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), URIs: []*url.URL{u},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	dir := t.TempDir()
	write := func(name, kind string, b []byte) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}), 0o600))
		return path
	}
	s, err := spiffe.NewSource(trustDomain, write("svid.pem", "CERTIFICATE", der),
		write("svid.key", "EC PRIVATE KEY", keyDER), write("bundle.pem", "CERTIFICATE", bundle.der))
	require.NoError(t, err)
	return s
}

// call serves server's configuration, as the relay's listener does,
// dials it with client's, and answers the error of the call.
func call(t *testing.T, server, client *tls.Config) error {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	srv := &http.Server{
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }),
		TLSConfig: server, Protocols: protocols, ReadHeaderTimeout: time.Second,
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() { _ = srv.ServeTLS(listener, "", "") }()
	defer func() { _ = srv.Close() }()
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: client, ForceAttemptHTTP2: true, Protocols: protocols}}
	resp, err := c.Get("https://" + listener.Addr().String())
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 2, resp.ProtoMajor, "HTTP/2")
	return nil
}

// TestSource_TakesOnlyThePeerItNamesInItsTrustDomain holds ADR-0337
// decision 1 at the relay's two ends: each side presents its SVID, and
// a peer whose SVID names another ID, chains to another authority or
// is absent is refused.
func TestSource_TakesOnlyThePeerItNamesInItsTrustDomain(t *testing.T) {
	ours := newAuthority(t)
	api := ours.source(t, apiID, ours)
	machine := ours.source(t, machineID, ours)

	require.NoError(t, call(t, machine.ServerConfig(apiID), api.ClientConfig(machineID)))

	assert.Error(t, call(t, machine.ServerConfig(apiID), machine.ClientConfig(machineID)),
		"the relay refuses a program that is not serve api")
	assert.Error(t, call(t, machine.ServerConfig(apiID), api.ClientConfig(apiID)),
		"serve api refuses a relay that is not serve machine")

	theirs := newAuthority(t)
	impostor := theirs.source(t, apiID, ours)
	assert.Error(t, call(t, machine.ServerConfig(apiID), impostor.ClientConfig(machineID)),
		"an SVID of the same ID from another authority")

	bare := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13} //nolint:gosec // the client without an SVID is under test.
	assert.Error(t, call(t, machine.ServerConfig(apiID), bare), "a client with no SVID")
}

func TestValidID_TakesAWholeIDOfTheTrustDomainAlone(t *testing.T) {
	assert.NoError(t, spiffe.ValidID(trustDomain, apiID))
	for _, id := range []string{"", "spiffe://garam.test", "spiffe://other.test/ns/garam/sa/garam-api",
		"https://garam.test/ns/garam/sa/garam-api", apiID + "?x=1", apiID + "#f"} {
		assert.Error(t, spiffe.ValidID(trustDomain, id), id)
	}
}
