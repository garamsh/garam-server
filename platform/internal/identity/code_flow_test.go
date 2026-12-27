package identity_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// codes is the code table and the sessions a spent code opens: a code
// is deleted when spent, and a sign-in is the browser session
// "site-cookie".
type codes struct {
	live   map[string]authn.AuthorizationCode
	opened []*authn.Session
	// signedIn is when the sign-in of each opened device was made.
	signedIn []time.Time
	signIn   *authn.Session
	// confirmations are apart from live, as the store keeps them.
	confirmations map[string]bool
}

func (c *codes) IssueConfirmation(_ context.Context, token, confirmation string, _ authn.AuthorizationCode,
	_ time.Duration) error {
	if token != "site-cookie" {
		return authn.ErrSessionNotFound
	}
	c.confirmations[confirmation] = true
	return nil
}

func (c *codes) SpendConfirmation(_ context.Context, confirmation string) error {
	if !c.confirmations[confirmation] {
		return authn.ErrAuthorizationCodeNotLive
	}
	delete(c.confirmations, confirmation)
	return nil
}

func (c *codes) Issue(_ context.Context, token, code string, grant authn.AuthorizationCode, _ time.Duration) error {
	if token != "site-cookie" {
		return authn.ErrSessionNotFound
	}
	c.live[code] = grant
	return nil
}

func (c *codes) Spend(_ context.Context, code string) (*authn.SpentCode, error) {
	grant, ok := c.live[code]
	if !ok {
		return nil, authn.ErrAuthorizationCodeNotLive
	}
	delete(c.live, code)
	return &authn.SpentCode{AuthorizationCode: grant, SignIn: c.signIn.ID, User: c.signIn.User,
		SignedInAt: c.signIn.CreatedAt}, nil
}

func (c *codes) OpenOfSignIn(_ context.Context, signIn, _ string) (*authn.Session, error) {
	if signIn != c.signIn.ID {
		return nil, authn.ErrSessionNotFound
	}
	opened := &authn.Session{ID: "web-session", User: c.signIn.User, Kind: authn.SessionBrowser,
		CreatedAt: noon, ExpiresAt: c.signIn.ExpiresAt}
	c.opened = append(c.opened, opened)
	return opened, nil
}

func (c *codes) OpenDevice(_ context.Context, u grn.GRN, client, key, deviceName string, signedIn time.Time,
	tokens authn.CLITokens) (*authn.Session, error) {
	opened := &authn.Session{ID: "native-session", User: u, Kind: authn.SessionCLI, Name: client,
		CreatedAt: noon, ExpiresAt: tokens.AccessExpiresAt, RefreshExpiresAt: tokens.RefreshExpiresAt,
		Key: key, DeviceName: deviceName}
	c.opened = append(c.opened, opened)
	c.signedIn = append(c.signedIn, signedIn)
	return opened, nil
}

type refresher struct{ session *authn.Session }

func (r refresher) RefreshDevice(_ context.Context, refresh, client, key string, _ authn.CLITokens) (*authn.Session, error) {
	if refresh != "live-refresh" || r.session == nil || r.session.Key != key || r.session.Name != client {
		return nil, authn.ErrRefreshTokenNotLive
	}
	return r.session, nil
}

type users struct{}

func (users) Get(_ context.Context, g grn.GRN) (*user.User, error) {
	return &user.User{GRN: g, Nickname: "Ada"}, nil
}

var testClients = []identity.Client{
	{ID: "console", Kind: identity.ClientWeb, RedirectURIs: []string{"https://console.garam.test/auth/callback"}},
	{ID: "desktop", Kind: identity.ClientNative, RedirectURIs: []string{"http://127.0.0.1/callback"}},
	{ID: "mobile", Kind: identity.ClientNative, RedirectURIs: []string{mobileRedirect}},
}

const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func challengeOf(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// withProofs gives an issuer the verifier of the DPoP proofs a native
// client's token requests carry, over a store in memory.
func withProofs() identity.Option {
	return identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil))
}

