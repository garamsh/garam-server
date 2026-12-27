package api_test

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/signer"
)

const appHTU = "https://garam.test/api/v1/auth/app/session"

type appFixture struct {
	*fixture
	issuer *identity.Issuer
	google *idProvider
	key    *dpoptest.Key
}

func newAppFixture(t *testing.T) *appFixture {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	clients, err := identity.ParseClients([]byte(`[
		{"id":"mobile","kind":"native","inApp":true},
		{"id":"desktop","kind":"native","redirectUris":["http://127.0.0.1/callback"]},
		{"id":"console","kind":"web","redirectUris":["https://console.garam.test/callback"]}]`))
	require.NoError(t, err)
	issuer, err := identity.NewIssuer("https://garam.test/api", key, liveSessions{}, nil,
		identity.WithClients(clients, nil, nil, nil),
		identity.WithDPoP(dpop.NewVerifier(dpoptest.NewStore(nil), nil)))
	require.NoError(t, err)

	f := &appFixture{fixture: newFixture(t), issuer: issuer, google: newIDProvider(t), key: dpoptest.NewKey(t)}
	tokens, err := authn.NewAppTokens(t.Context(), "google", []string{"web-id"}, f.google.url)
	require.NoError(t, err)
	f.server.WithIdentity(issuer).WithAppTokens(tokens).
		WithKnownBrowsers(&fakeKnownBrowserStore{kept: map[string]authn.SignIn{}})
	return f
}

// post sends one app sign-in proved by the fixture's key with a fresh
// nonce.
func (f *appFixture) post(t *testing.T, body map[string]any, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	nonce, err := f.issuer.Nonce(t.Context())
	require.NoError(t, err)
	return f.send(t, body, f.key.Proof(t, http.MethodPost, appHTU, nonce, ""), header...)
}

