package authn_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	appleTestClientID = "sh.garam.test.signin"
	appleTestTeamID   = "TEAM000001"
	appleTestKeyID    = "KEY0000001"
	appleTestVerifier = "verifier-0123456789"
)

// appleTestKey is a fresh P-256 key as a .p8 file holds it.
func appleTestKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func newTestAppleProvider(t *testing.T, issuer *fakeIssuer, p8 []byte) authn.FormPostProvider {
	t.Helper()
	p, err := authn.NewAppleProvider(context.Background(), authn.AppleConfig{
		ClientID:    appleTestClientID,
		TeamID:      appleTestTeamID,
		KeyID:       appleTestKeyID,
		PrivateKey:  p8,
		RedirectURL: "https://garam.example/v1/auth/callback/apple",
		Issuer:      issuer.srv.URL,
	})
	require.NoError(t, err)
	return p
}

// appleNonce is the nonce the provider sent for appleTestVerifier, read
// off its authorization URL as Apple would read it.
func appleNonce(t *testing.T, p authn.Provider) string {
	t.Helper()
	u, err := url.Parse(p.AuthCodeURL("state-1", appleTestVerifier))
	require.NoError(t, err)
	nonce := u.Query().Get("nonce")
	require.NotEmpty(t, nonce)
	return nonce
}

// appleClaims is an ID token Apple would issue for the flow.
func appleClaims(issuer *fakeIssuer, nonce string) map[string]any {
	return map[string]any{
		"iss":   issuer.srv.URL,
		"sub":   "001234.0123456789abcdef0123456789abcdef.0042",
		"aud":   appleTestClientID,
		"exp":   time.Now().Add(time.Hour).Unix(),
		"iat":   time.Now().Unix(),
		"nonce": nonce,
		"email": "ada@example.com",
	}
}

