package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
)

const changedPassword = "another-horse-battery-staple"

func changeBody(current, next string) string {
	return fmt.Sprintf(`{"currentPassword":%q,"newPassword":%q}`, current, next)
}

// signedUp registers alice and answers her browser session's cookie.
func signedUp(t *testing.T, f *fixture) *http.Cookie {
	t.Helper()
	rec := f.do(t, "POST", "/auth/password/register", openRegisterBody("alice", registeredPassword))
	require.Equal(t, http.StatusCreated, rec.Code)
	cookie := sessionCookie(rec.Result())
	require.NotNil(t, cookie)
	return cookie
}

func TestChangeMyPassword_ReplacesThePasswordAndKeepsTheSession(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)

	rec := f.do(t, "PUT", "/me/password", changeBody(registeredPassword, changedPassword), cookie)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	assert.Equal(t, http.StatusUnauthorized,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	assert.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", changedPassword)).Code)
	me := f.do(t, "GET", "/me", "", cookie)
	require.Equal(t, http.StatusOK, me.Code)
	has := decodeBody[apigen.User](t, me).HasPassword
	require.NotNil(t, has)
	assert.True(t, *has)
}

func TestChangeMyPassword_RefusesAWrongCurrentPasswordAsASignInIsRefused(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)

	rec := f.do(t, "PUT", "/me/password", changeBody("not-the-password-at-all", changedPassword), cookie)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, problem(http.StatusUnauthorized, "unauthenticated", authn.ErrPasswordRejected.Error()),
		decodeBody[apigen.Error](t, rec))
	assert.NotContains(t, rec.Body.String(), "not-the-password-at-all")
	assert.Len(t, f.attempts.live, 1, "a failure keeps its slot")
	assert.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
}

// TestChangeMyPassword_AndSignInsFillNoBoundOfEachOther has the sign-ins
// of a deployment at their bound, and then an account's changes at its.
func TestChangeMyPassword_AndSignInsFillNoBoundOfEachOther(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)
	f.attempts.fill(authn.MaxLivePasswordAttempts)

	require.Equal(t, http.StatusTooManyRequests,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	assert.Equal(t, http.StatusNoContent,
		f.do(t, "PUT", "/me/password", changeBody(registeredPassword, changedPassword), cookie).Code)

	for i := range authn.MaxPasswordChangeAttemptsPerAccount {
		require.NoError(t, f.attempts.Record(testCtx(t), authn.NewChangeAttempt(fmt.Sprint(i), fmt.Sprint("sign-in-", i), f.accountNamed(t, "alice").String())))
	}
	assert.Equal(t, http.StatusTooManyRequests,
		f.do(t, "PUT", "/me/password", changeBody(changedPassword, registeredPassword), cookie).Code)
	f.attempts.releaseOne()
	assert.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", changedPassword)).Code)
}

// TestChangeMyPassword_MoreSessionsAreNoMoreTries opens a web client's
// sessions from one sign-in, and then signs in again and again: the first
// share the sign-in's tries, and all of them the account's.
func TestChangeMyPassword_MoreSessionsAreNoMoreTries(t *testing.T) {
	f := newFixture(t)
	first := signedUp(t, f)
	wrong := func(from *http.Cookie) int {
		return f.do(t, "PUT", "/me/password", changeBody("not-the-password-at-all", changedPassword), from).Code
	}
	held, err := f.sessions.Get(testCtx(t), first.Value)
	require.NoError(t, err)
	// openedFrom is a session as the console's code exchange opens it.
	openedFrom := func(signIn string) *http.Cookie {
		opened := authn.NewSession(held.User, time.Hour)
		opened.SignIn = signIn
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, f.sessions.Create(testCtx(t), token, opened))
		return &http.Cookie{Name: first.Name, Value: token}
	}
	for range authn.MaxPasswordAttemptsPerHolder {
		require.Equal(t, http.StatusUnauthorized, wrong(openedFrom(held.SignIn)))
	}
	assert.Equal(t, http.StatusTooManyRequests, wrong(openedFrom(held.SignIn)))
	assert.Equal(t, http.StatusTooManyRequests, wrong(first))

	taken := authn.MaxPasswordAttemptsPerHolder
	for signIn := 0; taken < authn.MaxPasswordChangeAttemptsPerAccount; signIn++ {
		for range authn.MaxPasswordAttemptsPerHolder {
			require.NoError(t, f.attempts.Record(testCtx(t),
				authn.NewChangeAttempt(fmt.Sprint("try-", taken), fmt.Sprint("sign-in-", signIn), held.User.String())))
			taken++
		}
	}
	assert.Equal(t, http.StatusTooManyRequests, wrong(openedFrom("a sign-in with no try yet")))
}

// TestChangeMyPassword_IsCountedForEachSignIn has one sign-in spend its
// own tries, which are no other sign-in's.
func TestChangeMyPassword_IsCountedForEachSignIn(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)
	signIn := f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword))
	require.Equal(t, http.StatusOK, signIn.Code)
	other := sessionCookie(signIn.Result())
	change := func(from *http.Cookie, current string) int {
		return f.do(t, "PUT", "/me/password", changeBody(current, changedPassword), from).Code
	}
	for range authn.MaxPasswordAttemptsPerHolder {
		require.Equal(t, http.StatusUnauthorized, change(cookie, "not-the-password-at-all"))
	}
	assert.Equal(t, http.StatusTooManyRequests, change(cookie, registeredPassword))
	assert.Equal(t, http.StatusOK, f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code)
	assert.Equal(t, http.StatusNoContent, change(other, registeredPassword))
}

func TestChangeMyPassword_HoldsTheNewPasswordToTheRegistrationRule(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)

	rec := f.do(t, "PUT", "/me/password", changeBody(registeredPassword, "short"), cookie)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, f.attempts.live)
}

func TestChangeMyPassword_RefusesAnAccountWithoutAPassword(t *testing.T) {
	f := newFixture(t)
	cookie := f.sessionCookieFor(t, "google-sub", "bob")

	rec := f.do(t, "PUT", "/me/password", changeBody(registeredPassword, changedPassword), cookie)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, authn.ErrNoPassword.Error(), detailOf(decodeBody[apigen.Error](t, rec)))

	has := decodeBody[apigen.User](t, f.do(t, "GET", "/me", "", cookie)).HasPassword
	require.NotNil(t, has)
	assert.False(t, *has)
}

// A bot's, a delegated and a connection token are no session row, and a
// CLI's or a desktop's session is not a browser's.
func TestChangeMyPassword_IsABrowserSessionsAlone(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)
	body := changeBody(registeredPassword, changedPassword)

	present := func(authorization string) int {
		req := httptest.NewRequest(http.MethodPut, "/v1/me/password", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authorization)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		return rec.Code
	}
	assert.Equal(t, http.StatusUnauthorized, present("DPoP delegated-bot-token"))
	assert.Equal(t, http.StatusUnauthorized, present("Bearer connection-or-bot-token"))

	sess, err := f.sessions.Get(testCtx(t), cookie.Value)
	require.NoError(t, err)
	cli := *sess
	cli.Kind = authn.SessionCLI
	require.NoError(t, f.sessions.Create(testCtx(t), "cli-access-token", &cli))
	assert.Equal(t, http.StatusForbidden, present("Bearer cli-access-token"))

	assert.Equal(t, http.StatusOK,
		f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword)).Code,
		"nothing changed")
}
