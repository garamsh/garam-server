package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

const (
	consoleCallback = "https://console.garam.test/auth/callback"
	desktopCallback = "http://127.0.0.1/callback"
)

// oidcStack is the browser listener over TLS, serving garam's issuer
// with a web client, the console, and a native client, the desktop app,
// registered, as `serve api` wires them (garam ADR 0340). The issuer
// identifier is the listener's own address under /api, so an OIDC
// library reads everything from it. ada holds a browser session on the
// issuer's host, the sign-in a code is issued on.
type oidcStack struct {
	identifier string
	// ctx carries the HTTP client that trusts the listener, which the
	// OIDC and OAuth libraries use.
	ctx      context.Context
	client   *http.Client
	siteSign string
	ada      grn.GRN
}

func newOIDCStack(t *testing.T) *oidcStack {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	truncate(t, p)
	users, orgs, sessions := userpg.New(p), orgpg.New(p), authnpg.NewSessionStore(p)
	s := &oidcStack{ada: grn.New(grn.RootOwner, user.ServiceType, "ada")}
	require.NoError(t, users.Create(ctx, user.New(s.ada, "Ada")))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, sessions.Create(ctx, token, authn.NewSession(s.ada, time.Hour)))
	s.siteSign = token

	listener, issuer := issuerAt(t, p)
	s.identifier = listener.URL + "/api"
	srv := api.NewServer(users, orgs, botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, authnpg.NewPasswordCredentialStore(p), nil, nil, newCurrentDecisions(p), cli.NewAuthorityService(p, newCurrentDecisions(p)),
		api.Config{SessionTTL: time.Hour}).WithIdentity(issuer)
	handler := apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError})
	listener.Config.Handler = http.StripPrefix("/api", handler)

	s.client = listener.Client()
	s.ctx = oidc.ClientContext(ctx, s.client)
	return s
}

// issuerAt answers a listener over TLS that serves nothing yet, and
// garam's issuer under its /api with the console and the desktop app
// registered.
func issuerAt(t *testing.T, p *pgxpool.Pool) (*httptest.Server, *identity.Issuer) {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)

	listener := httptest.NewUnstartedServer(nil)
	listener.StartTLS()
	t.Cleanup(listener.Close)
	users, sessions := userpg.New(p), authnpg.NewSessionStore(p)
	issuer, err := identity.NewIssuer(listener.URL+"/api", key, sessions, nil, identity.WithClients([]identity.Client{
		{ID: "console", Kind: identity.ClientWeb, RedirectURIs: []string{consoleCallback}},
		{ID: "desktop", Kind: identity.ClientNative, RedirectURIs: []string{desktopCallback}},
	}, authnpg.NewAuthorizationCodeStore(p), sessions, users),
		identity.WithDPoP(dpop.NewVerifier(dpoppg.New(p), nil)))
	require.NoError(t, err)
	return listener, issuer
}

// dpopTransport is a native client's HTTP transport: it signs each
// token request with key and, answered use_dpop_nonce, sends it again
// with the nonce, as RFC 9449 §8 has a client do.
type dpopTransport struct {
	t      *testing.T
	base   http.RoundTripper
	key    *dpoptest.Key
	target string
	// proofs counts the proofs sent.
	proofs int
}

func (d *dpopTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.String() != d.target {
		return d.base.RoundTrip(req)
	}
	nonce := ""
	for {
		attempt := req.Clone(req.Context())
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			attempt.Body = body
		}
		attempt.Header.Set(dpop.Header, d.key.Proof(d.t, http.MethodPost, d.target, nonce, ""))
		d.proofs++
		resp, err := d.base.RoundTrip(attempt)
		if err != nil || nonce != "" || resp.Header.Get(dpop.NonceHeader) == "" {
			return resp, err
		}
		nonce = resp.Header.Get(dpop.NonceHeader)
		_ = resp.Body.Close()
	}
}

// nativeContext is s.ctx with the HTTP client of a native client that
// holds key.
func (s *oidcStack) nativeContext(t *testing.T, key *dpoptest.Key) (context.Context, *dpopTransport) {
	t.Helper()
	transport := &dpopTransport{t: t, base: s.client.Transport, key: key, target: s.identifier + "/oauth/token"}
	return oidc.ClientContext(context.Background(), &http.Client{Transport: transport}), transport
}

