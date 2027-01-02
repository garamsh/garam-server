package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/chat/postgres/db"
)

// asks posts body to the bot as who.
func (w dueWorld) asks(who, body string) {
	w.t.Helper()
	_, err := w.chats().Post(w.t.Context(), w.org, who, false, chat.Draft{To: w.bot.String(), Body: body})
	require.NoError(w.t, err)
}

// handed is the turn the bot is handed next, cursor acknowledging.
func (w dueWorld) handed(cursor string) chat.Turn {
	w.t.Helper()
	got, ok := w.polled(cursor)
	require.True(w.t, ok)
	return got
}

// answers has the bot answer turn with body.
func (w dueWorld) answers(turn chat.Turn, body string) {
	w.t.Helper()
	_, _, err := w.chats().ReplyTurn(w.t.Context(), w.bot, turn.ID, turn.Cursor, chat.Answer{Body: body})
	require.NoError(w.t, err)
}

func (w dueWorld) earlier(turn chat.Turn) chat.Earlier {
	w.t.Helper()
	got, err := w.chats().Earlier(w.t.Context(), w.bot, turn.ID, turn.Cursor)
	require.NoError(w.t, err)
	return got
}

func (w dueWorld) marked(run string) bool {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND outside`, run) == 1
}

func TestChatEarlier_IsThatPersonsConversationBeforeTheTurn(t *testing.T) {
	w := newDueWorld(t, "earlier", botrun.Limits{})
	w.asks(w.ada.ID, "somebody else's words")
	other := w.handed("")
	w.answers(other, "the answer to somebody else")
	w.asks(w.maker.String(), "the first question")
	first := w.handed(other.Cursor)
	assert.Empty(t, w.earlier(first).Text, "nothing was said before it")
	w.asks(w.maker.String(), "the second question")
	w.answers(first, "the first answer")

	second := w.handed(first.Cursor)
	w.asks(w.maker.String(), "a question after it")
	var waiting string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id::text FROM bot_chat_turns
		WHERE bot_grn = $1 AND attempts = 0`, w.bot.String()).Scan(&waiting))
	got := w.earlier(second)
	assert.False(t, got.Truncated)
	assert.Regexp(t, `^\[[0-9TZ:+-]+\] `+w.maker.String()+`\nthe first question\n\n`+
		`\[[0-9TZ:+-]+\] `+w.bot.String()+`\nthe first answer$`, got.Text,
		"an answer written after the turn's message is before the turn")
	assert.False(t, w.marked(second.Run))

	_, err := w.chats().Earlier(t.Context(), w.bot, second.ID, first.Cursor)
	assert.ErrorIs(t, err, chat.ErrStaleTurn)
	_, err = w.chats().Earlier(t.Context(), grnOf("bot", "earlier-other"), second.ID, second.Cursor)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn of another bot")
	_, err = w.chats().Earlier(t.Context(), w.bot, first.ID, first.Cursor)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn that was answered")
	_, err = w.chats().Earlier(t.Context(), w.bot, waiting, second.Cursor)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "a turn the bot was never handed")
}

func TestChatEarlier_HoldsNoDeletedChatAndNoDeletedMessage(t *testing.T) {
	w := newDueWorld(t, "earliergone", botrun.Limits{})
	w.asks(w.maker.String(), "in the deleted chat")
	gone := w.handed("")
	w.answers(gone, "answered in the deleted chat")
	require.NoError(t, w.chats().Delete(t.Context(), w.org, w.maker.String(), w.bot.String()))
	w.asks(w.maker.String(), "a message that is deleted")
	first := w.handed("")
	w.answers(first, "an answer that stays")
	execSQL(t, w.pool, `DELETE FROM org_messages WHERE id = $1`, first.Message)
	w.asks(w.maker.String(), "now")

	got := w.earlier(w.handed(""))
	assert.Contains(t, got.Text, "an answer that stays")
	assert.NotContains(t, got.Text, "deleted")
}

