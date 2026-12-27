package api_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
)

// browser keeps the cookies garam sets and sends them back, as the
// browser of one person does.
type browser struct {
	f    *fixture
	jar  map[string]*http.Cookie
	host string
}

func newBrowser(f *fixture) *browser {
	return &browser{f: f, jar: map[string]*http.Cookie{}, host: "https://garam.test"}
}

func (b *browser) send(req *http.Request) *httptest.ResponseRecorder {
	for _, c := range b.jar {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.f.handler.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.jar, c.Name)
			continue
		}
		b.jar[c.Name] = c
	}
	return rec
}

// do sends what a page of garam's own does.
func (b *browser) do(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, b.host+versioned(path), strings.NewReader(body))
	req.Header.Set("Origin", b.host)
	req.Header.Set("Content-Type", "application/json")
	return b.send(req)
}

// login posts form to start a login with provider, as origin's page does.
func (b *browser) login(provider, origin string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, b.host+versioned("/auth/login/"+provider), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return b.send(req)
}

// come goes through provider and answers where the browser lands.
func (b *browser) come(t *testing.T, provider string, form url.Values) string {
	t.Helper()
	rec := b.login(provider, b.host, form)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	rec = b.do("GET", "/auth/callback/"+provider+"?code=ok&state="+b.jar["garam_oauth_state"].Value, "")
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	return rec.Header().Get("Location")
}

func (b *browser) me(t *testing.T) apigen.User {
	t.Helper()
	rec := b.do("GET", "/me", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.User](t, rec)
}

