package chatweb_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chatweb"
	"github.com/garamsh/garam-server/platform/internal/spectest"
	garamapi "github.com/garamsh/garam/api"
)

const (
	origin    = "https://chat.test"
	signInURL = "https://garam.test/login"
)

// fakeAPI is the API and the issuer as the chat server sees them.
type fakeAPI struct {
	*httptest.Server
	key *rsa.PrivateKey

	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	// claims changes what the ID token says.
	claims      map[string]any
	signer      *rsa.PrivateKey
	tokenStatus int
	spendStatus int
	// authorize is the authorization endpoint the discovery names.
	authorize string
	// answer serves what is forwarded.
	answer http.HandlerFunc
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	f := &fakeAPI{key: key, signer: key, claims: map[string]any{},
		tokenStatus: http.StatusOK, spendStatus: http.StatusNoContent}
	f.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"issuer": f.URL, "authorization_endpoint": f.authorize})
	})
	mux.HandleFunc("/oauth/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &f.key.PublicKey, KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		f.keep(r)
		if f.tokenStatus != http.StatusOK {
			w.WriteHeader(f.tokenStatus)
			return
		}
		writeJSON(w, map[string]any{"access_token": "session-token", "expires_in": 3600, "id_token": f.idToken(t)})
	})
	mux.HandleFunc("/v1/auth/chat-sign-out/spend", func(w http.ResponseWriter, r *http.Request) {
		f.keep(r)
		w.WriteHeader(f.spendStatus)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.keep(r)
		f.answer(w, r)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	f.authorize = f.URL + "/oauth/authorize"
	return f
}

func (f *fakeAPI) keep(r *http.Request) {
	var body strings.Builder
	if r.Body != nil {
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		body.Write(buf[:n])
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Clone(r.Context()))
	f.bodies = append(f.bodies, body.String())
}

func (f *fakeAPI) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeAPI) last(t *testing.T) (*http.Request, string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(t, f.requests)
	return f.requests[len(f.requests)-1], f.bodies[len(f.bodies)-1]
}

func (f *fakeAPI) idToken(t *testing.T) string {
	claims := map[string]any{"iss": f.URL, "aud": "chat", "sub": "ada",
		"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix()}
	for name, value := range f.claims {
		claims[name] = value
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.signer},
		(&jose.SignerOptions{}).WithHeader("kid", "k"))
	require.NoError(t, err)
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	signed, err := signer.Sign(payload)
	require.NoError(t, err)
	token, err := signed.CompactSerialize()
	require.NoError(t, err)
	return token
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

var build = fstest.MapFS{
	"index.html":      {Data: []byte("the chat")},
	"assets/app.js":   {Data: []byte("app")},
	"docs/index.html": {Data: []byte("docs")},
}

func config(t *testing.T, api *fakeAPI) chatweb.Config {
	t.Helper()
	return chatweb.Config{Origin: parse(t, origin), API: parse(t, api.URL), ClientID: "chat",
		SignInURL: parse(t, signInURL), Files: build}
}

func newChat(t *testing.T) (http.Handler, *fakeAPI) {
	t.Helper()
	api := newFakeAPI(t)
	h, err := chatweb.New(config(t, api))
	require.NoError(t, err)
	return h, api
}

func parse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

// ofPage is a request the chat's own page sends.
func ofPage(method, path, body string, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func held(token string) *http.Cookie { return &http.Cookie{Name: "__Host-garam_chat", Value: token} }

func setCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TestPolicy_EveryAnswerCarriesItAndAllowsNoMore compares the headers
// whole, so a policy that allows more fails here.
func TestPolicy_EveryAnswerCarriesItAndAllowsNoMore(t *testing.T) {
	h, _ := newChat(t)
	want := map[string]string{
		"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; " +
			"img-src 'self'; font-src 'self'; connect-src 'self'; " +
			"require-trusted-types-for 'script'; worker-src 'none'; frame-src 'none'; " +
			"frame-ancestors 'none'; form-action 'none'; base-uri 'none'",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Integrity-Policy":             "blocked-destinations=(script)",
		"Referrer-Policy":              "no-referrer",
		"Strict-Transport-Security":    "max-age=31536000",
		"X-Content-Type-Options":       "nosniff",
	}

	for _, path := range []string{"/", "/assets/app.js", "/nothing", "/v1/orgs", "/v1/me", "/auth/sign-in", "/auth/sign-out"} {
		rec := serve(h, ofPage("GET", path, ""))
		for name, value := range want {
			assert.Equal(t, []string{value}, rec.Header().Values(name), "%s %s", path, name)
		}
		assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), path)
	}
}

