//go:build integration

package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// ADR-0460 decision 6: a value is made beside each chat session of the
// sign-in, is spent once by that session's token after the sign-in
// ended, and lapses.
func TestChatSignOut_IsSpentOnceByTheSessionItWasMadeFor(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	users := userpg.New(p)
	site, _ := signIn(t, ctx, sessions, users, "ada")
	other, _ := signIn(t, ctx, sessions, users, "bob")

	made, err := sessions.MakeChatSignOut(ctx, site, "before")
	require.NoError(t, err)
	assert.False(t, made, "the sign-in has no chat")

	console := openWebClient(t, ctx, codes, site)
	for token, parent := range map[string]string{"ada's chat": site, "bob's chat": other} {
		spent, err := sessions.Get(ctx, parent)
		require.NoError(t, err)
		_, err = codes.OpenOfSignIn(ctx, spent.ID, token, authn.SessionChat)
		require.NoError(t, err)
	}
	// Asked for on the console, which is one more session of the sign-in.
	made, err = sessions.MakeChatSignOut(ctx, console, "the value")
	require.NoError(t, err)
	require.True(t, made)
	made, err = sessions.MakeChatSignOut(ctx, console, "a lapsing one")
	require.NoError(t, err)
	require.True(t, made)
	made, err = sessions.MakeChatSignOut(ctx, "ada's chat", "asked by the chat")
	require.NoError(t, err)
	assert.False(t, made, "a browser's session alone asks")
	require.NoError(t, sessions.Delete(ctx, console))

	refused := func(token, value, why string) {
		assert.ErrorIs(t, sessions.SpendChatSignOut(ctx, token, value), authn.ErrChatSignOutNotLive, why)
	}
	refused("bob's chat", "the value", "another person's")
	refused(site, "the value", "not a chat's")
	refused("ada's chat", "no such value", "unknown")
	require.NoError(t, sessions.SpendChatSignOut(ctx, "ada's chat", "the value"))
	refused("ada's chat", "the value", "spent")

	execSQL(t, p, `UPDATE chat_sign_outs SET expires_at = now() - interval '1 second'`)
	refused("ada's chat", "a lapsing one", "lapsed")
	_, err = sessions.MakeChatSignOut(ctx, other, "bob's value")
	require.NoError(t, err)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM chat_sign_outs`), "the lapsed rows are gone")
}