// ways lists the kinds of the browser's account.
func (b *browser) ways(t *testing.T) []apigen.SignInKind {
	t.Helper()
	rec := b.do("GET", "/me/sign-ins", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var kinds []apigen.SignInKind
	for _, way := range decodeBody[apigen.SignInWays](t, rec).Ways {
		kinds = append(kinds, way.Kind)
	}
	return kinds
}

var confirmed = url.Values{"ageConfirmed": {"true"}}

// waysFixture serves Google, Apple and mailed codes. Both providers prove
// ada@example.com and vouch for it.
type waysFixture struct {
	*emailFixture
	apple *fakeFormPostProvider
}

func newWaysFixture(t *testing.T) *waysFixture {
	t.Helper()
	f := &waysFixture{emailFixture: newEmailFixture(t)}
	f.provider.identity = &authn.Identity{Subject: "g-1", Nickname: "Ada", VerifiedEmail: "ada@example.com", EmailVouched: true}
	return f
}

// newWaysFixtureWithApple is newWaysFixture with Apple beside Google.
func newWaysFixtureWithApple(t *testing.T) *waysFixture {
	t.Helper()
	base, apple := newAppleFixture(t)
	apple.identity.Nickname, apple.identity.VerifiedEmail, apple.identity.EmailVouched = "Ada A", "ada@example.com", true
	f := &waysFixture{apple: apple, emailFixture: &emailFixture{fixture: base, sender: &fakeSender{}, suppressed: fakeSuppressions{}}}
	f.codes = &fakeEmailCodeStore{f: base, rows: map[authn.EmailFlow]*fakeEmailCode{}}
	f.server.WithEmailSignUp(api.EmailSignUp{Codes: f.codes, Sender: f.sender, Suppressions: f.suppressed,
		Asked: func(api.EmailCodeResult) {}})
	base.provider.identity = &authn.Identity{Subject: "g-1", Nickname: "Ada", VerifiedEmail: "ada@example.com", EmailVouched: true}
	return f
}

// age makes every way so far one that was added long ago.
func (f *waysFixture) age() { clear(f.signIns.added) }

func reasonAnd(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	if rec.Code < 400 {
		return rec.Code, ""
	}
	if body := decodeBody[apigen.Error](t, rec); body.Reason != nil {
		return rec.Code, *body.Reason
	}
	return rec.Code, ""
}

func refusedAs(t *testing.T, rec *httptest.ResponseRecorder, code int, reason string) {
	t.Helper()
	gotCode, gotReason := reasonAnd(t, rec)
	assert.Equal(t, code, gotCode, rec.Body.String())
	assert.Equal(t, reason, gotReason)
}

// TestHeldSignIn_IsFinishedWithoutTheProvider: the held sign-in says who
// it is of, makes nothing without the age, and makes the account once.
func TestHeldSignIn_IsFinishedWithoutTheProvider(t *testing.T) {
	f := newWaysFixture(t)
	b := newBrowser(f.fixture)
	require.Equal(t, "/register/finish", b.come(t, "google", url.Values{"next": {"/console/x"}}))

	held := decodeBody[apigen.HeldSignIn](t, b.do("GET", "/auth/held", ""))
	assert.Equal(t, "Ada", *held.Nickname)
	assert.False(t, held.Add)
	assert.Empty(t, held.Accounts)
	assert.WithinDuration(t, time.Now().Add(10*time.Minute), held.ExpiresAt, time.Minute)

	refusedAs(t, b.do("POST", "/auth/held/account", `{}`), http.StatusBadRequest, "age_unconfirmed")
	other := httptest.NewRequest(http.MethodPost, b.host+versioned("/auth/held/account"), strings.NewReader(`{"ageConfirmed":true}`))
	other.Header.Set("Content-Type", "application/json")
	other.Header.Set("Origin", "https://evil.example")
	refusedAs(t, b.send(other), http.StatusForbidden, "other_site")
	assert.Empty(t, f.users.byID)

	cookie := b.jar["garam_held_sign_in"]
	assert.True(t, cookie.HttpOnly)
	assert.Empty(t, cookie.Domain)
	rec := b.do("POST", "/auth/held/account", `{"ageConfirmed":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "/console/x", decodeBody[apigen.HeldAccount](t, rec).Next)
	assert.Equal(t, "Ada", b.me(t).Nickname)
	assert.NotContains(t, b.jar, "garam_held_sign_in")

	b.jar[cookie.Name] = cookie
	refusedAs(t, b.do("POST", "/auth/held/account", `{"ageConfirmed":true}`), http.StatusNotFound, "")
	assert.Len(t, f.users.byID, 1)
}

// TestHeldSignIn_SignsInToTheAccountItsWayGotMeanwhile makes no second one.
func TestHeldSignIn_SignsInToTheAccountItsWayGotMeanwhile(t *testing.T) {
	f := newWaysFixture(t)
	late, first := newBrowser(f.fixture), newBrowser(f.fixture)
	require.Equal(t, "/register/finish", late.come(t, "google", nil))
	require.Equal(t, "/console", first.come(t, "google", confirmed))
	assert.Equal(t, http.StatusOK, late.do("POST", "/auth/held/account", `{}`).Code)
	assert.Equal(t, first.me(t).Grn, late.me(t).Grn)
}

// TestHeldSignIn_TellsOfTheAccountsOfTheAddress: the kinds are told where
// the provider vouches for the address and not otherwise, and another
// account is made only by who asked for one.
func TestHeldSignIn_TellsOfTheAccountsOfTheAddress(t *testing.T) {
	for _, vouched := range []bool{true, false} {
		f := newWaysFixture(t)
		f.signUp(t, "ada@example.com", "Ada")
		f.provider.identity.EmailVouched = vouched
		b := newBrowser(f.fixture)
		landing := b.come(t, "google", confirmed)
		if !vouched {
			assert.Equal(t, "/console", landing, "nobody proved the mailbox, so nobody is told")
			continue
		}
		require.Equal(t, "/register/finish", landing)
		assert.Equal(t, []apigen.SignInKind{"email"}, decodeBody[apigen.HeldSignIn](t, b.do("GET", "/auth/held", "")).Accounts)
		rec := b.do("POST", "/auth/held/account", `{"ageConfirmed":true}`)
		refusedAs(t, rec, http.StatusConflict, "account_elsewhere")
		assert.Equal(t, &[]apigen.SignInKind{"email"}, decodeBody[apigen.Error](t, rec).Accounts)
		assert.Len(t, f.users.byID, 1)
		assert.Equal(t, http.StatusCreated, b.do("POST", "/auth/held/account", `{"ageConfirmed":true,"separate":true}`).Code)
		assert.Len(t, f.users.byID, 2)
	}
}

// TestHeldSignIn_IsAddedToAnAccountOfItsAddressAlone: whoever signs in next
// on the browser is not given the way of who came before, and signing out
// forgets it.
func TestHeldSignIn_IsAddedToAnAccountOfItsAddressAlone(t *testing.T) {
	held := func(t *testing.T) (*waysFixture, *browser) {
		f := newWaysFixture(t)
		f.signUp(t, "ada@example.com", "Ada")
		f.signUp(t, "eve@example.com", "Eve")
		b := newBrowser(f.fixture)
		require.Equal(t, "/register/finish", b.come(t, "google", nil))
		return f, b
	}
	t.Run("another's account", func(t *testing.T) {
		_, b := held(t)
		require.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("eve@example.com", registeredPassword)).Code)
		refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusNotFound, "")
		assert.Equal(t, []apigen.SignInKind{"email"}, b.ways(t))
	})
	t.Run("the account of the address", func(t *testing.T) {
		_, b := held(t)
		require.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
		rec := b.do("POST", "/me/sign-ins", `{"held":true}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		assert.Equal(t, []apigen.SignInKind{"email", "google"}, b.ways(t))
		refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusNotFound, "")
	})
	t.Run("an address nobody vouches for", func(t *testing.T) {
		f, b := held(t)
		for token, row := range f.heldSignIns.rows {
			row.Address.Vouched = false
			f.heldSignIns.rows[token] = row
		}
		require.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
		refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusNotFound, "")
	})
	t.Run("after signing out", func(t *testing.T) {
		f, b := held(t)
		require.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("eve@example.com", registeredPassword)).Code)
		require.Equal(t, http.StatusNoContent, b.do("POST", "/auth/logout", "").Code)
		assert.Empty(t, f.heldSignIns.rows)
		assert.Empty(t, b.jar["garam_held_sign_in"])
	})
}