// TestForward_ReachesTheRoutesOfTheChatAndNoOther calls every operation
// of the specification: one added later is refused here until named.
func TestForward_ReachesTheRoutesOfTheChatAndNoOther(t *testing.T) {
	h, api := newChat(t)
	reached := 0
	for _, op := range spectest.Operations(t, garamapi.OpenAPI, map[string]string{"Garam-Contract-Version": "1"}) {
		chats := strings.HasPrefix(op.Path, "/v1/me/remote") || strings.HasPrefix(op.Path, "/v1/remote/leavings") ||
			op.ID == "me" || op.ID == "logout"
		before := api.asked()

		rec := serve(h, ofPage(op.Method, op.Path, "{}", held("t")))

		if chats {
			reached++
			assert.Equal(t, before+1, api.asked(), "%s %s %s", op.ID, op.Method, op.Path)
			continue
		}
		assert.Equal(t, before, api.asked(), "%s %s %s reached the API: %d", op.ID, op.Method, op.Path, rec.Code)
	}
	assert.Greater(t, reached, 10, "the routes of a person's devices were walked")
}

// TestForward_SendsTheCookieAsABearerAndNothingElseOfTheBrowsers: the
// API reads no cookie of this origin, and nothing a page adds stands in
// for it.
func TestForward_SendsTheCookieAsABearerAndNothingElseOfTheBrowsers(t *testing.T) {
	h, api := newChat(t)
	r := ofPage("POST", "/v1/me/remote/envelopes?after=1", `{"a":1}`, held("session-token"),
		&http.Cookie{Name: "garam_session", Value: "another"})
	r.Header.Set("Authorization", "Bearer forged")
	r.Header.Set("Origin", origin)
	r.Header.Set("DPoP", "proof")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")

	require.Equal(t, http.StatusOK, serve(h, r).Code)

	got, body := api.last(t)
	assert.Equal(t, "/v1/me/remote/envelopes?after=1", got.URL.String())
	assert.Equal(t, []string{"Bearer session-token"}, got.Header.Values("Authorization"))
	assert.Equal(t, "application/json", got.Header.Get("Content-Type"))
	assert.Equal(t, "203.0.113.9, 192.0.2.1", got.Header.Get("X-Forwarded-For"))
	for _, name := range []string{"Cookie", "Origin", "Dpop", "Sec-Fetch-Site"} {
		assert.Empty(t, got.Header.Values(name), name)
	}
	assert.Equal(t, `{"a":1}`, body)

	require.Equal(t, http.StatusOK, serve(h, ofPage("GET", "/v1/me", "")).Code)
	got, _ = api.last(t)
	assert.Empty(t, got.Header.Values("Authorization"), "no cookie, no bearer")
}

// TestForward_IsForThisOriginsPagesAlone: reads are refused as writes
// are.
func TestForward_IsForThisOriginsPagesAlone(t *testing.T) {
	tests := []struct {
		name, site, from string
		want             int
	}{
		{"its own page", "same-origin", "", http.StatusOK},
		{"its own origin and no fetch metadata", "", origin, http.StatusOK},
		{"another page of the site", "same-site", "", http.StatusForbidden},
		{"another site", "cross-site", origin, http.StatusForbidden},
		{"a navigation", "none", "", http.StatusForbidden},
		{"another origin", "", "https://garam.test", http.StatusForbidden},
		{"nothing said", "", "", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, api := newChat(t)
			for _, method := range []string{"GET", "POST"} {
				path := map[string]string{"GET": "/v1/me", "POST": "/v1/remote/leavings"}[method]
				r := httptest.NewRequest(method, origin+path, nil)
				r.Header.Set("Sec-Fetch-Site", tt.site)
				r.Header.Set("Origin", tt.from)

				assert.Equal(t, tt.want, serve(h, r).Code, method)
			}
			if tt.want != http.StatusOK {
				assert.Zero(t, api.asked())
			}
		})
	}
}

