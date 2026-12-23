package authn_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam/lib/errorx"
)

// fakeIssuer is a minimal OIDC issuer: discovery, JWKS, and a token
// endpoint that returns a signed ID token.
type fakeIssuer struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
	// tamper breaks the ID token signature before returning it.
	tamper bool
	// tokenForm is the form the token endpoint last received.
	tokenForm url.Values
	// ecKey, where set, is published beside the RSA key, listed in
	// discovery, and signs the ID token as ES256 instead.
	ecKey *ecdsa.PrivateKey
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	f := &fakeIssuer{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(t, w, map[string]any{
			"issuer":                                f.srv.URL,
			"authorization_endpoint":                f.srv.URL + "/v1/auth",
			"token_endpoint":                        f.srv.URL + "/token",
			"jwks_uri":                              f.srv.URL + "/keys",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": f.algs(),
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		keys := []map[string]any{{
			"kty": "RSA",
			"kid": "test",
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   "AQAB",
		}}
		if f.ecKey != nil {
			x, y := f.ecKey.X.FillBytes(make([]byte, 32)), f.ecKey.Y.FillBytes(make([]byte, 32))
			keys = append(keys, map[string]any{
				"kty": "EC",
				"kid": "ec",
				"use": "sig",
				"alg": "ES256",
				"crv": "P-256",
				"x":   base64.RawURLEncoding.EncodeToString(x),
				"y":   base64.RawURLEncoding.EncodeToString(y),
			})
		}
		writeTestJSON(t, w, map[string]any{"keys": keys})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		require.NotEmpty(t, r.Form.Get("code"), "authorization code")
		require.NotEmpty(t, r.Form.Get("code_verifier"), "PKCE verifier")
		f.tokenForm = r.PostForm
		writeTestJSON(t, w, map[string]any{
			"access_token": "at",
			"token_type":   "Bearer",
			"id_token":     f.idToken(t),
		})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// algs is what discovery lists the issuer as signing with.
func (f *fakeIssuer) algs() []string {
	if f.ecKey != nil {
		return []string{"RS256", "ES256"}
	}
	return []string{"RS256"}
}

// idToken signs the configured claims as a RS256 JWT, or as ES256
// where ecKey is set.
func (f *fakeIssuer) idToken(t *testing.T) string {
	t.Helper()
	if f.ecKey != nil {
		payload, err := json.Marshal(f.claims)
		require.NoError(t, err)
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256,
			Key: jose.JSONWebKey{Key: f.ecKey, KeyID: "ec"}}, (&jose.SignerOptions{}).WithType("JWT"))
		require.NoError(t, err)
		signed, err := signer.Sign(payload)
		require.NoError(t, err)
		compact, err := signed.CompactSerialize()
		require.NoError(t, err)
		return compact
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`))
	payload, err := json.Marshal(f.claims)
	require.NoError(t, err)
	body := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	if f.tamper {
		sig[0] ^= 0xff
	}
	return body + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func writeTestJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(w).Encode(v))
}

func TestGoogleProvider_Exchange(t *testing.T) {
	issuer := newFakeIssuer(t)
	ctx := context.Background()
	p, err := authn.NewGoogleProvider(ctx, authn.GoogleConfig{
		ClientID:     "client-id",
		ClientSecret: "secret",
		RedirectURL:  "http://localhost:8080/v1/auth/callback/google",
		Issuer:       issuer.srv.URL,
	})
	require.NoError(t, err)
	assert.Equal(t, "google", p.Name())

	issuer.claims = map[string]any{
		"iss":   issuer.srv.URL,
		"sub":   "117421510527410544321",
		"aud":   "client-id",
		"exp":   time.Now().Add(time.Hour).Unix(),
		"iat":   time.Now().Unix(),
		"name":  "Ada Lovelace",
		"email": "ada@example.com",
	}
	identity, err := p.Exchange(ctx, "code", "verifier")
	require.NoError(t, err)
	assert.Equal(t, "117421510527410544321", identity.Subject)
	assert.Equal(t, "Ada Lovelace", identity.Nickname)

	for name, claimed := range map[string]any{"no name": nil, "an email address as the name": "ada@example.com"} {
		issuer.claims["name"] = claimed
		identity, err := p.Exchange(ctx, "code", "verifier")
		require.NoError(t, err, name)
		assert.Equal(t, identity.Subject, identity.Nickname, name)
	}
}

func TestGoogleProvider_ExchangeBadSignature(t *testing.T) {
	issuer := newFakeIssuer(t)
	issuer.tamper = true
	ctx := context.Background()
	p, err := authn.NewGoogleProvider(ctx, authn.GoogleConfig{
		ClientID: "client-id",
		Issuer:   issuer.srv.URL,
	})
	require.NoError(t, err)
	issuer.claims = map[string]any{
		"iss": issuer.srv.URL,
		"sub": "1",
		"aud": "client-id",
		"exp": time.Now().Add(time.Hour).Unix(),
	}
	_, err = p.Exchange(ctx, "code", "verifier")
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), fmt.Sprintf("kind: %v", err))
}

func TestGoogleProvider_AuthCodeURL(t *testing.T) {
	issuer := newFakeIssuer(t)
	p, err := authn.NewGoogleProvider(context.Background(), authn.GoogleConfig{
		ClientID:    "client-id",
		RedirectURL: "http://localhost:8080/v1/auth/callback/google",
		Issuer:      issuer.srv.URL,
	})
	require.NoError(t, err)
	authURL := p.AuthCodeURL("state-1", "verifier-1")
	assert.Contains(t, authURL, "state=state-1")
	assert.Contains(t, authURL, "code_challenge=")
	assert.Contains(t, authURL, "code_challenge_method=S256")
	assert.Contains(t, authURL, "client_id=client-id")
}

func TestNewGoogleProvider_DiscoveryFailure(t *testing.T) {
	_, err := authn.NewGoogleProvider(context.Background(), authn.GoogleConfig{
		ClientID: "client-id",
		Issuer:   "http://127.0.0.1:1",
	})
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable))
}

// TestGoogleProvider_ExchangeVerifiedEmail: the address is the
// verified one only where Google says it verified it.
func TestGoogleProvider_ExchangeVerifiedEmail(t *testing.T) {
	issuer := newFakeIssuer(t)
	ctx := context.Background()
	p, err := authn.NewGoogleProvider(ctx, authn.GoogleConfig{
		ClientID:     "client-id",
		ClientSecret: "secret",
		RedirectURL:  "http://localhost:8080/v1/auth/callback/google",
		Issuer:       issuer.srv.URL,
	})
	require.NoError(t, err)
	for _, verified := range []bool{true, false} {
		issuer.claims = map[string]any{
			"iss":            issuer.srv.URL,
			"sub":            "117421510527410544321",
			"aud":            "client-id",
			"exp":            time.Now().Add(time.Hour).Unix(),
			"iat":            time.Now().Unix(),
			"email":          "ada@example.com",
			"email_verified": verified,
		}
		identity, err := p.Exchange(ctx, "code", "verifier")
		require.NoError(t, err)
		want := ""
		if verified {
			want = "ada@example.com"
		}
		assert.Equal(t, want, identity.VerifiedEmail, "email_verified %v", verified)
	}
}
