package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// placeClusterBot places a live bot declaration named id on a cluster
// the organization of w registered, and answers its GRN.
func placeClusterBot(t *testing.T, w registrationWorld, id string) grn.GRN {
	t.Helper()
	ctx := context.Background()
	slug := w.org.Identifier
	apps := apppg.New(w.pool)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	installation, err := app.NewInstallation(w.org, connector, scopedGRN(slug, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	instance := instancesOf(t, w.pool, installed, 1)[0]
	_, err = w.pool.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES ($1, $2, 1, 'Bot', $3, $1, '{}'::jsonb, 1, false, now(), now())`, id, instance.String(), "org-"+slug)
	require.NoError(t, err)
	g, err := grn.Parse("grn:" + slug + "/iam/bot/" + id)
	require.NoError(t, err)
	return g
}

// turnCount is how many chat turns w's organization holds.
func turnCount(t *testing.T, w registrationWorld) int {
	t.Helper()
	var n int
	require.NoError(t, w.pool.QueryRow(context.Background(), `SELECT count(*) FROM bot_chat_turns WHERE org_grn = $1`, w.org.String()).Scan(&n))
	return n
}

// TestChatTurns_APersonsMessageToAClusterBotIsOneTurnAndItsReplyReturnsToTheConversation
// holds ADR-0360 against the schema: a person's message to a bot
// placed on a cluster is one turn of that bot, handed out with the
// person's words and acknowledged by the next poll's cursor, and the
// bot's reply is its message in the conversation, answering the
// person's, once however often it is sent, and no turn of any bot.
func TestChatTurns_APersonsMessageToAClusterBotIsOneTurnAndItsReplyReturnsToTheConversation(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatturns")
	store := chatpg.New(w.pool)
	bot := placeClusterBot(t, w, "decl-chatturns-pong")
	ada := w.owner.String()
	registered := grnOf("bot", "reviewer").String()
	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, registered, w.org.String(), ada)
	require.NoError(t, err)

	asked, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "ping"})
	require.NoError(t, err)
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: registered, Body: "not a cluster bot"})
	require.NoError(t, err)
	assert.Equal(t, 1, turnCount(t, w), "only the message to the bot placed on a cluster is a turn")

	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond)
	require.NoError(t, err)
	assert.Equal(t, ada, turn.Sender)
	assert.Equal(t, asked.ID, turn.Message)
	assert.Equal(t, "ping", turn.Body)
	assert.Equal(t, 1, turn.Attempt)

	_, err = chat.PollTurn(ctx, store, grnOf("bot", "decl-other"), "key-1", "", 0, time.Millisecond)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a bot is handed no other bot's turn")

	reply, created, err := store.ReplyTurn(ctx, bot, turn.ID, "pong")
	require.NoError(t, err)
	assert.True(t, created)
	again, created, err := store.ReplyTurn(ctx, bot, turn.ID, "pong")
	require.NoError(t, err)
	assert.False(t, created, "a turn keeps one answer")
	assert.Equal(t, reply.ID, again.ID)
	_, _, err = store.ReplyTurn(ctx, grnOf("bot", "decl-other"), turn.ID, "pong")
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a bot answers no other bot's turn")

	page, err := store.Messages(ctx, w.org, ada, bot.String(), false, chatPageAt(t, nil))
	require.NoError(t, err)
	require.Len(t, page.Messages, 2)
	answer := page.Messages[1]
	assert.Equal(t, bot.String(), answer.Sender)
	assert.Equal(t, ada, answer.Recipient)
	assert.Equal(t, "pong", answer.Body)
	assert.Equal(t, asked.ID, answer.RepliedTo, "the answer replies to the person's message")
	assert.Equal(t, 1, turnCount(t, w), "the bot's answer is no turn, so it never comes back to the bot")

	_, err = chat.PollTurn(ctx, store, bot, "key-1", turn.Cursor, 0, time.Millisecond)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "the cursor acknowledged the turn")
	assert.NoError(t, store.CompleteTurn(ctx, bot, turn.Cursor), "a turn acknowledged before is not refused")
}

// TestChatTurns_ATurnNotAcknowledgedIsHandedOutAgainAndAStaleCursorIsRefused
// holds the mailbox's delivery for a turn: the next poll of the same
// key hands out again what it was handed, which makes the earlier
// cursor stale, and a turn is handed out at most chat.TurnAttempts
// times.
func TestChatTurns_ATurnNotAcknowledgedIsHandedOutAgainAndAStaleCursorIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatagain")
	store := chatpg.New(w.pool)
	bot := placeClusterBot(t, w, "decl-chatagain-pong")
	_, err := store.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: bot.String(), Body: "ping"})
	require.NoError(t, err)

	first, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond)
	require.NoError(t, err)
	second, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, 2, second.Attempt)

	_, err = chat.PollTurn(ctx, store, bot, "key-1", first.Cursor, 0, time.Millisecond)
	assert.ErrorIs(t, err, chat.ErrStaleTurn)

	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond)
	require.NoError(t, err)
	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", 0, time.Millisecond)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn that spent its attempts is not handed out again")
}
