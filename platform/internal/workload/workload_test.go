package workload_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	tokenURL   = "https://machine.garam.test/oauth/token"
	clusterIss = "https://oidc.acme-cluster.example"
	connector  = "system:serviceaccount:garam-system:connector"
	domain     = "spiffe://acme.example"
	svidID     = "spiffe://acme.example/ns/garam-system/sa/connector"
)

var now = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

// signingKey is a private key and the public JWK a registration
// records of it.
type signingKey struct {
	private any
	public  jose.JSONWebKey
	alg     jose.SignatureAlgorithm
}

func rsaKey(t *testing.T, kid string) signingKey {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return signingKey{private: private, alg: jose.RS256,
		public: jose.JSONWebKey{Key: &private.PublicKey, KeyID: kid, Algorithm: "RS256", Use: "sig"}}
}

func ecKey(t *testing.T, kid string) signingKey {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return signingKey{private: private, alg: jose.ES256,
		public: jose.JSONWebKey{Key: &private.PublicKey, KeyID: kid, Algorithm: "ES256", Use: "sig"}}
}

func jwks(t *testing.T, keys ...signingKey) []byte {
	t.Helper()
	set := jose.JSONWebKeySet{}
	for _, k := range keys {
		set.Keys = append(set.Keys, k.public)
	}
	out, err := json.Marshal(set)
	require.NoError(t, err)
	return out
}

func sign(t *testing.T, key signingKey, claims jwt.Claims) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: key.alg,
		Key: jose.JSONWebKey{Key: key.private, KeyID: key.public.KeyID}}, (&jose.SignerOptions{}).WithType("JWT"))
	require.NoError(t, err)
	token, err := jwt.Signed(signer).Claims(claims).Serialize()
	require.NoError(t, err)
	return token
}

// serviceAccountClaims are a projected token's for the connector.
func serviceAccountClaims() jwt.Claims {
	return jwt.Claims{Issuer: clusterIss, Subject: connector, Audience: jwt.Audience{tokenURL},
		IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)), Expiry: jwt.NewNumericDate(now.Add(50 * time.Minute))}
}

// svidClaims are a JWT-SVID's for the connector.
func svidClaims() jwt.Claims {
	return jwt.Claims{Subject: svidID, Audience: jwt.Audience{tokenURL},
		IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)), Expiry: jwt.NewNumericDate(now.Add(5 * time.Minute))}
}

func TestVerify_AProjectedServiceAccountTokenOfTheRecordedIssuerProvesTheCluster(t *testing.T) {
	current, previous := rsaKey(t, "k2"), rsaKey(t, "k1")
	id, err := workload.NewIdentity(workload.KindKubernetes, clusterIss, connector, jwks(t, previous, current))
	require.NoError(t, err)
	assert.Equal(t, workload.AssertionTypeKubernetes, id.AssertionType())

	require.NoError(t, id.Verify(sign(t, current, serviceAccountClaims()), tokenURL, now))
	require.NoError(t, id.Verify(sign(t, previous, serviceAccountClaims()), tokenURL, now),
		"a key the set keeps while the cluster replaces it verifies too")

	other := rsaKey(t, "k2")
	for name, token := range map[string]string{
		"an issuer the registration does not name": sign(t, current, func() jwt.Claims {
			c := serviceAccountClaims()
			c.Issuer = "https://oidc.elsewhere.example"
			return c
		}()),
		"a key outside the recorded set": sign(t, other, serviceAccountClaims()),
		"a kid the set does not hold":    sign(t, rsaKey(t, "k9"), serviceAccountClaims()),
		"another ServiceAccount":         sign(t, current, withSubject(serviceAccountClaims(), "system:serviceaccount:default:x")),
		"another audience":               sign(t, current, withAudience(serviceAccountClaims(), "https://other.test")),
		"an expired token":               sign(t, current, withExpiry(serviceAccountClaims(), now.Add(-2*time.Minute))),
		"no expiry":                      sign(t, current, withNoExpiry(serviceAccountClaims())),
		"issued in the future":           sign(t, current, withIssued(serviceAccountClaims(), now.Add(10*time.Minute))),
		"no iat":                         sign(t, current, withNoIssued(serviceAccountClaims())),
		"living past the lifetime cap": sign(t, current, withIssued(withExpiry(serviceAccountClaims(),
			now.Add(time.Minute)), now.Add(time.Minute-workload.MaxProofLifetime-time.Second))),
		"unsigned (alg none)":           unsigned(t, serviceAccountClaims(), "k2"),
		"HS256 keyed by the public key": hmacSigned(t, current, serviceAccountClaims()),
		"not a JWT":                     "not-a-token",
	} {
		t.Run(name, func(t *testing.T) {
			err := id.Verify(token, tokenURL, now)
			require.ErrorIs(t, err, workload.ErrProofRefused)
			assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated))
		})
	}
}

