package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
)

// signInBy starts a login with provider by posting form, and answers
// what the callback answers to a browser that asks for language.
func signInBy(t *testing.T, f *fixture, provider string, form url.Values, language string) *httptest.ResponseRecorder {
	t.Helper()
	login := f.postForm(t, "/auth/login/"+provider, form.Encode())
	require.Equal(t, http.StatusFound, login.Code, login.Body.String())
	state := cookieNamed(login, "garam_oauth_state")
	require.NotNil(t, state)
	req := httptest.NewRequest(http.MethodGet, versioned("/auth/callback/"+provider+"?code=ok&state="+state.Value), nil)
	req.Header.Set("Accept-Language", language)
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

// TestOauthCallback_AsksTheAgeOfWhoeverHasNoAccount: a first sign-in
// whose login confirmed no age makes no user, no way to sign in and no
// session: it is held with where it was to land, for the page that asks,
// which finishes it. The
// same sign-in with the age confirmed is the control, and afterwards the
// account signs in without being asked.
func TestOauthCallback_AsksTheAgeOfWhoeverHasNoAccount(t *testing.T) {
	const request = "/api/oauth/authorize?client_id=desktop&state=s1&next=%2Fconsole"
	for _, provider := range []string{"google", "apple"} {
		for name, tc := range map[string]struct{ next, want string }{
			"the console":              {"", "/console"},
			"an invitation":            {"/console/invitations/tok-1", "/console/invitations/tok-1"},
			"an authorization request": {request, request},
			"another site":             {"https://evil.example/", "/console"},
		} {
			t.Run(provider+" to "+name, func(t *testing.T) {
				f, _ := newAppleFixture(t)
				f.provider.identity = &authn.Identity{Subject: "123", Nickname: "Ada"}

				rec := signInBy(t, f, provider, url.Values{"next": {tc.next}}, "en")
				require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
				assert.Equal(t, "/register/finish", rec.Header().Get("Location"))
				held := decodeBody[apigen.HeldSignIn](t, f.do(t, "GET", "/auth/held", "", cookieNamed(rec, "garam_held_sign_in")))
				assert.Equal(t, tc.want, held.Next)
				assert.Nil(t, sessionCookie(rec.Result()))
				for _, spent := range []string{"garam_oauth_state", "garam_oauth_verifier", "garam_oauth_nickname"} {
					if c := cookieNamed(rec, spent); assert.NotNil(t, c, spent) {
						assert.Negative(t, c.MaxAge, spent)
					}
				}
				assert.Empty(t, f.users.byID)
				assert.Empty(t, f.signIns.held)
				assert.Empty(t, f.states.expiryOf, "the login is spent")

				rec = signInBy(t, f, provider, url.Values{"next": {tc.next}, "ageConfirmed": {"true"}}, "en")
				require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
				require.NotNil(t, sessionCookie(rec.Result()))
				require.Len(t, f.users.byID, 1)

				rec = signInBy(t, f, provider, url.Values{"next": {tc.next}}, "en")
				require.NotNil(t, sessionCookie(rec.Result()), "an account that is there is not asked")
				assert.Len(t, f.users.byID, 1)
			})
		}
	}
}

// TestLogin_StartedByGetConfirmsNoAge: only the form says it.
func TestLogin_StartedByGetConfirmsNoAge(t *testing.T) {
	f := callbackFixture(t)
	login := f.do(t, "GET", "/auth/login/google?ageConfirmed=true", "")
	require.Equal(t, http.StatusFound, login.Code)
	rec := f.callback(t, cookieNamed(login, "garam_oauth_state").Value)
	assert.Equal(t, "/register/finish", rec.Header().Get("Location"))
	assert.Empty(t, f.users.byID)
}

// TestOauthCallback_NamesWhomTheProviderDidNot: neither the subject nor
// the address stands in for a name.
func TestOauthCallback_NamesWhomTheProviderDidNot(t *testing.T) {
	for language, want := range map[string]string{
		"ko-KR,ko;q=0.9,en;q=0.8": "사용자", "en-US,en;q=0.9,ko;q=0.8": "User", "fr-FR, ko;q=0.5": "사용자", "": "User",
	} {
		t.Run(language, func(t *testing.T) {
			f := newFixture(t)
			f.provider.identity = &authn.Identity{Subject: "123", VerifiedEmail: "ada@example.com"}
			rec := signInBy(t, f, "google", url.Values{"ageConfirmed": {"true"}}, language)
			me := decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", sessionCookie(rec.Result())))
			assert.Equal(t, want, me.Nickname)
			assert.Regexp(t, `^grn:root/iam/user/usr-[0-9a-f]{32}$`, me.Grn)
			kept, ok := f.orgs.signInAddress(f.accountBy(t, "google", "123"))
			require.True(t, ok)
			assert.Equal(t, addressHash(t, "ada@example.com"), kept)
		})
	}
}

// TestSignIn_AnAccountFromBeforeKeepsItsIdentifier: an account whose
// identifier is the provider's subject or holds the username is the one
// that way signs in to.
func TestSignIn_AnAccountFromBeforeKeepsItsIdentifier(t *testing.T) {
	f, _ := newAppleFixture(t)
	f.provider.identity = &authn.Identity{Subject: "117421510527410544321"}
	f.sessionCookieFor(t, "117421510527410544321", "Ada")
	f.sessionCookieFor(t, appleSubjectForTest, "Grace")
	for provider, subject := range map[string]string{"google": "117421510527410544321", "apple": appleSubjectForTest} {
		rec := signInBy(t, f, provider, nil, "")
		me := decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", sessionCookie(rec.Result())))
		assert.Equal(t, userGRNOf(subject).String(), me.Grn, provider)
	}
	assert.Len(t, f.users.byID, 2)
}

// TestRegisterPassword_IsForWhoConfirmedTheirAge: the invitation stays
// whole and no sign-up is counted where the age is not confirmed.
func TestRegisterPassword_IsForWhoConfirmedTheirAge(t *testing.T) {
	f := newFixture(t)
	token := inviteTo(t, f, "acme", "invite-tok")
	for _, body := range []string{openRegisterBody("alice", registeredPassword), registerBody(token, "alice", registeredPassword)} {
		for _, said := range []string{"", `,"ageConfirmed":false`} {
			rec := f.do(t, "POST", "/auth/password/register", strings.Replace(body, `,"ageConfirmed":true`, said, 1))
			require.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "age_unconfirmed", reasonOf(t, rec))
		}
	}
	assert.Empty(t, f.users.byID)
	assert.Empty(t, f.signUps.clients())
	assert.False(t, f.orgs.spent(token))

	assert.Equal(t, http.StatusCreated,
		f.do(t, "POST", "/auth/password/register", registerBody(token, "alice", registeredPassword)).Code)
}

