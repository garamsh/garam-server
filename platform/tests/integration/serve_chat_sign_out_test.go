//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// What `serve api` answers a sign-out with is at the origin of the chat
// client it was given.
func TestServeAPI_SendsASignOutToTheChatItWasGiven(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	site, _ := signIn(t, ctx, sessions, userpg.New(p), "served-chat")
	openChat(t, sessions, authnpg.NewAuthorizationCodeStore(p), site, "served chat session")
	t.Setenv("GARAM_IDENTITY_CLIENTS",
		`[{"id":"chat","kind":"chat","redirectUris":["https://chat.garam.test/auth/callback"]}]`)
	addr, _ := serveAPIOver(t, os.Getenv("GARAM_TEST_DATABASE_URL"))

	var answered apigen.ChatSignOut
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/auth/chat-sign-out", nil)
		if !assert.NoError(c, err) {
			return
		}
		req.Header.Set("Authorization", "Bearer "+site)
		resp, err := http.DefaultClient.Do(req)
		if !assert.NoError(c, err) {
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if assert.Equal(c, http.StatusOK, resp.StatusCode) {
			assert.NoError(c, json.NewDecoder(resp.Body).Decode(&answered))
		}
	}, 10*time.Second, 20*time.Millisecond)
	assert.True(t, strings.HasPrefix(answered.Address, "https://chat.garam.test/auth/sign-out?value="),
		answered.Address)
}
