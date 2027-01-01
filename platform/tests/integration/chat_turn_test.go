package integration_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// placeClusterBot places a live bot declaration named id on a cluster
// the organization of w registered, and answers its GRN.
func placeClusterBot(t *testing.T, w registrationWorld, id string) grn.GRN {
	t.Helper()
	return declareClusterBot(t, w, instancesOf(t, w.pool, installConnector(t, w), 1)[0], id)
}

// installConnector installs the connector in the organization of w,
// whose instances are its clusters.
func installConnector(t *testing.T, w registrationWorld) *app.Installation {
	t.Helper()
	ctx := context.Background()
	apps := apppg.New(w.pool)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	installation, err := app.NewInstallation(w.org, connector, scopedGRN(w.org.Identifier, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	return installed
}

// declareClusterBot writes a live bot declaration named id on the cluster
// instance, and answers its GRN.
func declareClusterBot(t *testing.T, w registrationWorld, instance grn.GRN, id string) grn.GRN {
	t.Helper()
	ctx := context.Background()
	slug := w.org.Identifier
	_, err := w.pool.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
		VALUES ($1, $2, 1, 'Bot', $3, $1, '{}'::jsonb, 1, false, now(), now())`, id, instance.String(), "org-"+slug)
	require.NoError(t, err)
	g, err := grn.Parse("grn:" + slug + "/iam/bot/" + id)
	require.NoError(t, err)
	return g
}

// admitAll admits every turn's sender.
func admitAll(context.Context, chat.Turn) (bool, error) { return true, nil }

// conversation is what the person and the bot said to each other in
// w's organization, oldest first.
func conversation(t *testing.T, w registrationWorld, store *chatpg.Store, person, bot string) []chat.Message {
	t.Helper()
	page, err := store.Messages(context.Background(), w.org, person, bot, false, chatPageAt(t, nil))
	require.NoError(t, err)
	return page.Messages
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
// person's words until it is answered, and the bot's reply is its
// message in the conversation, answering the person's, once however
// often it is sent, and no turn of any bot.
func TestChatTurns_APersonsMessageToAClusterBotIsOneTurnAndItsReplyReturnsToTheConversation(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatturns")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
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

	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	assert.Equal(t, ada, turn.Sender)
	assert.Equal(t, asked.ID, turn.Message)
	assert.Equal(t, "ping", turn.Body)
	assert.Equal(t, 1, turn.Attempt)

	_, err = chat.PollTurn(ctx, store, grnOf("bot", "decl-other"), "key-1", "", 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a bot is handed no other bot's turn")

	reply, created, err := store.ReplyTurn(ctx, bot, turn.ID, "", chat.Answer{Body: "pong"})
	require.NoError(t, err)
	assert.True(t, created)
	again, created, err := store.ReplyTurn(ctx, bot, turn.ID, "", chat.Answer{Body: "pong"})
	require.NoError(t, err)
	assert.False(t, created, "a turn keeps one answer")
	assert.Equal(t, reply.ID, again.ID)
	_, _, err = store.ReplyTurn(ctx, grnOf("bot", "decl-other"), turn.ID, "", chat.Answer{Body: "pong"})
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

	// A bot that stops after its answer polls no more, and its next
	// process holds no cursor.
	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn that has its answer is not handed out again")
	_, err = chat.PollTurn(ctx, store, bot, "key-1", turn.Cursor, 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "the cursor of an answered turn is not refused")
	assert.NoError(t, store.CompleteTurn(ctx, bot, turn.Cursor), "a turn acknowledged before is not refused")
}

// TestChatTurns_AnAnswerKeepsWhatItsTaskFailedFor holds garam ADR-0491
// against the schema: the reason a bot names with its answer is read back
// with the message, in the conversation and in the list of them, and no
// other message has one.
func TestChatTurns_AnAnswerKeepsWhatItsTaskFailedFor(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatfailure")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatfailure-a")
	ada := w.owner.String()
	ask := func(body string) chat.Turn {
		t.Helper()
		_, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: body})
		require.NoError(t, err)
		turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", 0, time.Millisecond, admitAll)
		require.NoError(t, err)
		return turn
	}
	said := func() []chat.Message {
		t.Helper()
		page, err := store.Messages(ctx, w.org, ada, bot.String(), false, chatPageAt(t, nil))
		require.NoError(t, err)
		return page.Messages
	}
	listed := func() chat.Message {
		t.Helper()
		page, err := store.Conversations(ctx, w.org, ada, firstChatPage)
		require.NoError(t, err)
		require.Len(t, page.Conversations, 1)
		return *page.Conversations[0].Last
	}

	failure := &chat.Failure{Reason: "balanceEmpty", Alone: true}
	_, _, err := store.ReplyTurn(ctx, bot, ask("report").ID, "", chat.Answer{Body: "I could not do this.", Failure: failure})
	require.NoError(t, err)
	assert.Equal(t, failure, listed().Failure)
	_, _, err = store.ReplyTurn(ctx, bot, ask("again").ID, "", chat.Answer{Body: "done"})
	require.NoError(t, err)

	got := said()
	require.Len(t, got, 4)
	assert.Nil(t, got[0].Failure, "the person's message")
	assert.Equal(t, failure, got[1].Failure)
	assert.Nil(t, got[3].Failure, "an answer of a task that did not fail")
	assert.Nil(t, listed().Failure)
}

// TestChatTurns_AReplyQuotesWhatItRepliesToUnlessItSaysTheSameWords holds
// garam ADR-0418: a page carries the message each reply names, cut to its
// first 200 characters, and a turn carries it whole, except where the
// reply only says it again.
func TestChatTurns_AReplyQuotesWhatItRepliesToUnlessItSaysTheSameWords(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatquotes")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatquotes-pong")
	ada := w.owner.String()
	long := strings.Repeat("가", 201)

	asked, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: long})
	require.NoError(t, err)
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "why?", RepliedTo: asked.ID})
	require.NoError(t, err)
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: long, RepliedTo: asked.ID})
	require.NoError(t, err)

	said := conversation(t, w, store, ada, bot.String())
	require.Len(t, said, 3)
	why := said[1]
	resent, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "why?", RepliedTo: why.ID})
	require.NoError(t, err)
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "why?", RepliedTo: resent.ID})
	require.NoError(t, err)
	said = conversation(t, w, store, ada, bot.String())
	require.Len(t, said, 5)
	cut := strings.Repeat("가", 200)
	assert.Nil(t, said[0].Quoted, "a message that replies to none quotes none")
	assert.Equal(t, &chat.Quote{Sender: ada, Body: cut}, said[1].Quoted)
	assert.Equal(t, &chat.Quote{Sender: ada, Body: cut, Again: true}, said[2].Quoted)
	followed := &chat.Quote{Sender: ada, Body: "why?", Again: true, Quoted: &chat.Said{Sender: ada, Body: cut}}
	assert.Equal(t, followed, said[3].Quoted, "a message said again carries what it quoted")
	assert.Equal(t, followed, said[4].Quoted, "through every earlier time it was said")

	var quotes []*chat.Quote
	cursor := ""
	for range said {
		turn, err := chat.PollTurn(ctx, store, bot, "key-1", cursor, time.Second, 10*time.Millisecond, admitAll)
		require.NoError(t, err)
		quotes, cursor = append(quotes, turn.Quoted), turn.Cursor
	}
	first := &chat.Quote{Sender: ada, Body: long}
	assert.Equal(t, []*chat.Quote{nil, first, nil, first, first}, quotes)
}

// TestChatTurns_ATurnNotAcknowledgedIsHandedOutAgainAndAStaleCursorIsRefused
// holds the mailbox's delivery for a turn: the next poll of the same
// key hands out again what it was handed, which makes the earlier
// cursor stale, and a turn is handed out at most chat.TurnAttempts
// times.
func TestChatTurns_ATurnNotAcknowledgedIsHandedOutAgainAndAStaleCursorIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatagain")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatagain-pong")
	_, err := store.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: bot.String(), Body: "ping"})
	require.NoError(t, err)

	first, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	second, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, 2, second.Attempt)

	_, err = chat.PollTurn(ctx, store, bot, "key-1", first.Cursor, 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrStaleTurn)

	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn that spent its attempts is not handed out again")
}

// TestChatTurns_ATurnLeftUnansweredIsAnsweredWithANotice holds that no
// person's message is lost without a word: a turn acknowledged with no
// answer, and one that spent its attempts, are each answered once in
// the conversation, in the bot's name and replying to the message.
func TestChatTurns_ATurnLeftUnansweredIsAnsweredWithANotice(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatnotice")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatnotice-pong")
	ada := w.owner.String()

	acked, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "first"})
	require.NoError(t, err)
	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	require.NoError(t, store.CompleteTurn(ctx, bot, turn.Cursor))
	require.NoError(t, store.CompleteTurn(ctx, bot, turn.Cursor), "acknowledged again")
	said := conversation(t, w, store, ada, bot.String())
	require.Len(t, said, 2, "one notice however often the turn is acknowledged")
	assert.Equal(t, chat.NoticeUnanswered, said[1].Body)
	assert.Equal(t, bot.String(), said[1].Sender)
	assert.Equal(t, acked.ID, said[1].RepliedTo)
	_, sent, err := store.ReplyTurn(ctx, bot, turn.ID, "", chat.Answer{Body: "late"})
	require.NoError(t, err)
	assert.True(t, sent, "an answer after the notice is kept")
	_, sent, err = store.ReplyTurn(ctx, bot, turn.ID, "", chat.Answer{Body: "later"})
	require.NoError(t, err)
	assert.False(t, sent, "the bot's answer, once kept, is the turn's one answer")
	said = conversation(t, w, store, ada, bot.String())
	require.Len(t, said, 3)
	assert.Equal(t, "late", said[2].Body, "the bot's late answer follows the notice")
	assert.Equal(t, acked.ID, said[2].RepliedTo)

	spent, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "second"})
	require.NoError(t, err)
	for range chat.TurnAttempts {
		_, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
		require.NoError(t, err)
	}
	_, err = w.pool.Exec(ctx, `UPDATE bot_chat_turns SET claim_expires_at = now() WHERE bot_grn = $1`, bot.String())
	require.NoError(t, err)
	_, err = chat.PollTurn(ctx, store, bot, "key-2", "", 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn)
	said = conversation(t, w, store, ada, bot.String())
	require.Len(t, said, 5)
	assert.Equal(t, chat.NoticeUnanswered, said[4].Body)
	assert.Equal(t, spent.ID, said[4].RepliedTo, "a turn that spent its attempts is answered too")
}

// TestChatTurns_ARefusedSenderIsToldAndTheBotIsGivenTheNextTurn holds
// the recheck at delivery: a turn admit refuses is answered with
// NoticeNotAllowed and not handed out, and the poll hands out the next.
func TestChatTurns_ARefusedSenderIsToldAndTheBotIsGivenTheNextTurn(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatrefuse")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatrefuse-pong")
	ada, bob := w.owner.String(), w.sender.String()
	_, err := store.Post(ctx, w.org, bob, false, chat.Draft{To: bot.String(), Body: "from bob"})
	require.NoError(t, err)
	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "from ada"})
	require.NoError(t, err)

	onlyAda := func(_ context.Context, t chat.Turn) (bool, error) { return t.Sender == ada, nil }
	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, onlyAda)
	require.NoError(t, err)
	assert.Equal(t, "from ada", turn.Body)
	said := conversation(t, w, store, bob, bot.String())
	require.Len(t, said, 2)
	assert.Equal(t, chat.NoticeNotAllowed, said[1].Body)
}

// TestChatTurns_TurnsAreHandedOutInTheOrderTheirMessagesCommitted holds
// that the order is the chat's, not the rows' creation time.
func TestChatTurns_TurnsAreHandedOutInTheOrderTheirMessagesCommitted(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatorder")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatorder-pong")
	ada := w.owner.String()
	for _, body := range []string{"one", "two"} {
		_, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: body})
		require.NoError(t, err)
	}
	// A creation time that says otherwise is not what orders them.
	_, err := w.pool.Exec(ctx, `UPDATE bot_chat_turns SET created_at = now() - interval '1 hour'
		WHERE message_id = (SELECT id FROM org_messages WHERE body = 'two' AND org_grn = $1)`, w.org.String())
	require.NoError(t, err)
	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	assert.Equal(t, "one", turn.Body)
}

// TestChatTurns_NoTurnCrossesOrganizationsOrReachesABotWhoseDeclarationWent
// holds that a message naming another organization's bot is no turn,
// that a turn not yet handed out takes no reply, and that a bot whose
// declaration was tombstoned is handed nothing.
func TestChatTurns_NoTurnCrossesOrganizationsOrReachesABotWhoseDeclarationWent(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatcross")
	other := w
	other.org = grnOf("org", "chatcrossother")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other.org, "chatcrossother")))
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatcross-pong")
	theirs := placeClusterBot(t, other, "decl-chatcrossother-pong")
	ada := w.owner.String()

	_, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: theirs.String(), Body: "across"})
	require.NoError(t, err)
	assert.Equal(t, 0, turnCount(t, w), "another organization's bot is no cluster bot of this one")
	assert.Equal(t, 0, turnCount(t, other))

	_, err = store.Post(ctx, w.org, ada, false, chat.Draft{To: bot.String(), Body: "ping"})
	require.NoError(t, err)
	var id string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT id::text FROM bot_chat_turns WHERE bot_grn = $1`, bot.String()).Scan(&id))
	_, _, err = store.ReplyTurn(ctx, bot, id, "", chat.Answer{Body: "pong"})
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn not handed out takes no reply")

	_, err = w.pool.Exec(ctx, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, bot.Identifier)
	require.NoError(t, err)
	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", 0, time.Millisecond, admitAll)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a bot whose declaration went is handed nothing")
}