// proofFor is the proof key makes of a token request, with the nonce
// the issuer currently accepts.
func proofFor(t *testing.T, issuer *identity.Issuer, key *dpoptest.Key) string {
	t.Helper()
	nonce, err := issuer.Nonce(t.Context())
	require.NoError(t, err)
	return key.Proof(t, "POST", issuerName+identity.TokenPath, nonce, "")
}

func codeFixture(t *testing.T) (*identity.Issuer, *codes) {
	t.Helper()
	store := &codes{live: map[string]authn.AuthorizationCode{}, confirmations: map[string]bool{}, signIn: &authn.Session{
		ID: "sign-in", User: ada, Kind: authn.SessionBrowser, CreatedAt: noon.Add(-time.Hour),
		ExpiresAt: noon.Add(24 * time.Hour)}}
	issuer, err := identity.NewIssuer(issuerName, newKey(t), &sessions{byToken: map[string]*authn.Session{
		"site-cookie": store.signIn}}, func() time.Time { return noon },
		identity.WithClients(testClients, store, refresher{}, users{}), withProofs())
	require.NoError(t, err)
	return issuer, store
}

// request is a well-formed authorization request of the console.
func request() url.Values {
	return url.Values{
		"response_type": {"code"}, "client_id": {"console"},
		"redirect_uri": {"https://console.garam.test/auth/callback"}, "scope": {"openid"},
		"state": {"xyz"}, "nonce": {"n-1"}, "code_challenge": {challengeOf(verifier)},
		"code_challenge_method": {"S256"},
	}
}

func redirected(t *testing.T, location string) url.Values {
	t.Helper()
	u, err := url.Parse(location)
	require.NoError(t, err)
	return u.Query()
}

func TestAuthorize_ASignedInBrowserIsRedirectedWithACodeStateAndIssuer(t *testing.T) {
	issuer, store := codeFixture(t)
	location, err := issuer.Authorize(t.Context(), request(), "site-cookie")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(location, "https://console.garam.test/auth/callback?"))
	q := redirected(t, location)
	assert.Equal(t, "xyz", q.Get("state"))
	assert.Equal(t, issuerName, q.Get("iss"))
	require.Contains(t, store.live, q.Get("code"))
	assert.Equal(t, "n-1", store.live[q.Get("code")].Nonce)
}

func TestAuthorize_NoSignInSendsTheBrowserToTheSitesLoginContinuingHere(t *testing.T) {
	issuer, _ := codeFixture(t)
	req := request()
	req.Set("prompt", "login")
	location, err := issuer.Authorize(t.Context(), req, "")
	require.NoError(t, err)
	u, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, "https://garam.test/login", u.Scheme+"://"+u.Host+u.Path)
	assert.Equal(t, "1", u.Query().Get("again"), "the page asks although somebody is signed in")
	next, err := url.Parse(u.Query().Get("continue"))
	require.NoError(t, err)
	assert.Equal(t, "/api/oauth/authorize", next.Path)
	assert.Empty(t, next.Query().Get("prompt"), "the request continued to asks no sign-in again")
	assert.Equal(t, "console", next.Query().Get("client_id"))

	req.Set("prompt", "none")
	location, err = issuer.Authorize(t.Context(), req, "")
	require.NoError(t, err)
	assert.Equal(t, "login_required", redirected(t, location).Get("error"))
}

func TestAuthorize_AnUnknownClientOrUnregisteredRedirectIsNeverRedirected(t *testing.T) {
	issuer, _ := codeFixture(t)
	for name, change := range map[string]func(url.Values){
		"unknown client":      func(q url.Values) { q.Set("client_id", "stranger") },
		"another redirect":    func(q url.Values) { q.Set("redirect_uri", "https://evil.test/auth/callback") },
		"a longer path":       func(q url.Values) { q.Set("redirect_uri", "https://console.garam.test/auth/callback/x") },
		"a web client's port": func(q url.Values) { q.Set("redirect_uri", "https://console.garam.test:8443/auth/callback") },
	} {
		t.Run(name, func(t *testing.T) {
			q := request()
			change(q)
			_, err := issuer.Authorize(t.Context(), q, "site-cookie")
			assert.Error(t, err)
		})
	}
}