func TestForward_RefusesAnEscapedPath(t *testing.T) {
	h, api := newChat(t)

	rec := serve(h, ofPage("GET", "/v1/me/remote/devices%2F..%2F..%2Forgs", ""))

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Zero(t, api.asked())
}

// TestForward_TakesTheAPIsCookiesAndPoliciesOffItsAnswer, and expires
// the chat's own where the sign-out it forwarded was done.
func TestForward_TakesTheAPIsCookiesAndPoliciesOffItsAnswer(t *testing.T) {
	h, api := newChat(t)
	status := http.StatusNoContent
	api.answer = func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "garam_session", Value: "x"})
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.WriteHeader(status)
	}

	rec := serve(h, ofPage("POST", "/v1/auth/logout", "", held("t")))

	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Len(t, rec.Result().Cookies(), 1)
	gone := setCookie(rec, "__Host-garam_chat")
	require.NotNil(t, gone)
	assert.Negative(t, gone.MaxAge)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Len(t, rec.Header().Values("Content-Security-Policy"), 1)
	assert.NotContains(t, rec.Header().Get("Content-Security-Policy"), "*")
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

}

// TestForward_ThePagesSignOutLeavesAsOneFromElsewhere holds the chat's
// button to what /auth/sign-out does to the browser.
func TestForward_ThePagesSignOutLeavesAsOneFromElsewhere(t *testing.T) {
	h, api := newChat(t)
	var status int
	api.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
	call := func(path string, answered int) *httptest.ResponseRecorder {
		status = answered
		rec := serve(h, ofPage("POST", path, "", held("t")))
		require.Equal(t, answered, rec.Code)
		return rec
	}

	for _, answered := range []int{http.StatusNoContent, http.StatusUnauthorized} {
		rec := call("/v1/auth/logout", answered)
		assert.Equal(t, `"storage"`, rec.Header().Get("Clear-Site-Data"), answered)
		gone := setCookie(rec, "__Host-garam_chat")
		require.NotNil(t, gone, answered)
		assert.Negative(t, gone.MaxAge)
	}
	for _, kept := range []*httptest.ResponseRecorder{
		call("/v1/auth/logout", http.StatusBadGateway),
		call("/v1/me/remote/approvals", http.StatusNoContent),
		call("/v1/me/remote/approvals", http.StatusUnauthorized),
	} {
		assert.Empty(t, kept.Header().Get("Clear-Site-Data"))
		assert.Empty(t, kept.Result().Cookies())
	}
}

// started is a sign-in in flight: what /auth/sign-in sent the browser
// away with, and the cookie it left.
func started(t *testing.T, h http.Handler) (url.Values, *http.Cookie) {
	t.Helper()
	rec := serve(h, httptest.NewRequest("GET", origin+"/auth/sign-in", nil))
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	to := parse(t, rec.Header().Get("Location"))
	flow := setCookie(rec, "__Host-garam_chat_flow")
	require.NotNil(t, flow)
	assert.True(t, flow.Secure && flow.HttpOnly)
	assert.Equal(t, "/", flow.Path)
	return to.Query(), flow
}