// TestLoginToAdd_ProvesAWayForTheSignInItWasStartedOn: it signs nobody in,
// lands on the page of the ways and is added by that sign-in alone.
func TestLoginToAdd_ProvesAWayForTheSignInItWasStartedOn(t *testing.T) {
	add := url.Values{"add": {"true"}, "next": {"/sign-in-methods?add=google"}}
	f := newWaysFixture(t)
	b := newBrowser(f.fixture)
	refusedAs(t, b.login("google", b.host, add), http.StatusUnauthorized, "")

	b.jar["garam_session"] = sessionCookie(f.signUp(t, "eve@example.com", "Eve").Result())
	was := b.me(t).Grn
	refusedAs(t, b.login("google", "https://evil.example", add), http.StatusForbidden, "other_site")
	refusedAs(t, b.login("google", "", add), http.StatusForbidden, "other_site")
	require.Equal(t, "/sign-in-methods?add=google", b.come(t, "google", add))
	assert.Equal(t, was, b.me(t).Grn, "nobody is signed in by it")
	assert.Equal(t, []apigen.SignInKind{"email"}, b.ways(t), "nothing is added by coming back")
	assert.True(t, decodeBody[apigen.HeldSignIn](t, b.do("GET", "/auth/held", "")).Add)
	refusedAs(t, b.do("POST", "/auth/held/account", `{"ageConfirmed":true}`), http.StatusNotFound, "")

	mine := b.jar["garam_session"]
	// Another sign-in of the same account, holding what this one proved.
	other := newBrowser(f.fixture)
	maps.Copy(other.jar, b.jar)
	delete(other.jar, "garam_session")
	require.Equal(t, http.StatusOK, other.do("POST", "/auth/password/login", loginBody("eve@example.com", registeredPassword)).Code)
	refusedAs(t, other.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusNotFound, "")
	rec := b.do("POST", "/me/sign-ins", `{"held":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, apigen.SignInKind("google"), decodeBody[apigen.SignInWay](t, rec).Kind)

	assert.Equal(t, "/sign-in-methods", newBrowserOf(f, mine).come(t, "google", url.Values{"add": {"true"}, "next": {"https://evil.example"}}))
	refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusNotFound, "")
}

func newBrowserOf(f *waysFixture, session *http.Cookie) *browser {
	b := newBrowser(f.fixture)
	b.jar[session.Name] = session
	return b
}

// TestAddMySignIn_RefusesAWayThatIsTakenAndKeepsTheProof.
func TestAddMySignIn_RefusesAWayThatIsTakenAndKeepsTheProof(t *testing.T) {
	f := newWaysFixture(t)
	require.Equal(t, "/console", newBrowser(f.fixture).come(t, "google", confirmed))
	b := newBrowserOf(f, sessionCookie(f.signUp(t, "eve@example.com", "Eve").Result()))
	add := url.Values{"add": {"true"}}
	b.come(t, "google", add)
	for range 2 {
		refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusConflict, "way_elsewhere")
	}
	f.provider.identity = &authn.Identity{Subject: "g-2"}
	b.come(t, "google", add)
	require.Equal(t, http.StatusCreated, b.do("POST", "/me/sign-ins", `{"held":true}`).Code)
	f.provider.identity = &authn.Identity{Subject: "g-3"}
	b.come(t, "google", add)
	refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusConflict, "way_exists")
	assert.Equal(t, []apigen.SignInKind{"email", "google"}, b.ways(t))
}

// TestAddMySignIn_AddsAnAddressWithItsCode: with a password where the
// account has none, which then signs in, and with none where it has.
func TestAddMySignIn_AddsAnAddressWithItsCode(t *testing.T) {
	f := newWaysFixture(t)
	b := newBrowser(f.fixture)
	require.Equal(t, "/console", b.come(t, "google", confirmed))
	assert.Equal(t, "ada@example.com", *decodeBody[apigen.SignInWays](t, b.do("GET", "/me/sign-ins", "")).Address)

	flow, code := f.code(t, "ada@example.com")
	body := map[string]any{"email": "ada@example.com", "flow": flow, "code": code}
	send := func() *httptest.ResponseRecorder {
		return b.do("POST", "/me/sign-ins", jsonOf(t, map[string]any{"email": body}))
	}
	refusedAs(t, send(), http.StatusBadRequest, "")
	body["password"] = registeredPassword
	body["code"] = "00000000"
	refusedAs(t, send(), http.StatusUnauthorized, "code_rejected")
	body["code"] = code
	rec := send()
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	told := f.sender.sent[len(f.sender.sent)-1]
	assert.Equal(t, "ada@example.com", told.To.Mailbox())
	assert.Equal(t, "[garam] 로그인 방법을 연결했습니다 · A way to sign in was connected", told.Subject)
	assert.NotContains(t, told.Text, "http")

	by := newBrowser(f.fixture)
	require.Equal(t, http.StatusOK, by.do("POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
	assert.Equal(t, b.me(t).Grn, by.me(t).Grn)
	refusedAs(t, send(), http.StatusConflict, "way_exists")
}

// TestAddMySignIn_KeepsThePasswordOfAnAccountWithAUsername.
func TestAddMySignIn_KeepsThePasswordOfAnAccountWithAUsername(t *testing.T) {
	f := newEmailFixture(t)
	u, err := authn.UsernameSignIn("ada")
	require.NoError(t, err)
	b := newBrowser(f.fixture)
	b.jar["garam_session"] = f.sessionCookieFor(t, "local-ada", "Ada")
	verifier, err := authn.NewVerifier(registeredPassword)
	require.NoError(t, err)
	who, err := f.signIns.Find(testCtx(t), u)
	require.NoError(t, err)
	require.NoError(t, f.credentials.Create(testCtx(t), who, verifier))

	flow, code := f.code(t, "ada@example.com")
	body := map[string]any{"email": "ada@example.com", "flow": flow, "code": code, "password": "another fine passphrase"}
	send := func() *httptest.ResponseRecorder {
		return b.do("POST", "/me/sign-ins", jsonOf(t, map[string]any{"email": body}))
	}
	refusedAs(t, send(), http.StatusBadRequest, "")
	delete(body, "password")
	require.Equal(t, http.StatusCreated, send().Code)

	// The address, just added, replaces no password of the username's.
	const fresh = "another fine passphrase"
	flow, code = f.code(t, "ada@example.com")
	for range 2 * authn.MaxEmailCodeTries {
		refusedAs(t, f.verify(t, "ada@example.com", flow, code, "", map[string]any{"password": fresh}), http.StatusForbidden, "way_added_recently")
	}
	assert.Equal(t, http.StatusOK, b.do("GET", "/me", "").Code)
	assert.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
}

// TestSignInChanges_TakeAPersonWhoSignedInJustNow, in a browser or garam's
// own app, and exactly one proof.
func TestSignInChanges_TakeAPersonWhoSignedInJustNow(t *testing.T) {
	f := newWaysFixture(t)
	cookie := sessionCookie(f.signUp(t, "ada@example.com", "Ada").Result())
	b := newBrowserOf(f, cookie)
	for _, body := range []string{`{}`, `{"held":false}`, `{"held":true,"google":{"idToken":"x"}}`} {
		refusedAs(t, b.do("POST", "/me/sign-ins", body), http.StatusBadRequest, "")
	}
	for _, provider := range []string{"google", "apple"} {
		refusedAs(t, b.do("POST", "/me/sign-ins", `{"`+provider+`":{"idToken":"x"}}`), http.StatusForbidden, "")
	}
	sess := f.sessions.byID[cookie.Value]
	sess.SignedInAt = time.Now().Add(-11 * time.Minute)
	refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusForbidden, "sign_in_again")
	refusedAs(t, b.do("DELETE", "/me/sign-ins/email", ""), http.StatusForbidden, "sign_in_again")

	sess.SignedInAt = time.Now()
	sess.Kind, sess.Name = authn.SessionCLI, "garam-cli"
	refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusForbidden, "")
	refusedAs(t, b.do("DELETE", "/me/sign-ins/email", ""), http.StatusForbidden, "")
	assert.Equal(t, http.StatusOK, b.do("GET", "/me/sign-ins", "").Code, "control: it reads them")
}

// TestSignInChanges_AreRefusedToAnAccountBeingDeleted.
func TestSignInChanges_AreRefusedToAnAccountBeingDeleted(t *testing.T) {
	f := newWaysFixture(t)
	f.deletable()
	b := newBrowserOf(f, sessionCookie(f.signUp(t, "eve@example.com", "Eve").Result()))
	b.come(t, "google", url.Values{"add": {"true"}})
	session := b.jar["garam_session"]
	require.Equal(t, http.StatusOK, b.do("PUT", "/me/deletion", "").Code)
	b.jar["garam_session"] = session
	refusedAs(t, b.do("POST", "/me/sign-ins", `{"held":true}`), http.StatusForbidden, "account_closing")
	refusedAs(t, b.do("DELETE", "/me/sign-ins/email", ""), http.StatusForbidden, "account_closing")
	require.Equal(t, http.StatusNoContent, b.do("DELETE", "/me/deletion", "").Code)
	assert.Equal(t, http.StatusCreated, b.do("POST", "/me/sign-ins", `{"held":true}`).Code)
}

// TestRemoveMySignIn_IsForWhoSignedInByAnotherWay, and one just added takes
// off none that was there first.
func TestRemoveMySignIn_IsForWhoSignedInByAnotherWay(t *testing.T) {
	f := newWaysFixture(t)
	f.signUp(t, "ada@example.com", "Ada")
	b := newBrowser(f.fixture)
	b.come(t, "google", nil)
	require.Equal(t, http.StatusOK, b.do("POST", "/auth/password/login", loginBody("ada@example.com", registeredPassword)).Code)
	refusedAs(t, b.do("DELETE", "/me/sign-ins/email", ""), http.StatusConflict, "last_way")
	refusedAs(t, b.do("DELETE", "/me/sign-ins/apple", ""), http.StatusNotFound, "")
	require.Equal(t, http.StatusCreated, b.do("POST", "/me/sign-ins", `{"held":true}`).Code)
	refusedAs(t, b.do("DELETE", "/me/sign-ins/email", ""), http.StatusForbidden, "sign_in_other_way")

	g := newBrowser(f.fixture)
	require.Equal(t, "/console", g.come(t, "google", nil))
	refusedAs(t, g.do("DELETE", "/me/sign-ins/email", ""), http.StatusForbidden, "way_added_recently")
	assert.Equal(t, []apigen.SignInKind{"email", "google"}, g.ways(t))

	f.age()
	require.Equal(t, http.StatusNoContent, g.do("DELETE", "/me/sign-ins/email", "").Code)
	assert.Equal(t, "[garam] 로그인 방법의 연결을 해제했습니다 · A way to sign in was disconnected", f.sender.sent[len(f.sender.sent)-1].Subject)
	assert.Equal(t, []apigen.SignInKind{"google"}, g.ways(t))

	// Every change is told, on the sign-in that made it as well.
	both := *g.me(t).SignInChanges
	require.Len(t, both, 2, "a later change does not hide the one before")
	assert.Equal(t, []apigen.SignInChangeChange{apigen.Removed, apigen.Added}, []apigen.SignInChangeChange{both[0].Change, both[1].Change})
	assert.Equal(t, both, *b.me(t).SignInChanges)
	assert.NotEqual(t, both[0].Id, both[1].Id)
	assert.True(t, both[0].At.After(both[1].At))
}

// TestAddressAtHand_IsOfTheSignInItWasWrittenFor: another sign-in on the
// browser, signing out and a changed cookie leave none.
func TestAddressAtHand_IsOfTheSignInItWasWrittenFor(t *testing.T) {
	const cookie = "garam_sign_in_address"
	f := newWaysFixture(t)
	address := func(b *browser) *string {
		return decodeBody[apigen.SignInWays](t, b.do("GET", "/me/sign-ins", "")).Address
	}
	b := newBrowser(f.fixture)
	require.Equal(t, "/console", b.come(t, "google", confirmed))
	require.NotNil(t, address(b))
	of := b.jar[cookie]
	assert.True(t, of.HttpOnly)

	eve := newBrowserOf(f, sessionCookie(f.signUp(t, "eve@example.com", "Eve").Result()))
	eve.jar[cookie] = of
	assert.Nil(t, address(eve), "another's sign-in")
	changed := *of
	changed.Value = of.Value[:len(of.Value)-4] + "AAAA"
	b.jar[cookie] = &changed
	assert.Nil(t, address(b), "changed by the browser's holder")
	b.jar[cookie] = of
	require.NotNil(t, address(b), "control")

	f.provider.identity = &authn.Identity{Subject: "g-9"}
	require.Equal(t, "/console", b.come(t, "google", confirmed))
	assert.NotContains(t, b.jar, cookie, "a sign-in with no address forgets the last one's")
	b.jar[cookie] = of
	require.Equal(t, http.StatusNoContent, b.do("POST", "/auth/logout", "").Code)
	assert.NotContains(t, b.jar, cookie)

	// It goes on with a held sign-in to the session that ends it.
	f.provider.identity = &authn.Identity{Subject: "g-10", VerifiedEmail: "bob@example.com"}
	require.Equal(t, "/register/finish", b.come(t, "google", nil))
	require.Equal(t, http.StatusCreated, b.do("POST", "/auth/held/account", `{"ageConfirmed":true}`).Code)
	require.NotNil(t, address(b))
	assert.Equal(t, "bob@example.com", *address(b))
}

// TestVerifyEmailCode_TellsHowTheAccountsOfTheAddressAreSignedInTo, for a
// new account and a forgotten password, to a right code alone, and keeps
// the code.
func TestVerifyEmailCode_TellsHowTheAccountsOfTheAddressAreSignedInTo(t *testing.T) {
	f := newWaysFixture(t)
	require.Equal(t, "/console", newBrowser(f.fixture).come(t, "google", confirmed))
	flow, code := f.code(t, "ada@example.com")
	refusedAs(t, f.verify(t, "ada@example.com", flow, "00000000", "Ada", nil), http.StatusUnauthorized, "code_rejected")
	for range authn.MaxEmailCodeTries {
		for _, nickname := range []string{"Ada", ""} {
			rec := f.verify(t, "ada@example.com", flow, code, nickname, nil)
			refusedAs(t, rec, http.StatusConflict, "account_elsewhere")
			assert.Equal(t, &[]apigen.SignInKind{"google"}, decodeBody[apigen.Error](t, rec).Accounts)
		}
	}
	assert.Len(t, f.users.byID, 1)
	assert.Equal(t, http.StatusCreated, f.verify(t, "ada@example.com", flow, code, "Ada", map[string]any{"separate": true}).Code)
	assert.Len(t, f.users.byID, 2)
}

// revokingApple is Apple's provider with what ends garam's access.
type revokingApple struct {
	*fakeFormPostProvider
	revoked []string
	fail    error
}

func (p *revokingApple) Revoke(_ context.Context, grant string) error {
	p.revoked = append(p.revoked, grant)
	return p.fail
}

// TestRequestMyDeletion_EndsGaramsAccessAtApple with the grant of the
// sign-in it is asked on, and says where there is none; what Apple answers
// holds nothing up.
func TestRequestMyDeletion_EndsGaramsAccessAtApple(t *testing.T) {
	for name, tc := range map[string]struct {
		grant  string
		fail   error
		byHand bool
	}{
		"with a grant":          {grant: "access", byHand: false},
		"Apple does not answer": {grant: "access", fail: errors.New("the service is gone")},
		"without one":           {byHand: true},
	} {
		t.Run(name, func(t *testing.T) {
			apple := &revokingApple{fail: tc.fail, fakeFormPostProvider: &fakeFormPostProvider{fakeProvider{
				name: "apple", identity: &authn.Identity{Subject: appleSubjectForTest, Grant: tc.grant}}}}
			f := newFixture(t, apple)
			f.deletable()
			f.server.WithSignInGrants(&fakeSignInGrantStore{f: f, kept: map[string]string{}})
			b := newBrowser(f)
			require.Equal(t, "/console", b.come(t, "apple", confirmed))
			byHand := decodeBody[apigen.AccountDeletion](t, b.do("GET", "/me/deletion", "")).AppleByHand
			require.NotNil(t, byHand)
			assert.Equal(t, tc.byHand, *byHand)
			require.Equal(t, http.StatusOK, b.do("PUT", "/me/deletion", "").Code)
			if tc.grant == "" {
				assert.Empty(t, apple.revoked)
				return
			}
			assert.Equal(t, []string{tc.grant}, apple.revoked)
		})
	}
}

// TestLogin_RefusalsOfOneThatAddsLandOnThePageOfTheWays.
func TestLogin_RefusalsOfOneThatAddsLandOnThePageOfTheWays(t *testing.T) {
	f := newWaysFixtureWithApple(t)
	b := newBrowserOf(f, sessionCookie(f.signUp(t, "eve@example.com", "Eve").Result()))
	require.Equal(t, http.StatusFound, b.login("apple", b.host, url.Values{"add": {"true"}}).Code)
	cancelled := url.Values{"error": {"user_cancelled_authorize"}, "state": {b.jar["garam_oauth_state"].Value}}
	assert.Equal(t, "/sign-in-methods?error=oauth_cancelled", f.postCallback(t, "apple", cancelled).Header().Get("Location"))
	require.Equal(t, http.StatusFound, b.login("apple", b.host, nil).Code)
	cancelled.Set("state", b.jar["garam_oauth_state"].Value)
	assert.Equal(t, "/login?error=oauth_cancelled", f.postCallback(t, "apple", cancelled).Header().Get("Location"))
}