func TestAuthorize_PKCEIsRequiredAndOnlyS256(t *testing.T) {
	issuer, store := codeFixture(t)
	for name, change := range map[string]func(url.Values){
		"no challenge":          func(q url.Values) { q.Del("code_challenge"); q.Del("code_challenge_method") },
		"plain":                 func(q url.Values) { q.Set("code_challenge_method", "plain") },
		"no method":             func(q url.Values) { q.Del("code_challenge_method") },
		"a malformed challenge": func(q url.Values) { q.Set("code_challenge", "short") },
	} {
		t.Run(name, func(t *testing.T) {
			q := request()
			change(q)
			location, err := issuer.Authorize(t.Context(), q, "site-cookie")
			require.NoError(t, err)
			answer := redirected(t, location)
			assert.Equal(t, "invalid_request", answer.Get("error"))
			assert.Equal(t, "xyz", answer.Get("state"))
			assert.Empty(t, answer.Get("code"))
		})
	}
	assert.Empty(t, store.live)
}

func TestAuthorize_RefusesOtherResponseTypesAndScopesWithoutOpenID(t *testing.T) {
	issuer, _ := codeFixture(t)
	q := request()
	q.Set("response_type", "token")
	location, err := issuer.Authorize(t.Context(), q, "site-cookie")
	require.NoError(t, err)
	assert.Equal(t, "unsupported_response_type", redirected(t, location).Get("error"))

	q = request()
	q.Set("scope", "profile")
	location, err = issuer.Authorize(t.Context(), q, "site-cookie")
	require.NoError(t, err)
	assert.Equal(t, "invalid_scope", redirected(t, location).Get("error"))
}

func TestAuthorize_ANativeClientsLoopbackMatchesOnAnyPort(t *testing.T) {
	issuer, _ := codeFixture(t)
	q := request()
	q.Set("client_id", "desktop")
	q.Set("redirect_uri", "http://127.0.0.1:53124/callback")
	location, err := issuer.Authorize(t.Context(), q, "site-cookie")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(location, "http://127.0.0.1:53124/callback?code="))

	for _, other := range []string{"http://localhost:53124/callback", "http://127.0.0.1:53124/other",
		"http://[::1]:53124/callback", "https://127.0.0.1:53124/callback"} {
		q.Set("redirect_uri", other)
		_, err := issuer.Authorize(t.Context(), q, "site-cookie")
		assert.ErrorIs(t, err, identity.ErrInvalidRedirectURI, other)
	}
}

func codeOf(t *testing.T, issuer *identity.Issuer, q url.Values) string {
	t.Helper()
	location, err := issuer.Authorize(t.Context(), q, "site-cookie")
	require.NoError(t, err)
	code := redirected(t, location).Get("code")
	require.NotEmpty(t, code)
	return code
}

func TestRedeemCode_AWebClientGetsTheSignInsSessionAndAnIDTokenOnce(t *testing.T) {
	issuer, store := codeFixture(t)
	code := codeOf(t, issuer, request())
	req := identity.CodeRequest{ClientID: "console", Code: code,
		RedirectURI: "https://console.garam.test/auth/callback", CodeVerifier: verifier}
	tokens, err := issuer.RedeemCode(t.Context(), req)
	require.NoError(t, err)
	assert.NotEmpty(t, tokens.AccessToken)
	assert.Empty(t, tokens.RefreshToken, "a web client's session ends with the sign-in and is not refreshed")
	assert.Equal(t, int((24 * time.Hour).Seconds()), tokens.ExpiresIn)
	assert.Equal(t, "openid", tokens.Scope)
	require.Len(t, store.opened, 1)

	_, err = issuer.RedeemCode(t.Context(), req)
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "a code is spent once")
}