func TestAppleProvider_AuthCodeURL(t *testing.T) {
	issuer := newFakeIssuer(t)
	_, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	assert.Equal(t, "apple", p.Name())

	u, err := url.Parse(p.AuthCodeURL("state-1", appleTestVerifier))
	require.NoError(t, err)
	q := u.Query()
	assert.Equal(t, "state-1", q.Get("state"))
	assert.Equal(t, appleTestClientID, q.Get("client_id"))
	assert.Equal(t, "form_post", q.Get("response_mode"))
	assert.Equal(t, "name email", q.Get("scope"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.NotEmpty(t, q.Get("code_challenge"))
	assert.NotEmpty(t, q.Get("nonce"))
	assert.NotEqual(t, q.Get("code_challenge"), q.Get("nonce"), "the nonce is not the challenge")
	assert.NotContains(t, u.String(), appleTestVerifier, "the verifier never leaves the browser's cookie")

	other, err := url.Parse(p.AuthCodeURL("state-1", "another-verifier"))
	require.NoError(t, err)
	assert.NotEqual(t, q.Get("nonce"), other.Query().Get("nonce"), "each flow's nonce is its own")
}

func TestAppleProvider_Exchange(t *testing.T) {
	issuer := newFakeIssuer(t)
	key, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	issuer.claims = appleClaims(issuer, appleNonce(t, p))

	identity, err := p.Exchange(context.Background(), "code", appleTestVerifier)
	require.NoError(t, err)
	assert.Equal(t, authn.AppleSubject("001234.0123456789abcdef0123456789abcdef.0042"), identity.Subject)
	assert.Regexp(t, `^apple-[0-9a-f]{32}$`, identity.Subject)
	assert.Empty(t, identity.Nickname, "neither an email address nor the subject is a name")

	// The client secret is an ES256 JWT the team's key signed, naming
	// the team, the Services ID and the issuer, short-lived.
	form := issuer.tokenForm
	assert.Equal(t, appleTestClientID, form.Get("client_id"))
	assert.Equal(t, appleTestVerifier, form.Get("code_verifier"))
	secret, err := jwt.ParseSigned(form.Get("client_secret"), []jose.SignatureAlgorithm{jose.ES256})
	require.NoError(t, err)
	require.Len(t, secret.Headers, 1)
	assert.Equal(t, appleTestKeyID, secret.Headers[0].KeyID)
	var claims jwt.Claims
	require.NoError(t, secret.Claims(&key.PublicKey, &claims))
	assert.Equal(t, appleTestTeamID, claims.Issuer)
	assert.Equal(t, appleTestClientID, claims.Subject)
	assert.Equal(t, jwt.Audience{issuer.srv.URL}, claims.Audience)
	require.NotNil(t, claims.Expiry)
	assert.LessOrEqual(t, claims.Expiry.Time().Sub(claims.IssuedAt.Time()), 10*time.Minute)
	require.NoError(t, claims.Validate(jwt.Expected{Time: time.Now()}))
}

func TestAppleProvider_ExchangePrivateRelayIsNotTheNickname(t *testing.T) {
	issuer := newFakeIssuer(t)
	_, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	issuer.claims = appleClaims(issuer, appleNonce(t, p))
	issuer.claims["email"] = "x7k2p9q4mz@privaterelay.appleid.com"

	identity, err := p.Exchange(context.Background(), "code", appleTestVerifier)
	require.NoError(t, err)
	assert.Empty(t, identity.Nickname)
}

// TestAppleProvider_ExchangeRefuses holds every check the ID token
// passes through: each case breaks one, and none signs anyone in.
func TestAppleProvider_ExchangeRefuses(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(f *fakeIssuer, claims map[string]any)
	}{
		{"bad signature", func(f *fakeIssuer, _ map[string]any) { f.tamper = true }},
		{"wrong audience", func(_ *fakeIssuer, c map[string]any) { c["aud"] = "sh.garam.other" }},
		{"wrong issuer", func(_ *fakeIssuer, c map[string]any) { c["iss"] = "https://appleid.example" }},
		{"expired", func(_ *fakeIssuer, c map[string]any) {
			c["iat"] = time.Now().Add(-2 * time.Hour).Unix()
			c["exp"] = time.Now().Add(-time.Hour).Unix()
		}},
		{"nonce mismatch", func(_ *fakeIssuer, c map[string]any) { c["nonce"] = "another-flows-nonce" }},
		{"nonce missing", func(_ *fakeIssuer, c map[string]any) { delete(c, "nonce") }},
		{"subject missing", func(_ *fakeIssuer, c map[string]any) { delete(c, "sub") }},
		{"issued in the future", func(_ *fakeIssuer, c map[string]any) {
			c["iat"] = time.Now().Add(10 * time.Minute).Unix()
		}},
		{"issued-at missing", func(_ *fakeIssuer, c map[string]any) { delete(c, "iat") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			issuer := newFakeIssuer(t)
			_, p8 := appleTestKey(t)
			p := newTestAppleProvider(t, issuer, p8)
			issuer.claims = appleClaims(issuer, appleNonce(t, p))
			tc.mutate(issuer, issuer.claims)

			identity, err := p.Exchange(context.Background(), "code", appleTestVerifier)
			require.Error(t, err)
			assert.Nil(t, identity)
			assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "kind: %v", err)
		})
	}
}

// TestAppleProvider_ExchangeRefusesAnotherAlgorithm holds the verifier
// to RS256, Apple's algorithm, whatever discovery lists: here the issuer
// lists ES256 and publishes the key that signed the token, so only the
// pin refuses it. The same issuer signing RS256 is the control.
func TestAppleProvider_ExchangeRefusesAnotherAlgorithm(t *testing.T) {
	for _, es256 := range []bool{false, true} {
		issuer := newFakeIssuer(t)
		if es256 {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			require.NoError(t, err)
			issuer.ecKey = key
		}
		_, p8 := appleTestKey(t)
		p := newTestAppleProvider(t, issuer, p8)
		issuer.claims = appleClaims(issuer, appleNonce(t, p))

		identity, err := p.Exchange(context.Background(), "code", appleTestVerifier)
		if !es256 {
			require.NoError(t, err)
			continue
		}
		require.Error(t, err)
		assert.Nil(t, identity)
		assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "kind: %v", err)
	}
}

// TestAppleProvider_ExchangeRefusesAnotherFlowsToken holds the nonce to
// the flow: a token issued for one verifier does not complete another.
func TestAppleProvider_ExchangeRefusesAnotherFlowsToken(t *testing.T) {
	issuer := newFakeIssuer(t)
	_, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	issuer.claims = appleClaims(issuer, appleNonce(t, p))

	_, err := p.Exchange(context.Background(), "code", "a-different-verifier")
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "kind: %v", err)
	assert.Contains(t, err.Error(), "nonce")
}