func TestSignIn_PlantsTheSessionItsCodeOpens(t *testing.T) {
	h, api := newChat(t)
	asked, flow := started(t, h)
	assert.Equal(t, "code", asked.Get("response_type"))
	assert.Equal(t, "chat", asked.Get("client_id"))
	assert.Equal(t, origin+"/auth/callback", asked.Get("redirect_uri"))
	assert.Equal(t, "S256", asked.Get("code_challenge_method"))
	api.claims["nonce"] = asked.Get("nonce")
	r := httptest.NewRequest("GET", origin+"/auth/callback?"+url.Values{
		"code": {"the-code"}, "state": {asked.Get("state")}, "iss": {api.URL}}.Encode(), nil)
	r.AddCookie(flow)

	rec := serve(h, r)

	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "/", rec.Header().Get("Location"))
	session := setCookie(rec, "__Host-garam_chat")
	require.NotNil(t, session)
	assert.Equal(t, "session-token", session.Value)
	assert.Equal(t, 3600, session.MaxAge)
	assert.True(t, session.Secure && session.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, session.SameSite)
	assert.Negative(t, setCookie(rec, "__Host-garam_chat_flow").MaxAge)

	_, form := api.last(t)
	redeemed, err := url.ParseQuery(form)
	require.NoError(t, err)
	assert.Equal(t, "the-code", redeemed.Get("code"))
	sum := sha256.Sum256([]byte(redeemed.Get("code_verifier")))
	assert.Equal(t, asked.Get("code_challenge"), base64.RawURLEncoding.EncodeToString(sum[:]))
}

func TestSignIn_ALiveSessionStartsNoOther(t *testing.T) {
	h, api := newChat(t)
	api.answer = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer live" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}
	signIn := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", origin+"/auth/sign-in", nil)
		r.AddCookie(held(token))
		return serve(h, r)
	}

	rec := signIn("live")
	assert.Equal(t, "/", rec.Header().Get("Location"))
	assert.Empty(t, rec.Result().Cookies())
	asked, _ := api.last(t)
	assert.Equal(t, "/v1/me", asked.URL.Path)

	rec = signIn("ended")
	assert.Equal(t, "/oauth/authorize", parse(t, rec.Header().Get("Location")).Path)
	assert.NotNil(t, setCookie(rec, "__Host-garam_chat_flow"))
}

func TestSignIn_AnAnswerThatDoesNotHoldPlantsNothing(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tests := []struct {
		name  string
		spoil func(api *fakeAPI, query url.Values, flow *http.Cookie)
	}{
		{"another state", func(_ *fakeAPI, q url.Values, _ *http.Cookie) { q.Set("state", "other") }},
		{"no flow", func(_ *fakeAPI, _ url.Values, c *http.Cookie) { c.Name = "gone" }},
		{"another issuer's answer", func(_ *fakeAPI, q url.Values, _ *http.Cookie) { q.Set("iss", "https://evil.test") }},
		{"an error", func(_ *fakeAPI, q url.Values, _ *http.Cookie) { q.Set("error", "access_denied") }},
		{"a refused code", func(a *fakeAPI, _ url.Values, _ *http.Cookie) { a.tokenStatus = http.StatusBadRequest }},
		{"another nonce", func(a *fakeAPI, _ url.Values, _ *http.Cookie) { a.claims["nonce"] = "other" }},
		{"another audience", func(a *fakeAPI, _ url.Values, _ *http.Cookie) { a.claims["aud"] = "console" }},
		{"an expired token", func(a *fakeAPI, _ url.Values, _ *http.Cookie) { a.claims["exp"] = 1 }},
		{"another key", func(a *fakeAPI, _ url.Values, _ *http.Cookie) { a.signer = other }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, api := newChat(t)
			asked, flow := started(t, h)
			api.claims["nonce"] = asked.Get("nonce")
			query := url.Values{"code": {"c"}, "state": {asked.Get("state")}, "iss": {api.URL}}
			tt.spoil(api, query, flow)
			r := httptest.NewRequest("GET", origin+"/auth/callback?"+query.Encode(), nil)
			r.AddCookie(flow)

			rec := serve(h, r)

			assert.Equal(t, http.StatusSeeOther, rec.Code)
			assert.Equal(t, signInURL, rec.Header().Get("Location"))
			assert.Nil(t, setCookie(rec, "__Host-garam_chat"))
		})
	}
}