func TestRedeemCode_AWrongVerifierClientOrRedirectIsRefusedAndSpendsTheCode(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *identity.Issuer, *identity.CodeRequest){
		"wrong verifier": func(_ *testing.T, _ *identity.Issuer, r *identity.CodeRequest) {
			r.CodeVerifier = strings.Repeat("a", 43)
		},
		"other client": func(t *testing.T, issuer *identity.Issuer, r *identity.CodeRequest) {
			r.ClientID = "desktop"
			r.Proof = proofFor(t, issuer, dpoptest.NewKey(t))
		},
		"other redirect": func(_ *testing.T, _ *identity.Issuer, r *identity.CodeRequest) {
			r.RedirectURI = "https://console.garam.test/other"
		},
	} {
		t.Run(name, func(t *testing.T) {
			issuer, store := codeFixture(t)
			req := identity.CodeRequest{ClientID: "console", Code: codeOf(t, issuer, request()),
				RedirectURI: "https://console.garam.test/auth/callback", CodeVerifier: verifier}
			change(t, issuer, &req)
			_, err := issuer.RedeemCode(t.Context(), req)
			assert.ErrorIs(t, err, identity.ErrInvalidGrant)
			assert.Empty(t, store.live, "the code is spent")
			assert.Empty(t, store.opened)
		})
	}
}

func TestRedeemCode_RefusesAMissingVerifierAndAnUnknownClientWithoutSpending(t *testing.T) {
	issuer, store := codeFixture(t)
	code := codeOf(t, issuer, request())
	_, err := issuer.RedeemCode(t.Context(), identity.CodeRequest{ClientID: "console", Code: code,
		RedirectURI: "https://console.garam.test/auth/callback"})
	assert.ErrorIs(t, err, identity.ErrInvalidRequest)
	_, err = issuer.RedeemCode(t.Context(), identity.CodeRequest{ClientID: "stranger", Code: code,
		RedirectURI: "https://console.garam.test/auth/callback", CodeVerifier: verifier})
	assert.ErrorIs(t, err, identity.ErrInvalidClient)
	assert.Contains(t, store.live, code)
}

// nativeCode is a code of the desktop client, redeemable by a request
// presenting verifier.
func nativeCode(t *testing.T, issuer *identity.Issuer) identity.CodeRequest {
	t.Helper()
	q := request()
	q.Set("client_id", "desktop")
	q.Set("redirect_uri", "http://127.0.0.1:40000/callback")
	return identity.CodeRequest{ClientID: "desktop", Code: codeOf(t, issuer, q),
		RedirectURI: "http://127.0.0.1:40000/callback", CodeVerifier: verifier}
}

func TestRedeemCode_ANativeClientsSessionIsBoundToTheKeyOfItsProofAndLastsNinetyDaysUnused(t *testing.T) {
	issuer, store := codeFixture(t)
	key := dpoptest.NewKey(t)
	req := nativeCode(t, issuer)
	req.Proof, req.DeviceName = proofFor(t, issuer, key), "Ada's laptop"
	tokens, err := issuer.RedeemCode(t.Context(), req)
	require.NoError(t, err)
	assert.NotEmpty(t, tokens.RefreshToken)
	assert.Equal(t, int(authn.CLIAccessTTL/time.Second), tokens.ExpiresIn)
	require.Len(t, store.opened, 1)
	opened := store.opened[0]
	assert.Equal(t, []time.Time{noon.Add(-time.Hour)}, store.signedIn, "when the person signed in, not now")
	assert.Equal(t, authn.SessionCLI, opened.Kind)
	assert.Equal(t, "desktop", opened.Name)
	assert.Equal(t, key.Thumbprint(t), opened.Key, "the session keeps the thumbprint of the proof's key")
	assert.Equal(t, "Ada's laptop", opened.DeviceName)
	assert.Equal(t, noon.Add(90*24*time.Hour), opened.RefreshExpiresAt, "the refresh token lapses after 90 days")
}