func TestNewAppleProvider_RefusesAKeyThatCannotSign(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	rsaDER, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	require.NoError(t, err)
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	p384DER, err := x509.MarshalPKCS8PrivateKey(p384)
	require.NoError(t, err)
	tests := []struct {
		name string
		key  []byte
	}{
		{"empty", nil},
		{"not PEM", []byte("-----not a key-----")},
		{"not PKCS#8", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("garbage")})},
		{"RSA", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaDER})},
		{"P-384", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p384DER})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The issuer is unreachable: the key is refused before any
			// round trip.
			_, err := authn.NewAppleProvider(context.Background(), authn.AppleConfig{
				ClientID:   appleTestClientID,
				TeamID:     appleTestTeamID,
				KeyID:      appleTestKeyID,
				PrivateKey: tc.key,
				Issuer:     "http://127.0.0.1:1",
			})
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "kind: %v", err)
		})
	}
}

func TestNewAppleProvider_RefusesMissingIdentifiers(t *testing.T) {
	_, p8 := appleTestKey(t)
	_, err := authn.NewAppleProvider(context.Background(), authn.AppleConfig{
		ClientID:   appleTestClientID,
		PrivateKey: p8,
		Issuer:     "http://127.0.0.1:1",
	})
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "kind: %v", err)
}

// TestAppleProvider_FormCancelled tells the person's cancel apart from
// any other error Apple posts, and from a post carrying none.
func TestAppleProvider_FormCancelled(t *testing.T) {
	issuer := newFakeIssuer(t)
	_, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	assert.True(t, p.FormCancelled(url.Values{"error": {"user_cancelled_authorize"}}))
	assert.False(t, p.FormCancelled(url.Values{"error": {"invalid_request"}}))
	assert.False(t, p.FormCancelled(url.Values{"code": {"ok"}}))
}

func TestAppleProvider_FormNickname(t *testing.T) {
	issuer := newFakeIssuer(t)
	_, p8 := appleTestKey(t)
	p := newTestAppleProvider(t, issuer, p8)
	long := ""
	for range 100 {
		long += "가"
	}
	tests := []struct {
		name string
		user string
		want string
	}{
		{"first authorization", `{"name":{"firstName":"Ada","lastName":"Lovelace"},"email":"ada@example.com"}`, "Ada Lovelace"},
		{"first name only", `{"name":{"firstName":"Ada"}}`, "Ada"},
		{"later authorization", "", ""},
		{"not JSON", "Ada", ""},
		{"control characters", `{"name":{"firstName":"Ada\u0000\n","lastName":" Lovelace\u001b"}}`, "Ada Lovelace"},
		{"an email address", `{"name":{"firstName":"ada@example.com"}}`, ""},
		{"a direction character", `{"name":{"firstName":"Ada\u202e"}}`, "Ada"},
		{"bounded", `{"name":{"firstName":"` + long + `"}}`, long[:64*len("가")]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			if tc.user != "" {
				form.Set("user", tc.user)
			}
			assert.Equal(t, tc.want, p.FormNickname(form))
		})
	}
}

// TestAppleProvider_ExchangeVerifiedEmail: Apple sends email_verified
// as a boolean or a string, and a private relay address is told
// apart: nobody mails an invitation to it.
func TestAppleProvider_ExchangeVerifiedEmail(t *testing.T) {
	cases := []struct {
		email    string
		verified any
		want     string
		relayed  bool
	}{
		{"ada@example.com", true, "ada@example.com", false},
		{"ada@example.com", "true", "ada@example.com", false},
		{"ada@example.com", "false", "", false},
		{"ada@example.com", nil, "", false},
		{"x7k2p9q4mz@privaterelay.appleid.com", true, "x7k2p9q4mz@privaterelay.appleid.com", true},
	}
	for _, c := range cases {
		issuer := newFakeIssuer(t)
		_, p8 := appleTestKey(t)
		p := newTestAppleProvider(t, issuer, p8)
		issuer.claims = appleClaims(issuer, appleNonce(t, p))
		issuer.claims["email"] = c.email
		if c.verified != nil {
			issuer.claims["email_verified"] = c.verified
		}

		identity, err := p.Exchange(context.Background(), "code", appleTestVerifier)
		require.NoError(t, err)
		assert.Equal(t, c.want, identity.VerifiedEmail, "%s %v", c.email, c.verified)
		assert.Equal(t, c.relayed, identity.EmailRelayed, "%s %v", c.email, c.verified)
		assert.Equal(t, c.want != "", identity.EmailVouched, "%s %v", c.email, c.verified)
	}
}