// config is the OAuth configuration a client builds from the discovery
// document alone.
func (s *oidcStack) config(t *testing.T, clientID, redirect string) (*oauth2.Config, *oidc.Provider) {
	t.Helper()
	provider, err := oidc.NewProvider(s.ctx, s.identifier)
	require.NoError(t, err, "the discovery document is one an OIDC library reads")
	return &oauth2.Config{ClientID: clientID, Endpoint: provider.Endpoint(), RedirectURL: redirect,
		Scopes: []string{oidc.ScopeOpenID, "profile"}}, provider
}

// browse opens url as a browser holding the site's session cookie
// would, without following the redirect, and answers the response.
func (s *oidcStack) browse(t *testing.T, target string, signedIn bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	require.NoError(t, err)
	if signedIn {
		req.AddCookie(&http.Cookie{Name: "garam_session", Value: s.siteSign})
	}
	client := *s.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// authorize runs the authorization request a signed-in browser makes
// and answers the query it is redirected back with.
func (s *oidcStack) authorize(t *testing.T, authURL string) url.Values {
	t.Helper()
	resp := s.browse(t, authURL, true)
	require.Equal(t, http.StatusFound, resp.StatusCode)
	location, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	return location.Query()
}

// me reads GET /v1/me with token as a bearer, and answers the status.
func (s *oidcStack) me(t *testing.T, token string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.identifier+"/v1/me", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestOIDCLogin_AStandardClientSignsInByTheCodeWithPKCE(t *testing.T) {
	s := newOIDCStack(t)
	config, provider := s.config(t, "console", consoleCallback)
	verifier := oauth2.GenerateVerifier()
	back := s.authorize(t, config.AuthCodeURL("state-1", oauth2.S256ChallengeOption(verifier), oidc.Nonce("nonce-1")))
	assert.Equal(t, "state-1", back.Get("state"))
	assert.Equal(t, s.identifier, back.Get("iss"))

	token, err := config.Exchange(s.ctx, back.Get("code"), oauth2.VerifierOption(verifier))
	require.NoError(t, err)
	assert.Empty(t, token.RefreshToken, "a web client's session ends with the sign-in")
	raw, ok := token.Extra("id_token").(string)
	require.True(t, ok, "the answer carries an ID token")
	idToken, err := provider.Verifier(&oidc.Config{ClientID: "console"}).Verify(s.ctx, raw)
	require.NoError(t, err)
	assert.Equal(t, s.ada.String(), idToken.Subject)
	assert.Equal(t, "nonce-1", idToken.Nonce)

	info, err := provider.UserInfo(s.ctx, oauth2.StaticTokenSource(token))
	require.NoError(t, err)
	assert.Equal(t, s.ada.String(), info.Subject)
	var claims struct {
		Name string `json:"name"`
	}
	require.NoError(t, info.Claims(&claims))
	assert.Equal(t, "Ada", claims.Name)
	assert.Equal(t, http.StatusOK, s.me(t, token.AccessToken), "the access token is a session of the person")

	// Signing out on the site ends the client's session with it.
	req, err := http.NewRequest(http.MethodPost, s.identifier+"/v1/auth/logout", nil)
	require.NoError(t, err)
	req.AddCookie(&http.Cookie{Name: "garam_session", Value: s.siteSign})
	resp, err := s.client.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Equal(t, http.StatusUnauthorized, s.me(t, token.AccessToken))
	_, err = provider.UserInfo(s.ctx, oauth2.StaticTokenSource(token))
	assert.Error(t, err)
}

func TestOIDCLogin_ANativeClientSignsInOverLoopbackOnAnyPortAndRefreshesWithItsKey(t *testing.T) {
	s := newOIDCStack(t)
	redirect := "http://127.0.0.1:49152/callback"
	config, provider := s.config(t, "desktop", redirect)
	key := dpoptest.NewKey(t)
	ctx, transport := s.nativeContext(t, key)
	verifier := oauth2.GenerateVerifier()
	back := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier)))
	token, err := config.Exchange(ctx, back.Get("code"), oauth2.VerifierOption(verifier),
		oauth2.SetAuthURLParam("device_name", "Ada's laptop"))
	require.NoError(t, err)
	require.NotEmpty(t, token.RefreshToken)
	assert.GreaterOrEqual(t, transport.proofs, 2, "the first proof carried no nonce, and a later one the nonce garam answered")
	raw, _ := token.Extra("id_token").(string)
	_, err = provider.Verifier(&oidc.Config{ClientID: "desktop"}).Verify(s.ctx, raw)
	require.NoError(t, err)

	expired := &oauth2.Token{RefreshToken: token.RefreshToken, Expiry: time.Now().Add(-time.Minute)}
	next, err := config.TokenSource(ctx, expired).Token()
	require.NoError(t, err)
	assert.NotEqual(t, token.AccessToken, next.AccessToken)
	assert.Equal(t, http.StatusOK, s.me(t, next.AccessToken))
	assert.Equal(t, http.StatusUnauthorized, s.me(t, token.AccessToken), "a refresh replaces the access token")

	thief, _ := s.nativeContext(t, dpoptest.NewKey(t))
	_, err = config.TokenSource(thief, expired).Token()
	assert.Equal(t, "invalid_grant", refusalCode(t, err), "a spent refresh token by another key")

	// The same key is answered once more within a minute, for a device that
	// lost the first answer (ADR-0458).
	again, err := config.TokenSource(ctx, expired).Token()
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, s.me(t, again.AccessToken))

	_, err = config.TokenSource(ctx, expired).Token()
	assert.Equal(t, "invalid_grant", refusalCode(t, err), "a refresh token is taken twice at most")
}

