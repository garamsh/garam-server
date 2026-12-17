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

// fakeFormPostProvider is a provider that answers by form post, as
// Apple's does. The name its post carries is the `user` field as sent.
type fakeFormPostProvider struct {
	fakeProvider
}

func (p *fakeFormPostProvider) FormCancelled(form url.Values) bool {
	return form.Get("error") == "user_cancelled_authorize"
}

func (p *fakeFormPostProvider) FormNickname(form url.Values) string {
	return authn.CleanNickname(form.Get("user"))
}

// appleSubjectForTest is a subject the Apple provider would assert.
var appleSubjectForTest = authn.AppleSubject("001234.abc.0042")

func newAppleFixture(t *testing.T) (*fixture, *fakeFormPostProvider) {
	t.Helper()
	apple := &fakeFormPostProvider{fakeProvider{
		name:     "apple",
		identity: &authn.Identity{Subject: appleSubjectForTest, Nickname: appleSubjectForTest},
	}}
	return newFixture(t, apple), apple
}

// postCallback posts a provider's answer to the form callback, with
// no cookie: the post is cross-site, and SameSite=Lax keeps the
// login's cookies off it.
func (f *fixture) postCallback(t *testing.T, provider string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return f.postForm(t, "/auth/callback/"+provider, form.Encode())
}

// startAppleLogin starts a login and returns its state and cookies.
func startAppleLogin(t *testing.T, f *fixture) (string, []*http.Cookie) {
	t.Helper()
	rec := f.do(t, "GET", "/auth/login/apple", "")
	require.Equal(t, http.StatusFound, rec.Code)
	var state string
	cookies := rec.Result().Cookies()
	for _, c := range cookies {
		if c.Name == "garam_oauth_state" {
			state = c.Value
		}
	}
	require.NotEmpty(t, state)
	return state, cookies
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TestOauthFormCallback_FirstSignInCreatesTheAccountWithThePostedName
// runs Apple's whole flow: the cross-site post answers 303 to the GET
// callback, which carries the login's cookies and completes it, and
// the name the post carried names the new account.
func TestOauthFormCallback_FirstSignInCreatesTheAccountWithThePostedName(t *testing.T) {
	f, _ := newAppleFixture(t)
	state, cookies := startAppleLogin(t, f)

	post := f.postCallback(t, "apple", url.Values{
		"code":  {"ok"},
		"state": {state},
		"user":  {"Ada Lovelace"},
	})
	require.Equal(t, http.StatusSeeOther, post.Code)
	assert.Nil(t, sessionCookie(post.Result()), "the post itself signs nobody in")
	location := post.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, "?"), "a query alone keeps the posted path: %q", location)
	query, err := url.ParseQuery(strings.TrimPrefix(location, "?"))
	require.NoError(t, err)
	assert.Equal(t, url.Values{"code": {"ok"}, "state": {state}}, query)
	assert.NotContains(t, location, "Ada", "the name reaches no URL")
	nickname := cookieNamed(post, "garam_oauth_nickname")
	require.NotNil(t, nickname)
	assert.True(t, nickname.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, nickname.SameSite)

	// The browser follows the 303 as a top-level GET, which carries the
	// login's cookies and the one the post set.
	rec := f.do(t, "GET", "/auth/callback/apple"+location, "", append(cookies, nickname)...)
	require.Equal(t, http.StatusFound, rec.Code)
	session := sessionCookie(rec.Result())
	require.NotNil(t, session)
	if c := cookieNamed(rec, "garam_oauth_nickname"); assert.NotNil(t, c, "the name is spent") {
		assert.Negative(t, c.MaxAge)
	}

	me := f.do(t, "GET", "/me", "", session)
	require.Equal(t, http.StatusOK, me.Code)
	got := decodeBody[apigen.User](t, me)
	assert.Equal(t, "Ada Lovelace", got.Nickname)
	assert.Equal(t, "grn:root/iam/user/"+appleSubjectForTest, got.Grn)
}

// TestOauthFormCallback_LaterSignInFindsTheAccount: Apple posts no name
// after the first authorization, and the account is found by subject.
func TestOauthFormCallback_LaterSignInFindsTheAccount(t *testing.T) {
	f, _ := newAppleFixture(t)
	first := f.sessionCookieFor(t, appleSubjectForTest, "Ada Lovelace")
	require.NotNil(t, first)

	state, cookies := startAppleLogin(t, f)
	post := f.postCallback(t, "apple", url.Values{"code": {"ok"}, "state": {state}})
	require.Equal(t, http.StatusSeeOther, post.Code)
	if c := cookieNamed(post, "garam_oauth_nickname"); assert.NotNil(t, c, "a post without a name clears any earlier one") {
		assert.Negative(t, c.MaxAge)
	}
	rec := f.do(t, "GET", "/auth/callback/apple"+post.Header().Get("Location"), "", cookies...)
	require.Equal(t, http.StatusFound, rec.Code)
	me := f.do(t, "GET", "/me", "", sessionCookie(rec.Result()))
	assert.Equal(t, "Ada Lovelace", decodeBody[apigen.User](t, me).Nickname)
}