func TestChatEarlier_ReadingMarkedWordsMarksTheRun(t *testing.T) {
	w := newDueWorld(t, "earliermark", botrun.Limits{})
	w.asks(w.maker.String(), "read the mail")
	first := w.handed("")
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, first.Run)
	w.answers(first, "what the mail said")
	w.asks(w.maker.String(), "and now")

	second := w.handed(first.Cursor)
	require.False(t, w.marked(second.Run), "until it reads")
	assert.Contains(t, w.earlier(second).Text, "what the mail said")
	assert.True(t, w.marked(second.Run))

	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = 'stopped' WHERE id = $1`, second.Run)
	got, err := w.chats().Earlier(t.Context(), w.bot, second.ID, second.Cursor)
	assert.ErrorIs(t, err, chat.ErrNoTurn, "no run takes the mark")
	assert.Empty(t, got.Text)
}

// A mark is never lowered: words whose run is not known are read as
// outside ones.
func TestChatEarlier_WordsWithNoRunKnownMarkTheRun(t *testing.T) {
	for name, forget := range map[string]func(w dueWorld, first chat.Turn){
		"the run was removed": func(w dueWorld, first chat.Turn) {
			execSQL(w.t, w.pool, `DELETE FROM bot_runs WHERE id = $1`, first.Run)
		},
		"the person's message was deleted": func(w dueWorld, first chat.Turn) {
			execSQL(w.t, w.pool, `DELETE FROM org_messages WHERE id = $1`, first.Message)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDueWorld(t, "earlierunknown", botrun.Limits{})
			w.asks(w.maker.String(), "read the mail")
			first := w.handed("")
			execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, first.Run)
			w.answers(first, "what the mail said")
			forget(w, first)
			w.asks(w.maker.String(), "and now")

			second := w.handed("")
			assert.Contains(t, w.earlier(second).Text, "what the mail said")
			assert.True(t, w.marked(second.Run))
		})
	}
}

func TestChatEarlier_AnAutomationReadsItsMakersChatAndNoOtherKindReads(t *testing.T) {
	w := newWaitWorld(t, "earlierdue", botrun.Limits{})
	w.asks(w.maker.String(), "what the maker said")
	asked := w.handed("")
	w.wait(asked.Run, "")
	w.answers(asked, "what the bot said")
	w.due("Read the news", 0)
	w.look()
	turn := w.handed(asked.Cursor)
	require.Equal(t, chat.KindAutomationTurn, turn.Kind)
	got := w.earlier(turn)
	assert.Contains(t, got.Text, "what the bot said")
	assert.NotContains(t, got.Text, "Read the news", "the turn's own message is not before it")

	w.over()
	waited, ok := w.next("")
	require.True(t, ok)
	require.Equal(t, chat.KindWait, waited.Kind)
	_, err := w.chats().Earlier(t.Context(), w.bot, waited.ID, waited.Cursor)
	assert.ErrorIs(t, err, chat.ErrNoTurn)
}

func TestChatEarlier_HoldsNoNoticeOfGarams(t *testing.T) {
	w := newDueWorld(t, "earliernotice", botrun.Limits{})
	w.asks(w.maker.String(), "a question nobody answered")
	first := w.handed("")
	w.answers(first, "an answer by nobody")
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET reply_is_notice = true WHERE id = $1`, first.ID)
	w.asks(w.maker.String(), "again")

	got := w.earlier(w.handed(first.Cursor)).Text
	assert.Contains(t, got, "a question nobody answered")
	assert.NotContains(t, got, "by nobody")
}

// The store reads no further back than the bytes it is given.
func TestChatEarlier_ReadsABoundedAmount(t *testing.T) {
	w := newDueWorld(t, "earlierread", botrun.Limits{})
	for _, body := range []string{"one", "two", "three"} {
		w.asks(w.maker.String(), body)
	}
	read := func(budget int64) int {
		rows, err := db.New(w.pool).EarlierMessages(t.Context(), db.EarlierMessagesParams{
			OrgGrn: w.org.String(), PersonGrn: w.maker.String(), BotGrn: w.bot.String(),
			MessageSeq: 1 << 62, Max: 10, Budget: budget,
		})
		require.NoError(t, err)
		return len(rows)
	}
	assert.Equal(t, 3, read(1<<20))
	assert.Equal(t, 1, read(1), "the message that passes it and no older one")
}
