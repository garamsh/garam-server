package api_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// TestSignInAgain_EndsTheSignInOfTheCookieItWritesOver: every way a
// browser signs in ends the sign-in whose cookie it came with, and
// leaves that of another browser standing.
func TestSignInAgain_EndsTheSignInOfTheCookieItWritesOver(t *testing.T) {
	tests := []struct {
		name   string
		signIn func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder)
	}{
		{"a password", func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder) {
			f := newFixture(t)
			made := f.do(t, "POST", "/auth/password/register",
				registerBody(inviteTo(t, f, "acme", "invite-tok"), "alice", registeredPassword))
			require.Equal(t, http.StatusCreated, made.Code)
			seed(t, f, previous)
			return f, f.do(t, "POST", "/auth/password/login", loginBody("alice", registeredPassword), previous)
		}},
		{"a registration", func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder) {
			f := newFixture(t)
			seed(t, f, previous)
			return f, f.do(t, "POST", "/auth/password/register",
				registerBody(inviteTo(t, f, "acme", "invite-tok"), "alice", registeredPassword), previous)
		}},
		{"a mailed code", func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder) {
			f := newEmailFixture(t)
			seed(t, f.fixture, previous)
			flow, code := f.code(t, "ada@example.com")
			return f.fixture, f.do(t, "POST", "/auth/email/verify", jsonOf(t, map[string]any{
				"email": "ada@example.com", "flow": flow, "code": code, "password": registeredPassword,
				"nickname": "Ada", "ageConfirmed": true,
			}), previous)
		}},
		{"a provider", func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder) {
			f := callbackFixture(t)
			seed(t, f, previous)
			require.NoError(t, f.states.Issue(testCtx(t), "state-abc", time.Minute, signingUp))
			return f, f.do(t, "GET", "/auth/callback/google?code=ok&state=state-abc", "",
				oauthStateCookie("state-abc"), oauthVerifierCookie("verifier-xyz"), previous)
		}},
		{"a held sign-in", func(t *testing.T, previous *http.Cookie) (*fixture, *httptest.ResponseRecorder) {
			f := newFixture(t)
			seed(t, f, previous)
			signIn, err := authn.ProviderSignIn("google", "123")
			require.NoError(t, err)
			require.NoError(t, f.heldSignIns.Hold(testCtx(t), "held", authn.HeldSignIn{SignIn: signIn, Nickname: "Ada"}))
			return f, f.do(t, "POST", "/auth/held/account", `{"ageConfirmed":true}`,
				&http.Cookie{Name: "garam_held_sign_in", Value: "held"}, previous)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previous := &http.Cookie{Name: "garam_session", Value: "previous"}

			f, rec := tt.signIn(t, previous)

			made := sessionCookie(rec.Result())
			require.NotNil(t, made, rec.Body.String())
			assert.Equal(t, http.StatusOK, f.do(t, "GET", "/me", "", made).Code)
			assert.Equal(t, http.StatusUnauthorized, f.do(t, "GET", "/me", "", previous).Code)
			assert.Equal(t, http.StatusOK,
				f.do(t, "GET", "/me", "", &http.Cookie{Name: "garam_session", Value: "elsewhere"}).Code)
		})
	}
}

// TestSignInAgain_WritesNoCookieWhereTheEarlierSignInStands: a browser
// keeps the cookie that can still sign its earlier sign-in out.
func TestSignInAgain_WritesNoCookieWhereTheEarlierSignInStands(t *testing.T) {
	f := newFixture(t)
	made := f.do(t, "POST", "/auth/password/register",
		registerBody(inviteTo(t, f, "acme", "invite-tok"), "alice", registeredPassword))
	require.Equal(t, http.StatusCreated, made.Code)
	f.sessions.deleteErr = errors.New("database down")

	rec := f.do(t, "POST", "/auth/password/login",
		loginBody("alice", registeredPassword), sessionCookie(made.Result()))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Nil(t, sessionCookie(rec.Result()))
}

// seed signs a person in twice: as the browser whose cookie is
// previous, and as another one.
func seed(t *testing.T, f *fixture, previous *http.Cookie) {
	t.Helper()
	other := f.sessionCookieFor(t, "usr-other", "Other")
	session, err := f.sessions.Get(testCtx(t), other.Value)
	require.NoError(t, err)
	require.NoError(t, f.sessions.Create(testCtx(t), previous.Value, authn.NewSession(session.User, time.Hour)))
	require.NoError(t, f.sessions.Create(testCtx(t), "elsewhere", authn.NewSession(session.User, time.Hour)))
}