// TestOauthFormCallback_PostedAnswerWithoutTheLoginsCookiesIsRefused is
// login CSRF: someone else's code and state, posted from another site
// into a browser that did not start their login, reach the GET callback
// without the state cookie that login set, and nobody is signed in.
func TestOauthFormCallback_PostedAnswerWithoutTheLoginsCookiesIsRefused(t *testing.T) {
	f, _ := newAppleFixture(t)
	attackerState, _ := startAppleLogin(t, f)
	_, victimCookies := startAppleLogin(t, f)

	post := f.postCallback(t, "apple", url.Values{"code": {"ok"}, "state": {attackerState}})
	require.Equal(t, http.StatusSeeOther, post.Code)
	rec := f.do(t, "GET", "/auth/callback/apple"+post.Header().Get("Location"), "", victimCookies...)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Nil(t, sessionCookie(rec.Result()))
}

// TestOauthFormCallback_NameBoundToAnotherStateIsIgnored: a name cookie
// left by another flow does not name this one's account.
func TestOauthFormCallback_NameBoundToAnotherStateIsIgnored(t *testing.T) {
	f, _ := newAppleFixture(t)
	state, cookies := startAppleLogin(t, f)
	planted := &http.Cookie{Name: "garam_oauth_nickname", Value: "other-state.TWFsbG9yeQ"}

	rec := f.do(t, "GET", "/auth/callback/apple?code=ok&state="+state, "", append(cookies, planted)...)
	require.Equal(t, http.StatusFound, rec.Code)
	me := f.do(t, "GET", "/me", "", sessionCookie(rec.Result()))
	assert.Equal(t, appleSubjectForTest, decodeBody[apigen.User](t, me).Nickname)
}

func TestOauthFormCallback_Refusals(t *testing.T) {
	f, _ := newAppleFixture(t)
	tests := []struct {
		name     string
		provider string
		form     url.Values
		want     int
	}{
		{"no code", "apple", url.Values{"state": {"s"}}, http.StatusBadRequest},
		{"state not of the issued shape", "apple", url.Values{"code": {"ok"}, "state": {"s"}}, http.StatusBadRequest},
		{"state with bytes a cookie cannot hold", "apple", url.Values{"code": {"ok"}, "state": {strings.Repeat("a", 31) + "\""}}, http.StatusBadRequest},
		{"state in uppercase hex", "apple", url.Values{"code": {"ok"}, "state": {strings.Repeat("A", 32)}}, http.StatusBadRequest},
		{"no state", "apple", url.Values{"code": {"ok"}}, http.StatusBadRequest},
		{"unknown provider", "nope", url.Values{"code": {"ok"}, "state": {"s"}}, http.StatusNotFound},
		{"provider that does not post", "google", url.Values{"code": {"ok"}, "state": {"s"}}, http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := f.postCallback(t, tc.provider, tc.form)
			assert.Equal(t, tc.want, rec.Code)
			assert.Empty(t, rec.Header().Get("Location"))
			assert.Nil(t, sessionCookie(rec.Result()))
			assert.Nil(t, cookieNamed(rec, "garam_oauth_nickname"), "a refused post sets no name")
		})
	}
}

// TestOauthFormCallback_ProviderErrorReturnsToTheLoginPage holds a
// post that carries an error to the sign-in page, saying why, rather
// than to an error body; it signs nobody in either way.
func TestOauthFormCallback_ProviderErrorReturnsToTheLoginPage(t *testing.T) {
	f, _ := newAppleFixture(t)
	tests := []struct {
		name  string
		error string
		want  string
	}{
		{"cancelled by the person", "user_cancelled_authorize", "/login?error=oauth_cancelled"},
		{"refused by the provider", "invalid_request", "/login?error=oauth_failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			state, _ := startAppleLogin(t, f)
			rec := f.postCallback(t, "apple", url.Values{"error": {tc.error}, "state": {state}})
			assert.Equal(t, http.StatusSeeOther, rec.Code)
			assert.Equal(t, tc.want, rec.Header().Get("Location"))
			assert.Nil(t, sessionCookie(rec.Result()))
		})
	}
}

// TestOauthCallback_ProviderSubjectPrefixesAreTheirs holds the subject
// spaces apart (ADR-0235): a subject under `apple-` from any other
// provider is refused, as is one outside it from Apple, so no provider
// can be handed another's account.
func TestOauthCallback_ProviderSubjectPrefixesAreTheirs(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		subject  string
		want     int
	}{
		{"apple under its prefix", "apple", appleSubjectForTest, http.StatusFound},
		{"google ordinary", "google", "117421510527410544321", http.StatusFound},
		{"google under apple's prefix", "google", appleSubjectForTest, http.StatusUnauthorized},
		{"apple outside its prefix", "apple", "117421510527410544321", http.StatusUnauthorized},
		{"apple in the local space", "apple", "local-alice", http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, apple := newAppleFixture(t)
			identity := &authn.Identity{Subject: tc.subject, Nickname: "Someone"}
			f.provider.identity = identity
			apple.identity = identity
			rec := f.do(t, "GET", "/auth/login/"+tc.provider, "")
			require.Equal(t, http.StatusFound, rec.Code)
			cookies := rec.Result().Cookies()
			var state string
			for _, c := range cookies {
				if c.Name == "garam_oauth_state" {
					state = c.Value
				}
			}
			rec = f.do(t, "GET", "/auth/callback/"+tc.provider+"?code=ok&state="+state, "", cookies...)
			assert.Equal(t, tc.want, rec.Code)
			if tc.want != http.StatusFound {
				assert.Nil(t, sessionCookie(rec.Result()))
			}
		})
	}
}