func TestRedeemCode_ANativeClientWithoutAProofIsRefusedAndKeepsItsCode(t *testing.T) {
	issuer, store := codeFixture(t)
	key := dpoptest.NewKey(t)
	req := nativeCode(t, issuer)

	_, err := issuer.RedeemCode(t.Context(), req)
	assert.ErrorIs(t, err, dpop.ErrProofInvalid, "a native client's redemption needs a proof")

	req.Proof = key.Proof(t, "POST", issuerName+identity.TokenPath, "", "")
	_, err = issuer.RedeemCode(t.Context(), req)
	assert.ErrorIs(t, err, dpop.ErrNonceRequired, "the proof carries the nonce garam issued")

	req.Proof = proofFor(t, issuer, key)
	_, err = issuer.RedeemCode(t.Context(), req)
	require.NoError(t, err, "a refused proof left the code unspent")
	assert.Len(t, store.opened, 1)
}

func TestRedeemCode_ADeviceNameIsTextOfOneToHundredCharactersAndNotBlank(t *testing.T) {
	for name, deviceName := range map[string]string{
		"blank":           "   \t ",
		"a control":       "Ada\x00's laptop",
		"a newline":       "Ada\nlaptop",
		"over a hundred":  strings.Repeat("a", 101),
		"not valid UTF-8": "ada\xff",
	} {
		t.Run(name, func(t *testing.T) {
			issuer, store := codeFixture(t)
			req := nativeCode(t, issuer)
			req.Proof, req.DeviceName = proofFor(t, issuer, dpoptest.NewKey(t)), deviceName
			_, err := issuer.RedeemCode(t.Context(), req)
			assert.ErrorIs(t, err, identity.ErrInvalidRequest)
			assert.Empty(t, store.opened)
		})
	}
	issuer, store := codeFixture(t)
	req := nativeCode(t, issuer)
	req.Proof, req.DeviceName = proofFor(t, issuer, dpoptest.NewKey(t)), "  Ada's laptop \t"
	_, err := issuer.RedeemCode(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, "Ada's laptop", store.opened[0].DeviceName, "the name is kept trimmed")
}

func TestRedeemCode_AWebClientNeedsNoProof(t *testing.T) {
	issuer, _ := codeFixture(t)
	_, err := issuer.RedeemCode(t.Context(), identity.CodeRequest{ClientID: "console", Code: codeOf(t, issuer, request()),
		RedirectURI: "https://console.garam.test/auth/callback", CodeVerifier: verifier})
	require.NoError(t, err)
}

func TestNewIssuer_ANativeClientNeedsTheProofVerifier(t *testing.T) {
	_, err := identity.NewIssuer(issuerName, newKey(t), &sessions{}, nil,
		identity.WithClients(testClients, &codes{}, refresher{}, users{}))
	assert.Error(t, err)
}

func TestRefreshClient_OnlyANativeClientsOwnSessionRefreshesWithTheKeyItIsBoundTo(t *testing.T) {
	store := &codes{live: map[string]authn.AuthorizationCode{}}
	key := dpoptest.NewKey(t)
	own := &authn.Session{ID: "s", User: ada, Kind: authn.SessionCLI, Name: "desktop", Key: key.Thumbprint(t)}
	issuer, err := identity.NewIssuer(issuerName, newKey(t), &sessions{}, func() time.Time { return noon },
		identity.WithClients(testClients, store, refresher{session: own}, users{}), withProofs())
	require.NoError(t, err)

	tokens, err := issuer.RefreshClient(t.Context(), "desktop", "live-refresh", proofFor(t, issuer, key))
	require.NoError(t, err)
	assert.NotEmpty(t, tokens.AccessToken)
	assert.NotEmpty(t, tokens.RefreshToken)
	assert.Empty(t, tokens.IDToken)

	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh", "")
	assert.ErrorIs(t, err, dpop.ErrProofInvalid, "a refresh needs a proof")
	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh",
		key.Proof(t, "POST", issuerName+identity.TokenPath, "", ""))
	assert.ErrorIs(t, err, dpop.ErrNonceRequired, "a proof without garam's nonce is told to take it")
	replayed := proofFor(t, issuer, key)
	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh", replayed)
	require.NoError(t, err)
	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh", replayed)
	assert.ErrorIs(t, err, dpop.ErrProofInvalid, "a proof is good for one request: its jti is spent")
	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh", proofFor(t, issuer, dpoptest.NewKey(t)))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "another key's refresh is refused")

	_, err = issuer.RefreshClient(t.Context(), "console", "live-refresh", proofFor(t, issuer, key))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant)
	_, err = issuer.RefreshClient(t.Context(), "desktop", "spent", proofFor(t, issuer, key))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant)

	own.Name = "garam-cli"
	_, err = issuer.RefreshClient(t.Context(), "desktop", "live-refresh", proofFor(t, issuer, key))
	assert.ErrorIs(t, err, identity.ErrInvalidGrant, "a session another client opened")
}