func TestVerify_AJWTSVIDOfTheRecordedTrustDomainProvesTheCluster(t *testing.T) {
	bundle := ecKey(t, "td-1")
	id, err := workload.NewIdentity(workload.KindSPIFFE, domain, svidID, jwks(t, bundle))
	require.NoError(t, err)
	assert.Equal(t, workload.AssertionTypeSPIFFE, id.AssertionType())
	require.NoError(t, id.Verify(sign(t, bundle, svidClaims()), tokenURL, now))

	for name, token := range map[string]string{
		"a key of a bundle the registration does not name": sign(t, ecKey(t, "td-1"), svidClaims()),
		"another workload of the trust domain": sign(t, bundle,
			withSubject(svidClaims(), "spiffe://acme.example/ns/default/sa/x")),
		"another audience":              sign(t, bundle, withAudience(svidClaims(), "https://other.test")),
		"an expired SVID":               sign(t, bundle, withExpiry(svidClaims(), now.Add(-2*time.Minute))),
		"no exp":                        sign(t, bundle, withNoExpiry(svidClaims())),
		"no aud":                        sign(t, bundle, withNoAudience(svidClaims())),
		"unsigned (alg none)":           unsigned(t, svidClaims(), "td-1"),
		"HS256 keyed by the public key": hmacSigned(t, bundle, svidClaims()),
	} {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, id.Verify(token, tokenURL, now), workload.ErrProofRefused)
		})
	}
}

func TestNewIdentity_RefusesWhatARegistrationMayNotRecord(t *testing.T) {
	key := rsaKey(t, "k1")
	_, err := workload.NewIdentity(workload.KindKubernetes, clusterIss, connector, jwks(t, key))
	require.NoError(t, err, "control: an https issuer, a ServiceAccount and a public key")

	private := key
	private.public = jose.JSONWebKey{Key: key.private, KeyID: "k1", Algorithm: "RS256"}
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	require.NoError(t, err)
	tooMany := make([]signingKey, 0, workload.MaxKeys+1)
	for i := range workload.MaxKeys + 1 {
		tooMany = append(tooMany, ecKey(t, string(rune('a'+i))))
	}
	for name, args := range map[string]struct {
		kind            workload.Kind
		issuer, subject string
		jwks            []byte
	}{
		"an http issuer":                      {workload.KindKubernetes, "http://oidc.acme.example", connector, jwks(t, key)},
		"a subject that is no ServiceAccount": {workload.KindKubernetes, clusterIss, "connector", jwks(t, key)},
		"a private key":                       {workload.KindKubernetes, clusterIss, connector, jwks(t, private)},
		"a small RSA key": {workload.KindKubernetes, clusterIss, connector,
			jwks(t, signingKey{public: jose.JSONWebKey{Key: &small.PublicKey, KeyID: "s", Algorithm: "RS256"}})},
		"a key with no kid": {workload.KindKubernetes, clusterIss, connector,
			jwks(t, signingKey{public: jose.JSONWebKey{Key: key.public.Key, Algorithm: "RS256"}})},
		"two keys of one kid":                 {workload.KindKubernetes, clusterIss, connector, jwks(t, key, rsaKey(t, "k1"))},
		"no key":                              {workload.KindKubernetes, clusterIss, connector, []byte(`{"keys":[]}`)},
		"more keys than kept":                 {workload.KindSPIFFE, domain, svidID, jwks(t, tooMany...)},
		"a SPIFFE ID of another trust domain": {workload.KindSPIFFE, domain, "spiffe://other.example/x", jwks(t, key)},
		"a trust domain with a path":          {workload.KindSPIFFE, domain + "/x", svidID, jwks(t, key)},
		"the trust domain as the subject":     {workload.KindSPIFFE, domain, domain, jwks(t, key)},
		"an unknown kind":                     {workload.Kind("x509"), domain, svidID, jwks(t, key)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := workload.NewIdentity(args.kind, args.issuer, args.subject, args.jwks)
			assert.ErrorIs(t, err, workload.ErrIdentityInvalid)
		})
	}
}

func withSubject(c jwt.Claims, sub string) jwt.Claims  { c.Subject = sub; return c }
func withAudience(c jwt.Claims, aud string) jwt.Claims { c.Audience = jwt.Audience{aud}; return c }
func withExpiry(c jwt.Claims, at time.Time) jwt.Claims { c.Expiry = jwt.NewNumericDate(at); return c }
func withNoExpiry(c jwt.Claims) jwt.Claims             { c.Expiry = nil; return c }
func withIssued(c jwt.Claims, at time.Time) jwt.Claims { c.IssuedAt = jwt.NewNumericDate(at); return c }
func withNoIssued(c jwt.Claims) jwt.Claims             { c.IssuedAt = nil; return c }
func withNoAudience(c jwt.Claims) jwt.Claims           { c.Audience = nil; return c }

// unsigned is claims under a header of `alg: none` naming kid, with an
// empty signature: the token an algorithm-confusion attack sends.
func unsigned(t *testing.T, claims jwt.Claims, kid string) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "none", "typ": "JWT", "kid": kid})
	require.NoError(t, err)
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
}

// hmacSigned is claims signed HS256 under the DER of key's public half,
// which an attacker can read off the recorded set: the token that
// passes where a verifier lets the header pick the algorithm.
func hmacSigned(t *testing.T, key signingKey, claims jwt.Claims) string {
	t.Helper()
	secret, err := x509.MarshalPKIXPublicKey(key.public.Key)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256,
		Key: jose.JSONWebKey{Key: secret, KeyID: key.public.KeyID}}, (&jose.SignerOptions{}).WithType("JWT"))
	require.NoError(t, err)
	token, err := jwt.Signed(signer).Claims(claims).Serialize()
	require.NoError(t, err)
	return token
}
