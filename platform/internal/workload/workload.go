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
	"encoding/json"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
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

// ClockSkew is how far a proof's dates, and a bot assertion's beside
// it, may be read from garam's clock: the cluster's clock is its own.
const ClockSkew = 30 * time.Second

// MaxProofLifetime bounds exp - iat of a proof (interface 4 WID-5). A
// projected ServiceAccount token lives ten minutes at least, so this is
// the shortest bound the default kind meets. A proof presented again
// obtains nothing alone: the exchange also takes the instance key's
// signature over a jti it spends once.
const MaxProofLifetime = time.Hour

// MaxKeys bounds the keys an identity holds: the one that signs and
// those it overlaps while the cluster replaces it (WID-1).
const MaxKeys = connection.MaxWorkloadKeys

// algorithms are the signature algorithms a ServiceAccount token or a
// JWT-SVID is signed by.
var algorithms = []jose.SignatureAlgorithm{
	jose.RS256, jose.RS384, jose.RS512, jose.PS256, jose.PS384, jose.PS512, jose.ES256, jose.ES384,
}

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
	// The form is interface 4's WID-1, checked by the specification's
	// own check, so garam and every other server hold one form.
	err := connection.CheckWorkloadIdentity(connection.WorkloadIdentity{
		Kind: string(kind), Issuer: issuer, Subject: subject, JWKS: jwks,
	})
	if err != nil {
		return Identity{}, ErrIdentityInvalid
	}
	var keys jose.JSONWebKeySet
	if err := json.Unmarshal(jwks, &keys); err != nil {
		return Identity{}, ErrIdentityInvalid
	}
	return Identity{kind: kind, issuer: issuer, subject: subject, keys: keys}, nil
}

// ParseIdentity reads raw as interface 4's WorkloadIdentity, the
// member a registration or the workload identity route carries, and
// parses it as [NewIdentity] does. Every failure is
// [ErrIdentityInvalid].
func ParseIdentity(raw json.RawMessage) (Identity, error) {
	var wire connection.WorkloadIdentity
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Identity{}, ErrIdentityInvalid
	}
	return NewIdentity(Kind(wire.Kind), wire.Issuer, wire.Subject, wire.JWKS)
}

// Wire is id in interface 4's WorkloadIdentity form, as a route
// answers it.
func (i Identity) Wire() (connection.WorkloadIdentity, error) {
	jwks, err := i.JWKS()
	if err != nil {
		return connection.WorkloadIdentity{}, err
	}
	return connection.WorkloadIdentity{Kind: string(i.kind), Issuer: i.issuer, Subject: i.subject, JWKS: jwks}, nil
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
// audience at now: signed by an asymmetric algorithm under a key of the
// set its header names, of the recorded subject, naming audience among
// its `aud`, with an `iat` and an `exp` at most [MaxProofLifetime]
// after it that has not passed, each read within [ClockSkew]. A
// ServiceAccount token also names the recorded issuer; a JWT-SVID's
// subject is in the recorded trust domain by [NewIdentity]. Every
// failure is [ErrProofRefused].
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
	if claims.Expiry == nil || claims.IssuedAt == nil ||
		claims.Expiry.Time().Sub(claims.IssuedAt.Time()) > MaxProofLifetime ||
		claims.ValidateWithLeeway(expected, ClockSkew) != nil {
		return ErrProofRefused
	}
	return nil
}
