// Package workload is what a cluster's workloads prove themselves by
// to garam at a bot's exchange (ADR-0362 decision 8): a projected
// Kubernetes ServiceAccount token checked against the keys of the
// cluster's own OIDC issuer, or a SPIFFE JWT-SVID checked against the
// JWT bundle of the cluster's own trust domain. The issuer or trust
// domain, the subject and the keys are what the cluster's registration
// recorded, so garam never fetches a key from an address the
// organization names. An X.509-SVID is not taken: it would need mutual
// TLS on the machine listener, whose callers present bearer tokens.
package workload

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/garamsh/garam/lib/errorx"
)

// Kind is which of the two a cluster's workloads prove themselves by.
type Kind string

const (
	// KindKubernetes is a projected ServiceAccount token, the
	// operator's default.
	KindKubernetes Kind = "kubernetes"
	// KindSPIFFE is a JWT-SVID of the cluster's own trust domain.
	KindSPIFFE Kind = "spiffe"
)

// The client_assertion_type each kind is presented under.
const (
	AssertionTypeKubernetes = "urn:garam:params:oauth:client-assertion-type:kubernetes-service-account"
	AssertionTypeSPIFFE     = "urn:ietf:params:oauth:client-assertion-type:jwt-spiffe"
)

// MaxKeys bounds the keys an identity holds: the one that signs and
// those it overlaps while the cluster replaces it.
const MaxKeys = 8

// minRSABits is the smallest RSA modulus a key may have.
const minRSABits = 2048

// algorithms are the signature algorithms a ServiceAccount token or a
// JWT-SVID is signed by.
var algorithms = []jose.SignatureAlgorithm{
	jose.RS256, jose.RS384, jose.RS512, jose.PS256, jose.PS384, jose.PS512, jose.ES256, jose.ES384,
}

// serviceAccount is a ServiceAccount's subject,
// system:serviceaccount:<namespace>:<name>.
var serviceAccount = regexp.MustCompile(`^system:serviceaccount:[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?:` +
	`[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)

// ErrIdentityInvalid is an identity a registration may not record.
var ErrIdentityInvalid = errorx.New(errorx.KindInvalidArgument, "workload: not an identity a cluster may record")

// ErrProofRefused is every way a presented proof fails, so the answer
// says nothing about which it was.
var ErrProofRefused = errorx.New(errorx.KindUnauthenticated, "workload: the proof does not verify")

// Identity is what a cluster's registration records its workloads
// prove themselves by. Only [NewIdentity] makes a non-zero one.
type Identity struct {
	kind    Kind
	issuer  string
	subject string
	keys    jose.JSONWebKeySet
}

// NewIdentity parses what a registration records. For
// [KindKubernetes], issuer is the cluster's OIDC issuer, an https URL,
// and subject the ServiceAccount the connector runs as. For
// [KindSPIFFE], issuer is the trust domain, spiffe://<trust domain>,
// and subject the connector's SPIFFE ID in it. jwks is the key set the
// tokens are checked against: one to [MaxKeys] public signing keys,
// each named by kid.
func NewIdentity(kind Kind, issuer, subject string, jwks []byte) (Identity, error) {
	switch kind {
	case KindKubernetes:
		u, err := url.Parse(issuer)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" ||
			u.Fragment != "" || !serviceAccount.MatchString(subject) {
			return Identity{}, ErrIdentityInvalid
		}
	case KindSPIFFE:
		domain, ok := trustDomain(issuer)
		if !ok || issuer != "spiffe://"+domain {
			return Identity{}, ErrIdentityInvalid
		}
		if sub, ok := trustDomain(subject); !ok || sub != domain || subject == issuer {
			return Identity{}, ErrIdentityInvalid
		}
	default:
		return Identity{}, ErrIdentityInvalid
	}
	var keys jose.JSONWebKeySet
	if err := json.Unmarshal(jwks, &keys); err != nil || len(keys.Keys) == 0 || len(keys.Keys) > MaxKeys {
		return Identity{}, ErrIdentityInvalid
	}
	seen := map[string]bool{}
	for _, key := range keys.Keys {
		if key.KeyID == "" || seen[key.KeyID] || !signingKey(key) {
			return Identity{}, ErrIdentityInvalid
		}
		seen[key.KeyID] = true
	}
	return Identity{kind: kind, issuer: issuer, subject: subject, keys: keys}, nil
}

// trustDomain answers the trust domain of a SPIFFE ID or of a trust
// domain's own name: a lower-case host with no port, user or query.
func trustDomain(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, "spiffe://")
	if !ok {
		return "", false
	}
	domain, path, _ := strings.Cut(rest, "/")
	if domain == "" || domain != strings.ToLower(domain) || strings.ContainsAny(domain, ":@?#%") ||
		strings.ContainsAny(path, "?#") || strings.HasSuffix(id, "/") || strings.Contains(path, "//") {
		return "", false
	}
	return domain, true
}

// signingKey reports whether key is the public half of an RSA key of
// at least [minRSABits] or an EC key on P-256 or P-384, for signing.
func signingKey(key jose.JSONWebKey) bool {
	if !key.Valid() || !key.IsPublic() || (key.Use != "" && key.Use != "sig") {
		return false
	}
	switch public := key.Key.(type) {
	case *rsa.PublicKey:
		return public.N.BitLen() >= minRSABits
	case *ecdsa.PublicKey:
		return public.Curve == elliptic.P256() || public.Curve == elliptic.P384()
	default:
		return false
	}
}

// Kind, Issuer and Subject are what the registration recorded.
func (i Identity) Kind() Kind      { return i.kind }
func (i Identity) Issuer() string  { return i.issuer }
func (i Identity) Subject() string { return i.subject }

// JWKS is the key set, as it is stored.
func (i Identity) JWKS() ([]byte, error) {
	out, err := json.Marshal(i.keys)
	if err != nil {
		return nil, errorx.Wrap(err, "workload: encode key set", errorx.KindInternal)
	}
	return out, nil
}

// AssertionType is the client_assertion_type a proof of this identity
// is presented under.
func (i Identity) AssertionType() string {
	if i.kind == KindSPIFFE {
		return AssertionTypeSPIFFE
	}
	return AssertionTypeKubernetes
}

// Verify answers nil where token is a proof of this identity for
// audience at now: signed by a key of the set its header names, of the
// recorded subject, naming audience among its `aud`, with an `exp` that
// has not passed. A ServiceAccount token also names the recorded
// issuer; a JWT-SVID's subject is in the recorded trust domain by
// [NewIdentity]. Every failure is [ErrProofRefused].
func (i Identity) Verify(token, audience string, now time.Time) error {
	parsed, err := jwt.ParseSigned(token, algorithms)
	if err != nil || len(parsed.Headers) != 1 {
		return ErrProofRefused
	}
	keys := i.keys.Key(parsed.Headers[0].KeyID)
	if parsed.Headers[0].KeyID == "" || len(keys) != 1 {
		return ErrProofRefused
	}
	var claims jwt.Claims
	if err := parsed.Claims(keys[0].Key, &claims); err != nil {
		return ErrProofRefused
	}
	expected := jwt.Expected{Subject: i.subject, AnyAudience: jwt.Audience{audience}, Time: now}
	if i.kind == KindKubernetes {
		expected.Issuer = i.issuer
	}
	if claims.Expiry == nil || claims.ValidateWithLeeway(expected, jwt.DefaultLeeway) != nil {
		return ErrProofRefused
	}
	return nil
}