// TestPasswordRequests_TakeJSONFromNoOtherSite: signing in and
// registering refuse a body a form can send and a page of another site.
func TestPasswordRequests_TakeJSONFromNoOtherSite(t *testing.T) {
	const site = "https://garam.example"
	for path, tc := range map[string]struct {
		body string
		want int
	}{
		"/auth/password/register": {openRegisterBody("bob", registeredPassword), http.StatusCreated},
		"/auth/password/login":    {loginBody("alice", registeredPassword), http.StatusOK},
	} {
		for name, sent := range map[string]struct {
			header map[string]string
			want   int
		}{
			"a server's call":        {map[string]string{"Content-Type": "application/json"}, tc.want},
			"with a charset":         {map[string]string{"Content-Type": "application/json; charset=utf-8"}, tc.want},
			"the site's own page":    {map[string]string{"Content-Type": "application/json", "Origin": site}, tc.want},
			"no type":                {nil, http.StatusUnsupportedMediaType},
			"text":                   {map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
			"a form":                 {map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
			"another site's page":    {map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, http.StatusForbidden},
			"what a browser says is": {map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		} {
			t.Run(path+" "+name, func(t *testing.T) {
				f := newFixture(t)
				require.Equal(t, http.StatusCreated,
					f.do(t, "POST", "/auth/password/register", openRegisterBody("alice", registeredPassword)).Code)
				req := httptest.NewRequest(http.MethodPost, site+versioned(path), strings.NewReader(tc.body))
				for key, value := range sent.header {
					req.Header.Set(key, value)
				}
				rec := httptest.NewRecorder()
				f.handler.ServeHTTP(rec, req)
				assert.Equal(t, sent.want, rec.Code, rec.Body.String())
			})
		}
	}
}