func TestUserInfo_AnswersTheSessionsPerson(t *testing.T) {
	issuer, _ := codeFixture(t)
	info, err := issuer.UserInfo(t.Context(), "site-cookie")
	require.NoError(t, err)
	assert.Equal(t, identity.UserInfo{Subject: ada.String(), Name: "Ada"}, info)
	_, err = issuer.UserInfo(t.Context(), "dead")
	assert.ErrorIs(t, err, identity.ErrInvalidToken)
}

func TestParseClients(t *testing.T) {
	clients, err := identity.ParseClients([]byte(`[
		{"id":"console","kind":"web","redirectUris":["https://console.garam.sh/auth/callback"]},
		{"id":"site","kind":"web","redirectUris":["http://garam.localhost:3001/auth/callback"]},
		{"id":"desktop","kind":"native","redirectUris":["http://127.0.0.1/callback","http://[::1]/callback"]},
		{"id":"mobile","kind":"native","redirectUris":["sh.garam.mobile:/oauth/callback","https://app.garam.sh/oauth/callback"]}]`))
	require.NoError(t, err)
	assert.Len(t, clients, 4)

	for name, raw := range map[string]string{
		"a secret":                          `[{"id":"console","kind":"web","redirectUris":["https://c.test/cb"],"secret":"x"}]`,
		"a duplicate":                       `[{"id":"a","kind":"web","redirectUris":["https://c.test/cb"]},{"id":"a","kind":"web","redirectUris":["https://c.test/cb"]}]`,
		"an unknown kind":                   `[{"id":"a","kind":"spa","redirectUris":["https://c.test/cb"]}]`,
		"no redirect":                       `[{"id":"a","kind":"web","redirectUris":[]}]`,
		"a web http":                        `[{"id":"a","kind":"web","redirectUris":["http://c.test/cb"]}]`,
		"a native plain http":               `[{"id":"a","kind":"native","redirectUris":["http://c.test/cb"]}]`,
		"a native javascript":               `[{"id":"a","kind":"native","redirectUris":["javascript:/alert"]}]`,
		"a native data":                     `[{"id":"a","kind":"native","redirectUris":["data:/text"]}]`,
		"a native scheme without a dot":     `[{"id":"a","kind":"native","redirectUris":["garam:/cb"]}]`,
		"a native scheme with an authority": `[{"id":"a","kind":"native","redirectUris":["sh.garam.mobile://host/cb"]}]`,
		"a native scheme with a query":      `[{"id":"a","kind":"native","redirectUris":["sh.garam.mobile:/cb?x=1"]}]`,
		"a native opaque scheme":            `[{"id":"a","kind":"native","redirectUris":["sh.garam.mobile:cb"]}]`,
		"a native localhost":                `[{"id":"a","kind":"native","redirectUris":["http://localhost/cb"]}]`,
		"a fragment":                        `[{"id":"a","kind":"web","redirectUris":["https://c.test/cb#x"]}]`,
		"an uppercase id":                   `[{"id":"Console","kind":"web","redirectUris":["https://c.test/cb"]}]`,
	} {
		_, err := identity.ParseClients([]byte(raw))
		assert.Error(t, err, name)
	}
}