func (f *appFixture) send(t *testing.T, body map[string]any, proof string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, versioned("/auth/app/session"), strings.NewReader(jsonOf(t, body)))
	req.Header.Set("Content-Type", "application/json")
	if proof != "" {
		req.Header.Set("DPoP", proof)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func appBody(client string, credential string, value any) map[string]any {
	return map[string]any{"client": client, "deviceName": "Ada's phone", credential: value}
}

func password(username, secret string) map[string]any {
	return appBody("mobile", "password", map[string]any{"username": username, "password": secret})
}

// session answers the session a 200 opened.
func (f *appFixture) session(t *testing.T, rec *httptest.ResponseRecorder) *authn.Session {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Empty(t, rec.Header().Get("Set-Cookie"), "no cookie is made")
	got := decodeBody[apigen.AppSession](t, rec)
	require.NotEmpty(t, got.RefreshToken)
	sess, err := f.sessions.Get(t.Context(), got.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, f.key.Thumbprint(t), sess.Key, "the session is bound to the proof's key")
	return sess
}

func (f *appFixture) registerOnWeb(t *testing.T, name string) {
	t.Helper()
	rec := f.do(t, "POST", "/auth/password/register", openRegisterBody(name, registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func TestCreateAppSession_APasswordOpensASessionBoundToTheProofsKey(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")

	rec := f.post(t, password("ada", registeredPassword))
	f.session(t, rec)
	got := decodeBody[apigen.AppSession](t, rec)
	require.NotNil(t, got.Known)

	body := password("ada", registeredPassword)
	body["known"] = *got.Known
	f.session(t, f.post(t, body))
}

func TestCreateAppSession_ARegistrationMakesTheAccountOnlyWithTheAgeConfirmed(t *testing.T) {
	f := newAppFixture(t)
	register := func(age bool) *httptest.ResponseRecorder {
		return f.post(t, appBody("mobile", "register",
			map[string]any{"username": "ada", "password": registeredPassword, "ageConfirmed": age}))
	}
	assert.Equal(t, http.StatusBadRequest, register(false).Code)
	assert.Zero(t, f.accountsNamed("ada"))
	f.session(t, register(true))
	assert.Equal(t, 1, f.accountsNamed("ada"))
}

// Who may sign in here is settled before any credential is looked at.
func TestCreateAppSession_OnlyAnInAppClientSignsIn(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	for _, client := range []string{"desktop", "console", "nobody"} {
		body := password("ada", "not the password")
		body["client"] = client
		for range 12 {
			assert.Equal(t, http.StatusForbidden, f.post(t, body).Code, client)
		}
	}
	f.session(t, f.post(t, password("ada", registeredPassword)))
}

func TestCreateAppSession_NeedsAProofCarryingTheServersNonce(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	body := password("ada", registeredPassword)

	assert.Equal(t, http.StatusBadRequest, f.send(t, body, "").Code)

	rec := f.send(t, body, f.key.Proof(t, http.MethodPost, appHTU, "", ""))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "use_dpop_nonce")
	assert.NotEmpty(t, rec.Header().Get("DPoP-Nonce"))

	nonce, err := f.issuer.Nonce(t.Context())
	require.NoError(t, err)
	rec = f.send(t, body, f.key.Proof(t, http.MethodPost, "https://garam.test/api/oauth/token", nonce, ""))
	assert.Contains(t, rec.Body.String(), "invalid_dpop_proof", "a proof of another request")
}

func TestCreateAppSession_RefusesAPageOfAnySite(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	for _, header := range [][]string{
		{"Origin", "https://garam.sh"}, {"Origin", "null"},
		{"Sec-Fetch-Site", "same-origin"}, {"Sec-Fetch-Mode", "cors"},
	} {
		rec := f.post(t, password("ada", registeredPassword), header...)
		assert.Equal(t, http.StatusForbidden, rec.Code, header)
	}
}

func TestCreateAppSession_TakesExactlyOneCredential(t *testing.T) {
	f := newAppFixture(t)
	none := map[string]any{"client": "mobile", "deviceName": "phone"}
	assert.Equal(t, http.StatusBadRequest, f.post(t, none).Code)
	two := password("ada", registeredPassword)
	two["google"] = map[string]any{"idToken": "x"}
	assert.Equal(t, http.StatusBadRequest, f.post(t, two).Code)
}

// One count of wrong passwords stands for the web and the app together.
func TestCreateAppSession_WrongPasswordsOnTheWebCloseTheAppTooAndBack(t *testing.T) {
	for name, wrongOnWeb := range map[string]bool{"web first": true, "app first": false} {
		t.Run(name, func(t *testing.T) {
			f := newAppFixture(t)
			f.registerOnWeb(t, "ada")
			web := func(secret string) int {
				return f.do(t, "POST", "/auth/password/login", loginBody("ada", secret)).Code
			}
			app := func(secret string) int { return f.post(t, password("ada", secret)).Code }
			fail, then := web, app
			if !wrongOnWeb {
				fail, then = app, web
			}
			for range 10 {
				assert.Equal(t, http.StatusUnauthorized, fail("not the password"))
			}
			assert.Equal(t, http.StatusTooManyRequests, then(registeredPassword))
		})
	}
}

func (f *appFixture) googleBody(idToken string, age bool) map[string]any {
	return appBody("mobile", "google", map[string]any{"idToken": idToken, "ageConfirmed": age})
}

func (f *appFixture) claims(t *testing.T, subject string) map[string]any {
	t.Helper()
	return map[string]any{
		"iss": f.google.url, "aud": "web-id", "sub": subject, "name": "Ada",
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"nonce": authn.AppNonce("google", f.key.Thumbprint(t)),
	}
}

func TestCreateAppSession_AnIDTokenIsTakenOnlyAsItWasIssuedForThisKey(t *testing.T) {
	f := newAppFixture(t)
	other := newIDProvider(t)
	for name, change := range map[string]func(map[string]any){
		"another key's nonce": func(c map[string]any) {
			c["nonce"] = authn.AppNonce("google", dpoptest.NewKey(t).Thumbprint(t))
		},
		"another provider's nonce": func(c map[string]any) {
			c["nonce"] = authn.AppNonce("apple", f.key.Thumbprint(t))
		},
		"no nonce":       func(c map[string]any) { delete(c, "nonce") },
		"wrong audience": func(c map[string]any) { c["aud"] = "another-app" },
		"two audiences":  func(c map[string]any) { c["aud"] = []string{"web-id", "another-app"} },
		"wrong issuer":   func(c map[string]any) { c["iss"] = other.url },
		"expired":        func(c map[string]any) { c["exp"] = time.Now().Add(-time.Minute).Unix() },
		"from the future": func(c map[string]any) {
			c["iat"] = time.Now().Add(time.Hour).Unix()
		},
	} {
		t.Run(name, func(t *testing.T) {
			claims := f.claims(t, "g-1")
			change(claims)
			rec := f.post(t, f.googleBody(f.google.sign(t, claims), true))
			assert.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), "id_token_rejected")
		})
	}
	rec := f.post(t, f.googleBody(other.sign(t, f.claims(t, "g-1")), true))
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "another's signature")
	assert.Zero(t, f.accountsNamed("Ada"))
}