func TestSignIn_FollowsNoAuthorizationEndpointOutsideTheIssuer(t *testing.T) {
	h, api := newChat(t)
	api.authorize = "https://evil.test/oauth/authorize"

	rec := serve(h, httptest.NewRequest("GET", origin+"/auth/sign-in", nil))

	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Empty(t, rec.Header().Get("Location"))
}

func TestSignOut_DeletesWhereTheValueWasTheSessions(t *testing.T) {
	h, api := newChat(t)

	rec := serve(h, httptest.NewRequest("GET", origin+"/auth/sign-out?value=v", nil))
	assert.Zero(t, api.asked(), "no cookie, nothing to spend")

	r := httptest.NewRequest("GET", origin+"/auth/sign-out?value=v&next=https://evil.test", nil)
	r.AddCookie(held("session-token"))
	rec = serve(h, r)

	require.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, signInURL, rec.Header().Get("Location"))
	assert.Equal(t, `"storage"`, rec.Header().Get("Clear-Site-Data"))
	gone := setCookie(rec, "__Host-garam_chat")
	require.NotNil(t, gone)
	assert.Negative(t, gone.MaxAge)
	got, body := api.last(t)
	assert.Equal(t, "/v1/auth/chat-sign-out/spend", got.URL.Path)
	assert.JSONEq(t, `{"token":"session-token","value":"v"}`, body)
}

func TestSignOut_AnyOtherRequestDeletesNothing(t *testing.T) {
	tests := []struct {
		name, query string
		status      int
	}{
		{"a value made for another", "?value=v", http.StatusUnauthorized},
		{"an unreachable spend", "?value=v", http.StatusBadGateway},
		{"an answer that is not a spend's", "?value=v", http.StatusOK},
		{"no value", "", http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, api := newChat(t)
			api.spendStatus = tt.status
			r := httptest.NewRequest("GET", origin+"/auth/sign-out"+tt.query, nil)
			r.AddCookie(held("session-token"))

			rec := serve(h, r)

			assert.Equal(t, http.StatusSeeOther, rec.Code)
			assert.Equal(t, signInURL, rec.Header().Get("Location"))
			assert.Empty(t, rec.Header().Get("Clear-Site-Data"))
			assert.Empty(t, rec.Result().Cookies())
		})
	}
}

func TestFiles_ServesTheBuildAndListsNothing(t *testing.T) {
	h, _ := newChat(t)
	for path, want := range map[string]string{"/": "the chat", "/assets/app.js": "app", "/docs/": "docs"} {
		rec := serve(h, httptest.NewRequest("GET", origin+path, nil))
		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.Equal(t, want, rec.Body.String(), path)
	}
	for _, path := range []string{"/assets/", "/assets", "/nothing"} {
		rec := serve(h, httptest.NewRequest("GET", origin+path, nil))
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), "app.js", path)
	}
	assert.Equal(t, http.StatusMethodNotAllowed, serve(h, httptest.NewRequest("POST", origin+"/", nil)).Code)
}

func TestNew_TakesPlainHTTPOnTheLoopbackAlone(t *testing.T) {
	api := newFakeAPI(t)
	for raw, ok := range map[string]bool{
		"http://localhost:8080": true, "http://127.0.0.1:8080": true,
		"http://chat.test": false, "ftp://localhost": false,
	} {
		cfg := config(t, api)
		cfg.Origin = parse(t, raw)

		_, err := chatweb.New(cfg)

		assert.Equal(t, ok, err == nil, raw)
	}
}

func TestPrivacy_GoesToTheSignInPagesOrigin(t *testing.T) {
	h, _ := newChat(t)
	for _, path := range []string{"/privacy", "/privacy/ko"} {
		rec := serve(h, httptest.NewRequest("GET", origin+path+"?to=https://elsewhere.example", nil))

		require.Equal(t, http.StatusSeeOther, rec.Code, path)
		want := parse(t, signInURL)
		assert.Equal(t, want.Scheme+"://"+want.Host+path, rec.Header().Get("Location"))
	}
}
