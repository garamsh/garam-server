// Package spiffe is how a program inside our servers proves itself to
// another and checks the other (ADR-0337): mutual TLS 1.3 with
// X.509-SVIDs, each side presenting its own and refusing a peer whose
// SVID does not chain to the trust bundle or whose SPIFFE ID is not the
// one it expects. The pair and the bundle are read from their files on
// every handshake, so a renewed one is taken without a restart, as the
// machine listener reads its pair (ADR-0040).
package spiffe

import (
	"crypto/tls"
	"crypto/x509"
	"net/url"
	"os"

	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam/lib/errorx"
)

// Source is one program's SVID and the trust bundle it checks a peer
// against, in one trust domain.
type Source struct {
	trustDomain string
	pair        *keyfile.Pair
	bundleFile  string
}

// NewSource reads the program's SVID from certFile and keyFile and the
// trust bundle from bundleFile, refusing what it cannot read now, an
// SVID that names no SPIFFE ID of trustDomain among them.
func NewSource(trustDomain, certFile, keyFile, bundleFile string) (*Source, error) {
	if trustDomain == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "spiffe: no trust domain")
	}
	pair, err := keyfile.NewPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	s := &Source{trustDomain: trustDomain, pair: pair, bundleFile: bundleFile}
	if _, err := s.bundle(); err != nil {
		return nil, err
	}
	own, err := s.pair.Get()
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(own.Certificate[0])
	if err != nil {
		return nil, errorx.Wrap(err, "spiffe: own SVID", errorx.KindInvalidArgument)
	}
	if _, err := s.id(leaf); err != nil {
		return nil, errorx.Wrap(err, "spiffe: own SVID")
	}
	return s, nil
}

// ServerConfig answers a listener's TLS configuration that requires a
// client SVID naming peer.
func (s *Source) ServerConfig(peer string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2"},
		ClientAuth: tls.RequireAnyClientCert,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return s.pair.Get()
		},
		VerifyPeerCertificate: s.verify(peer),
	}
}

// ClientConfig answers a client's TLS configuration that presents this
// program's SVID and takes only a server whose SVID names peer.
//
// The standard verification is replaced, not skipped: an SVID names a
// SPIFFE ID and no host, so the chain and the ID are checked by verify.
func (s *Source) ClientConfig(peer string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2"},
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return s.pair.Get()
		},
		InsecureSkipVerify:    true,
		VerifyPeerCertificate: s.verify(peer),
	}
}

// verify takes a peer whose SVID chains to the bundle, as the files
// hold it now, and names exactly peer.
func (s *Source) verify(peer string) func([][]byte, [][]*x509.Certificate) error {
	return func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errorx.New(errorx.KindUnauthenticated, "spiffe: the peer presented no SVID")
		}
		certs := make([]*x509.Certificate, 0, len(raw))
		for _, der := range raw {
			c, err := x509.ParseCertificate(der)
			if err != nil {
				return errorx.Wrap(err, "spiffe: the peer's SVID", errorx.KindUnauthenticated)
			}
			certs = append(certs, c)
		}
		roots, err := s.bundle()
		if err != nil {
			return err
		}
		intermediates := x509.NewCertPool()
		for _, c := range certs[1:] {
			intermediates.AddCert(c)
		}
		if _, err := certs[0].Verify(x509.VerifyOptions{
			Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
		}); err != nil {
			return errorx.Wrap(err, "spiffe: the peer's SVID does not chain to the trust bundle", errorx.KindUnauthenticated)
		}
		id, err := s.id(certs[0])
		if err != nil {
			return err
		}
		if id != peer {
			return errorx.New(errorx.KindUnauthenticated, "spiffe: the peer is not the program expected")
		}
		return nil
	}
}

// id answers the one SPIFFE ID c names, of this trust domain.
func (s *Source) id(c *x509.Certificate) (string, error) {
	if len(c.URIs) != 1 {
		return "", errorx.New(errorx.KindUnauthenticated, "spiffe: an SVID names exactly one URI")
	}
	u := c.URIs[0]
	if u.Scheme != "spiffe" || u.Host != s.trustDomain || u.Path == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" {
		return "", errorx.New(errorx.KindUnauthenticated, "spiffe: the SVID's URI is no SPIFFE ID of the trust domain")
	}
	return u.String(), nil
}

// bundle answers the trust bundle as its file holds it now.
func (s *Source) bundle() (*x509.CertPool, error) {
	pemBytes, err := os.ReadFile(s.bundleFile)
	if err != nil {
		return nil, errorx.Wrap(err, "spiffe: trust bundle", errorx.KindInvalidArgument)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, errorx.New(errorx.KindInvalidArgument, "spiffe: the trust bundle holds no certificate")
	}
	return pool, nil
}

// ValidID refuses a setting that is not a whole SPIFFE ID of
// trustDomain: a peer is named by its whole ID, never a prefix
// (ADR-0337 decision 5).
func ValidID(trustDomain, id string) error {
	u, err := url.Parse(id)
	if err != nil || u.Scheme != "spiffe" || u.Host != trustDomain || u.Path == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.String() != id {
		return errorx.New(errorx.KindInvalidArgument, "spiffe: "+id+" is not a SPIFFE ID of "+trustDomain)
	}
	return nil
}