// The web's login starts and the app's ID tokens are one count.
func TestCreateAppSession_AnIDTokenCountsAsALoginStart(t *testing.T) {
	f := newAppFixture(t)
	for range 30 {
		assert.Equal(t, http.StatusUnauthorized, f.post(t, f.googleBody("not a token", true)).Code)
	}
	rec := f.post(t, f.googleBody("not a token", true))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.NotEmpty(t, rec.Header().Get("Retry-After"))

	f.registerOnWeb(t, "ada")
	f.session(t, f.post(t, password("ada", registeredPassword)))
}

func TestCreateAppSession_AGoogleAccountIsTheSameUserAsOnTheWeb(t *testing.T) {
	f := newAppFixture(t)
	token := f.google.sign(t, f.claims(t, "g-1"))

	rec := f.post(t, f.googleBody(token, false))
	assert.Contains(t, rec.Body.String(), "age_unconfirmed")
	assert.Zero(t, f.accountsNamed("Ada"))

	first := f.session(t, f.post(t, f.googleBody(token, true)))
	again := f.session(t, f.post(t, f.googleBody(token, false)))
	assert.Equal(t, first.User, again.User)
	signIn, err := authn.ProviderSignIn("google", "g-1")
	require.NoError(t, err)
	held, err := f.signIns.Find(t.Context(), signIn)
	require.NoError(t, err)
	assert.Equal(t, first.User, held)
}

func TestCreateAppSession_AFailedWaitForANewAccountLeavesNoSession(t *testing.T) {
	f := newAppFixture(t)
	gate := &recordingGate{err: errors.New("the feed is unreachable")}
	f.server.WithFeed(gate)
	token := f.google.sign(t, f.claims(t, "g-1"))

	rec := f.post(t, f.googleBody(token, true))
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	assert.Empty(t, f.sessions.byID)

	// The account was made, and the next try signs in to it.
	gate.err = nil
	f.session(t, f.post(t, f.googleBody(token, false)))
}

func TestCreateAppSession_AProviderWithoutAnAppClientIsNotFound(t *testing.T) {
	f := newAppFixture(t)
	rec := f.post(t, appBody("mobile", "apple", map[string]any{"idToken": "x"}))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// idProvider is an OIDC issuer that signs the ID tokens a test states.
type idProvider struct {
	url string
	key *rsa.PrivateKey
}

func newIDProvider(t *testing.T) *idProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	p := &idProvider{key: key}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/keys" {
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
				"kty": "RSA", "alg": "RS256", "use": "sig",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
			}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.url, "jwks_uri": p.url + "/keys",
			"authorization_endpoint": p.url + "/auth", "token_endpoint": p.url + "/token",
		})
	}))
	t.Cleanup(srv.Close)
	p.url = srv.URL
	return p
}