// TestChatTurns_ATurnOfABotWhoseDeclarationOrClusterWentIsEndedWithANotice
// holds ADR-0364's sweep: a bot whose declaration was tombstoned, or
// whose cluster was removed, polls no more, and its open turn is still
// answered with a notice, while the turn of a bot still declared is
// left to its poll.
func TestChatTurns_ATurnOfABotWhoseDeclarationOrClusterWentIsEndedWithANotice(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatorphan")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	clusters := instancesOf(t, w.pool, installConnector(t, w), 2)
	tombstoned := declareClusterBot(t, w, clusters[0], "decl-chatorphan-gone")
	placed := declareClusterBot(t, w, clusters[0], "decl-chatorphan-placed")
	unplaced := declareClusterBot(t, w, clusters[1], "decl-chatorphan-unplaced")
	ada := w.owner.String()
	asked := map[grn.GRN]chat.Message{}
	for _, b := range []grn.GRN{tombstoned, unplaced, placed} {
		m, err := store.Post(ctx, w.org, ada, false, chat.Draft{To: b.String(), Body: "ping"})
		require.NoError(t, err)
		asked[b] = m
	}
	require.Equal(t, 3, turnCount(t, w))

	_, err := w.pool.Exec(ctx, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, tombstoned.Identifier)
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `DELETE FROM instances WHERE grn = $1`, clusters[1].String())
	require.NoError(t, err)
	var gone int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn WHERE d.id = $1`, unplaced.Identifier).Scan(&gone))
	require.Zero(t, gone, "the cluster of the unplaced bot is gone")

	require.NoError(t, store.EndOrphanedTurns(ctx))
	for _, b := range []grn.GRN{tombstoned, unplaced} {
		said := conversation(t, w, store, ada, b.String())
		require.Len(t, said, 2, b.String())
		assert.Equal(t, chat.NoticeUnanswered, said[1].Body, b.String())
		assert.Equal(t, b.String(), said[1].Sender)
		assert.Equal(t, asked[b].ID, said[1].RepliedTo)
	}
	require.NoError(t, store.EndOrphanedTurns(ctx))
	assert.Len(t, conversation(t, w, store, ada, tombstoned.String()), 2, "a turn ended once is answered once")

	assert.Len(t, conversation(t, w, store, ada, placed.String()), 1, "a still declared bot's turn is not ended")
	turn, err := chat.PollTurn(ctx, store, placed, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	assert.Equal(t, asked[placed].ID, turn.Message)
}

// TestChatTurns_ATurnWhoseSenderCouldNotBeCheckedIsGivenBackWithItsAttempt
// holds that a failed decision costs the turn nothing: the poll fails,
// and the next hands the same turn out as its first attempt.
func TestChatTurns_ATurnWhoseSenderCouldNotBeCheckedIsGivenBackWithItsAttempt(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatunclaim")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	bot := placeClusterBot(t, w, "decl-chatunclaim-pong")
	asked, err := store.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: bot.String(), Body: "ping"})
	require.NoError(t, err)

	undecided := errors.New("policy service unreachable")
	failing := func(context.Context, chat.Turn) (bool, error) { return false, undecided }
	_, err = chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, failing)
	require.ErrorIs(t, err, undecided)

	turn, err := chat.PollTurn(ctx, store, bot, "key-1", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	assert.Equal(t, asked.ID, turn.Message)
	assert.Equal(t, 1, turn.Attempt, "the failed decision spent no attempt")
}

func TestChatTurns_APersonAndABotHaveOneNamedConversationThatNoOtherShares(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "chatcontexts")
	store := chatpg.New(w.pool, keySpace(t, w.pool))
	instance := instancesOf(t, w.pool, installConnector(t, w), 1)[0]
	bot := declareClusterBot(t, w, instance, "decl-chatcontexts-one")
	other := declareClusterBot(t, w, instance, "decl-chatcontexts-two")
	ada, ben := w.owner.String(), grnOf("user", "chatcontexts-ben").String()
	cursors := map[string]string{}
	ask := func(from string, to grn.GRN, answer bool) chat.Turn {
		t.Helper()
		_, err := store.Post(ctx, w.org, from, false, chat.Draft{To: to.String(), Body: "for " + ada})
		require.NoError(t, err)
		turn, err := chat.PollTurn(ctx, store, to, "key-1", cursors[to.String()], time.Second, 10*time.Millisecond, admitAll)
		require.NoError(t, err)
		cursors[to.String()] = turn.Cursor
		if answer {
			_, _, err = store.ReplyTurn(ctx, to, turn.ID, "", chat.Answer{Body: "pong"})
			require.NoError(t, err)
		}
		return turn
	}

	unanswered := ask(ada, bot, false)
	first, second := ask(ada, bot, true), ask(ada, bot, true)
	bens, elsewhere := ask(ben, bot, true), ask(ada, other, true)

	assert.NotEmpty(t, first.Context)
	assert.Equal(t, unanswered.Context, first.Context)
	assert.Equal(t, first.Context, second.Context)
	assert.False(t, first.Continued, "garam's notice is no answer of the bot's")
	assert.True(t, second.Continued)
	assert.NotEqual(t, first.Context, bens.Context, "another person's chat with the bot is another conversation")
	assert.False(t, bens.Continued)
	assert.NotEqual(t, first.Context, elsewhere.Context, "and so is theirs with another bot")
	assert.False(t, elsewhere.Continued)

	_, err := w.pool.Exec(ctx, `DELETE FROM bot_chat_contexts WHERE bot_grn = $1 AND person_grn = $2`, bot.String(), ada)
	require.NoError(t, err)
	assert.NotEqual(t, first.Context, ask(ada, bot, true).Context, "a deleted chat's name is not given again")
}
