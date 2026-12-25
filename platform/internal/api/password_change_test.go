package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

func TestChangeMyPassword_IsHeldToTheSignInsAttemptBound(t *testing.T) {
	f := newFixture(t)
	cookie := signedUp(t, f)
	f.attempts.fill(authn.MaxLivePasswordAttempts)

	rec := f.do(t, "PUT", "/me/password", changeBody(registeredPassword, changedPassword), cookie)

	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
}

// TestChangeMyPassword_IsCountedForEachSession has one session spend its
// own tries, which are no sign-in's and no other session's.
func TestChangeMyPassword_IsCountedForEachSession(t *testing.T) {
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