func (p *idProvider) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	part := func(v any) string {
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	signed := part(map[string]any{"alg": "RS256", "typ": "JWT"}) + "." + part(claims)
	sum := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	require.NoError(t, err)
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// The value a sign-in answers is what knows the phone again: with it the
// person still signs in while strangers' guesses have closed the rest.
func TestCreateAppSession_APhoneThatSignedInBeforeIsNotClosedByOthersGuesses(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	got := decodeBody[apigen.AppSession](t, f.post(t, password("ada", registeredPassword)))
	require.NotNil(t, got.Known)
	for range 10 {
		assert.Equal(t, http.StatusUnauthorized, f.post(t, password("ada", "a guess")).Code)
	}
	assert.Equal(t, http.StatusTooManyRequests, f.post(t, password("ada", registeredPassword)).Code)
	known := password("ada", registeredPassword)
	known["known"] = *got.Known
	f.session(t, f.post(t, known))
}

// Neither a password, nor an ID token, nor the tokens answered are in
// what is logged, whether a sign-in succeeds or not.
func TestCreateAppSession_LogsNoCredential(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	right := decodeBody[apigen.AppSession](t, f.post(t, password("ada", registeredPassword)))
	f.post(t, password("ada", "a wrong password"))
	token := f.google.sign(t, f.claims(t, "g-1"))
	f.post(t, f.googleBody(token, true))
	f.post(t, f.googleBody(token+"x", true))

	for _, secret := range []string{registeredPassword, "a wrong password", token, right.AccessToken, right.RefreshToken} {
		assert.NotContains(t, logged.String(), secret)
	}
}

// The app tells of the account of the address before it asks the age, and
// makes another only for who chose to.
func TestCreateAppSession_TellsOfTheAccountsOfTheAddress(t *testing.T) {
	f := newAppFixture(t)
	first := f.claims(t, "g-1")
	first["email"], first["email_verified"] = "ada@gmail.com", true
	f.session(t, f.post(t, f.googleBody(f.google.sign(t, first), true)))

	second := f.claims(t, "g-2")
	second["email"], second["email_verified"] = "ada@gmail.com", true
	token := f.google.sign(t, second)
	rec := f.post(t, f.googleBody(token, false))
	refusedAs(t, rec, http.StatusConflict, "account_elsewhere")
	assert.Equal(t, &[]apigen.SignInKind{"google"}, decodeBody[apigen.Error](t, rec).Accounts)
	assert.Equal(t, 1, f.accountsNamed("Ada"))

	body := f.googleBody(token, true)
	body["google"].(map[string]any)["separate"] = true
	f.session(t, f.post(t, body))
	assert.Equal(t, 2, f.accountsNamed("Ada"))
}

// The app adds a way by the ID token it holds, checked for the key of its
// session as at a sign-in, and the same one twice changes nothing.
func TestAddMySignIn_AnAppAddsByAnIDTokenForItsKey(t *testing.T) {
	f := newAppFixture(t)
	f.registerOnWeb(t, "ada")
	rec := f.post(t, password("ada", registeredPassword))
	sess := f.session(t, rec)
	bearer := decodeBody[apigen.AppSession](t, rec).AccessToken
	add := func(provider, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, versioned("/me/sign-ins"),
			strings.NewReader(jsonOf(t, map[string]any{provider: map[string]any{"idToken": token}})))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bearer)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec
	}
	stolen := f.claims(t, "g-1")
	stolen["nonce"] = authn.AppNonce("google", dpoptest.NewKey(t).Thumbprint(t))
	refusedAs(t, add("google", f.google.sign(t, stolen)), http.StatusUnauthorized, "id_token_rejected")
	assert.Equal(t, http.StatusNotFound, add("apple", "x").Code, "a way this garam has not")
	token := f.google.sign(t, f.claims(t, "g-1"))
	sess.SignedInAt = time.Now().Add(-11 * time.Minute)
	refusedAs(t, add("google", token), http.StatusForbidden, "sign_in_again")
	sess.SignedInAt = time.Now()
	require.Equal(t, http.StatusCreated, add("google", token).Code)
	refusedAs(t, add("google", token), http.StatusConflict, "way_exists")
	f.session(t, f.post(t, f.googleBody(token, false)))
	assert.Equal(t, 1, f.accountsNamed("ada"))
}
