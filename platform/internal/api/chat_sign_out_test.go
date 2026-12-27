package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam/lib/grn"
)

const chatSignOutAt = "https://chat.garam.test/auth/sign-out"

func signOutFixture(t *testing.T, address string) (*fixture, *http.Cookie) {
	t.Helper()
	f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, ChatSignOutAddress: address})
	cookie := f.sessionCookieFor(t, "ada", "Ada")
	f.sessions.chatSignIn = "the chat's token"
	return f, cookie
}

func TestBeginChatSignOut_AnswersTheChatsAddressWithAValueSpentOnce(t *testing.T) {
	f, cookie := signOutFixture(t, chatSignOutAt)
	rec := f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	address, err := url.Parse(decodeBody[apigen.ChatSignOut](t, rec).Address)
	require.NoError(t, err)
	value := address.Query().Get("value")
	require.NotEmpty(t, value)
	assert.Equal(t, chatSignOutAt, strings.TrimSuffix(address.String(), "?"+address.RawQuery))

	spend := func(token, value string) int {
		body := `{"token":"` + token + `","value":"` + value + `"}`
		return f.do(t, http.MethodPost, "/auth/chat-sign-out/spend", body).Code
	}
	assert.Equal(t, http.StatusNotFound, spend("another token", value))
	assert.Equal(t, http.StatusNoContent, spend("the chat's token", value))
	assert.Equal(t, http.StatusNotFound, spend("the chat's token", value))
}

func TestBeginChatSignOut_MakesNothingWithoutAChatToReach(t *testing.T) {
	f, cookie := signOutFixture(t, "")
	assert.Equal(t, http.StatusNoContent, f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie).Code)
	assert.Empty(t, f.sessions.chatValues)

	f, cookie = signOutFixture(t, chatSignOutAt)
	f.sessions.chatSignIn = ""
	assert.Equal(t, http.StatusNoContent, f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie).Code)
}

// Only a browser's session of garam's web asks for one.
func TestBeginChatSignOut_IsForABrowsersSessionAlone(t *testing.T) {
	f, cookie := signOutFixture(t, chatSignOutAt)
	assert.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/auth/chat-sign-out", "").Code)
	f.sessions.byID[cookie.Value].Kind = authn.SessionCLI
	assert.Equal(t, http.StatusForbidden, f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie).Code)
	f.sessions.byID[cookie.Value].Kind = authn.SessionChat
	assert.Equal(t, http.StatusUnauthorized, f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie).Code)
	assert.Empty(t, f.sessions.chatValues)
}

func TestSpendChatSignOut_RefusesWhatIsNoTokenAndValue(t *testing.T) {
	f, _ := signOutFixture(t, chatSignOutAt)
	long := strings.Repeat("a", 513)
	for name, body := range map[string]string{
		"no body":      "",
		"no token":     `{"value":"v"}`,
		"no value":     `{"token":"t"}`,
		"a long token": `{"token":"` + long + `","value":"v"}`,
		"a long value": `{"token":"t","value":"` + long[:129] + `"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, "/auth/chat-sign-out/spend", body).Code, name)
	}
}

func TestBeginChatSignOut_AnswersAnAccountBeingDeleted(t *testing.T) {
	f, cookie := signOutFixture(t, chatSignOutAt)
	f.sessions.closing = func(grn.GRN) bool { return true }
	rec := f.do(t, http.MethodPost, "/auth/chat-sign-out", "", cookie)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