func TestOIDCLogin_ANativeClientsTokenRequestsNeedAProofAndARefreshTheKeyOfTheSession(t *testing.T) {
	s := newOIDCStack(t)
	redirect := "http://127.0.0.1:49152/callback"
	config, _ := s.config(t, "desktop", redirect)
	exchange := func(ctx context.Context) (*oauth2.Token, error) {
		verifier := oauth2.GenerateVerifier()
		back := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier)))
		return config.Exchange(ctx, back.Get("code"), oauth2.VerifierOption(verifier))
	}

	_, err := exchange(s.ctx)
	assert.Equal(t, "invalid_dpop_proof", refusalCode(t, err), "a redemption without a proof")

	owner := dpoptest.NewKey(t)
	ownerCtx, _ := s.nativeContext(t, owner)
	token, err := exchange(ownerCtx)
	require.NoError(t, err)

	expired := &oauth2.Token{RefreshToken: token.RefreshToken, Expiry: time.Now().Add(-time.Minute)}
	_, err = config.TokenSource(s.ctx, expired).Token()
	assert.Equal(t, "invalid_dpop_proof", refusalCode(t, err), "a refresh without a proof")

	thiefCtx, _ := s.nativeContext(t, dpoptest.NewKey(t))
	_, err = config.TokenSource(thiefCtx, expired).Token()
	assert.Equal(t, "invalid_grant", refusalCode(t, err), "a refresh by another key")

	_, err = config.TokenSource(ownerCtx, expired).Token()
	require.NoError(t, err, "the other key's refresh left the refresh token unspent")
}

// refusalCode answers the error code of a refused token request.
func refusalCode(t *testing.T, err error) string {
	t.Helper()
	var retrieve *oauth2.RetrieveError
	require.ErrorAs(t, err, &retrieve)
	return retrieve.ErrorCode
}

func TestOIDCLogin_RefusesNoOrWrongPKCEAnUnregisteredRedirectAndACodeUsedTwice(t *testing.T) {
	s := newOIDCStack(t)
	config, _ := s.config(t, "console", consoleCallback)

	t.Run("no PKCE", func(t *testing.T) {
		back := s.authorize(t, config.AuthCodeURL("s"))
		assert.Equal(t, "invalid_request", back.Get("error"))
		assert.Empty(t, back.Get("code"))
	})
	t.Run("plain PKCE", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		back := s.authorize(t, config.AuthCodeURL("s",
			oauth2.SetAuthURLParam("code_challenge", verifier), oauth2.SetAuthURLParam("code_challenge_method", "plain")))
		assert.Equal(t, "invalid_request", back.Get("error"))
	})
	t.Run("a wrong verifier spends the code", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier))).Get("code")
		_, err := config.Exchange(s.ctx, code, oauth2.VerifierOption(oauth2.GenerateVerifier()))
		assert.Equal(t, "invalid_grant", refusalCode(t, err))
		_, err = config.Exchange(s.ctx, code, oauth2.VerifierOption(verifier))
		assert.Equal(t, "invalid_grant", refusalCode(t, err))
	})
	t.Run("no verifier", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier))).Get("code")
		_, err := config.Exchange(s.ctx, code)
		assert.Equal(t, "invalid_request", refusalCode(t, err))
	})
	t.Run("an unregistered redirect URI", func(t *testing.T) {
		other := *config
		other.RedirectURL = "https://evil.test/auth/callback"
		resp := s.browse(t, other.AuthCodeURL("s", oauth2.S256ChallengeOption(oauth2.GenerateVerifier())), true)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Empty(t, resp.Header.Get("Location"), "the redirect URI is never followed")
	})
	t.Run("a code used twice", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier))).Get("code")
		_, err := config.Exchange(s.ctx, code, oauth2.VerifierOption(verifier))
		require.NoError(t, err)
		_, err = config.Exchange(s.ctx, code, oauth2.VerifierOption(verifier))
		assert.Equal(t, "invalid_grant", refusalCode(t, err))
	})
	t.Run("signed out, the browser goes to the site's sign-in", func(t *testing.T) {
		resp := s.browse(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(oauth2.GenerateVerifier())), false)
		require.Equal(t, http.StatusFound, resp.StatusCode)
		location := resp.Header.Get("Location")
		assert.True(t, strings.HasPrefix(location, strings.TrimSuffix(s.identifier, "/api")+"/login?continue="), location)
	})
}

