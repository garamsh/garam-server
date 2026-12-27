//go:build integration

package integration_test

import (
	"context"
	"fmt"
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

// openChat opens a chat session, named token, from parent's sign-in.
func openChat(t *testing.T, sessions *authnpg.SessionStore, codes *authnpg.AuthorizationCodeStore,
	parent, token string) {
	t.Helper()
	from, err := sessions.Get(t.Context(), parent)
	require.NoError(t, err)
	_, err = codes.OpenOfSignIn(t.Context(), from.SignIn, token, authn.SessionChat)
	require.NoError(t, err)
}

// One value is for every chat session of the sign-in, each spending its
// own, and a session has a bounded number of values live.
func TestChatSignOut_IsOneValueForEachChatAndBounded(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	site, _ := signIn(t, ctx, sessions, userpg.New(p), "two-chats")
	openChat(t, sessions, codes, site, "the first chat")
	openChat(t, sessions, codes, site, "the second chat")

	made, err := sessions.MakeChatSignOut(ctx, site, "shared")
	require.NoError(t, err)
	require.True(t, made)
	require.NoError(t, sessions.SpendChatSignOut(ctx, "the first chat", "shared"))
	require.NoError(t, sessions.SpendChatSignOut(ctx, "the second chat", "shared"))

	for i := range authn.ChatSignOutsPerSession {
		made, err = sessions.MakeChatSignOut(ctx, site, fmt.Sprintf("value %d", i))
		require.NoError(t, err)
		require.True(t, made, i)
	}
	made, err = sessions.MakeChatSignOut(ctx, site, "one too many")
	require.NoError(t, err)
	assert.False(t, made)
	execSQL(t, p, `UPDATE chat_sign_outs SET expires_at = now() - interval '1 second'`)
	made, err = sessions.MakeChatSignOut(ctx, site, "after they lapsed")
	require.NoError(t, err)
	assert.True(t, made)
}

// Asked for at once, no more values are made than the bound.
func TestChatSignOut_IsBoundedForThoseAskingAtOnce(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	site, _ := signIn(t, ctx, sessions, userpg.New(p), "asking-at-once")
	openChat(t, sessions, codes, site, "asked about")
	for i := range authn.ChatSignOutsPerSession - 1 {
		_, err := sessions.MakeChatSignOut(ctx, site, fmt.Sprintf("earlier %d", i))
		require.NoError(t, err)
	}

	// Each insert is held after it has counted, until the test lets go.
	_, err := p.Exec(ctx, `CREATE FUNCTION hold_chat_sign_out() RETURNS trigger LANGUAGE plpgsql
		AS 'BEGIN PERFORM pg_advisory_xact_lock_shared(460); RETURN NEW; END';
		CREATE TRIGGER hold BEFORE INSERT ON chat_sign_outs
		FOR EACH ROW EXECUTE FUNCTION hold_chat_sign_out()`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := p.Exec(context.Background(), `DROP FUNCTION hold_chat_sign_out CASCADE`)
		assert.NoError(t, err)
	})
	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(460)`)
	require.NoError(t, err)
	made := make(chan bool, 2)
	for i := range 2 {
		go func() {
			one, err := sessions.MakeChatSignOut(context.Background(), site, fmt.Sprintf("at once %d", i))
			assert.NoError(t, err)
			made <- one
		}()
	}
	waitingOnLock(t, p, 2)
	require.NoError(t, tx.Rollback(ctx))
	first, second := <-made, <-made
	assert.NotEqual(t, first, second, "one of them")
}

// Of two spending a value at once, one does.
func TestChatSignOut_IsSpentByOneOfTwoAtOnce(t *testing.T) {
	ctx := t.Context()
	p := pool(t)
	sessions := authnpg.NewSessionStore(p)
	codes := authnpg.NewAuthorizationCodeStore(p)
	site, _ := signIn(t, ctx, sessions, userpg.New(p), "spending-at-once")
	openChat(t, sessions, codes, site, "spending")
	_, err := sessions.MakeChatSignOut(ctx, site, "once")
	require.NoError(t, err)

	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(ctx, `SELECT 1 FROM chat_sign_outs FOR UPDATE`)
	require.NoError(t, err)
	spent := make(chan error, 2)
	for range 2 {
		go func() { spent <- sessions.SpendChatSignOut(context.Background(), "spending", "once") }()
	}
	waitingOnLock(t, p, 2)
	require.NoError(t, tx.Rollback(ctx))
	first, second := <-spent, <-spent
	if first != nil {
		first, second = second, first
	}
	assert.NoError(t, first)
	assert.ErrorIs(t, second, authn.ErrChatSignOutNotLive)
}