// postToken sends a refresh grant of the desktop client carrying proof
// and answers the response, its body read and closed.
func (s *oidcStack) postToken(t *testing.T, proof string) (*http.Response, string) {
	t.Helper()
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {"desktop"}, "refresh_token": {"not-a-live-one"}}
	req, err := http.NewRequest(http.MethodPost, s.identifier+"/oauth/token", strings.NewReader(form.Encode()))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(dpop.Header, proof)
	resp, err := s.client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	var body strings.Builder
	_, err = io.Copy(&body, resp.Body)
	require.NoError(t, err)
	return resp, body.String()
}

func TestOIDCLogin_ARequestWithoutGaramsNonceIsAnswered400WithTheNonceToTake(t *testing.T) {
	s := newOIDCStack(t)
	key := dpoptest.NewKey(t)
	target := s.identifier + "/oauth/token"

	resp, body := s.postToken(t, key.Proof(t, http.MethodPost, target, "", ""))
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Contains(t, body, string(apigen.UseDpopNonce))
	nonce := resp.Header.Get(dpop.NonceHeader)
	require.NotEmpty(t, nonce, "the answer hands the client the nonce to send")

	_, body = s.postToken(t, key.Proof(t, http.MethodPost, target, nonce, ""))
	assert.Contains(t, body, string(apigen.InvalidGrant), "with the nonce the proof is accepted and the refresh token judged")
}

func TestOIDCLogin_AReplayedProofIsRefusedInvalidDPoPProof(t *testing.T) {
	s := newOIDCStack(t)
	key := dpoptest.NewKey(t)
	target := s.identifier + "/oauth/token"
	resp, _ := s.postToken(t, key.Proof(t, http.MethodPost, target, "", ""))
	nonce := resp.Header.Get(dpop.NonceHeader)
	require.NotEmpty(t, nonce)

	proof := key.Proof(t, http.MethodPost, target, nonce, "")
	_, first := s.postToken(t, proof)
	assert.Contains(t, first, string(apigen.InvalidGrant), "the first use is judged on its refresh token")
	resp, second := s.postToken(t, proof)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	assert.Contains(t, second, string(apigen.InvalidDpopProof), "the same jti sent again")
}

func TestOIDCLogin_AWebClientIgnoresADPoPHeaderItIsSent(t *testing.T) {
	s := newOIDCStack(t)
	config, _ := s.config(t, "console", consoleCallback)
	verifier := oauth2.GenerateVerifier()
	back := s.authorize(t, config.AuthCodeURL("s", oauth2.S256ChallengeOption(verifier)))
	ctx := oidc.ClientContext(context.Background(), &http.Client{Transport: headerTransport{base: s.client.Transport}})
	_, err := config.Exchange(ctx, back.Get("code"), oauth2.VerifierOption(verifier))
	require.NoError(t, err, "a web client's redemption is not judged by a proof it has no use for")
}

// headerTransport sends a DPoP header that is no proof on every request.
type headerTransport struct{ base http.RoundTripper }

func (h headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(dpop.Header, "not.a.proof")
	return h.base.RoundTrip(req)
}
