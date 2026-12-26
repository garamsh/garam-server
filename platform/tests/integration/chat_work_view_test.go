package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/grn"
)

// message is the person's message the world's turn is for.
func (w workWorld) message(turn chat.Turn) string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.pool.QueryRow(context.Background(),
		`SELECT message_id::text FROM bot_chat_turns WHERE id = $1`, turn.ID).Scan(&id))
	return id
}

// viewed is the person's work of message with its steps.
func (w workWorld) viewed(message string) chat.ViewedWork {
	w.t.Helper()
	v, err := w.works.WorkOf(context.Background(), w.org, w.owner, message, nil)
	require.NoError(w.t, err)
	return v
}

// said is what the conversation holds.
func (w workWorld) said() []chat.Message {
	w.t.Helper()
	page, err := w.chats.Messages(context.Background(), w.org, w.owner.String(), w.bot.String(), false, listfilter.Page{Size: 50})
	require.NoError(w.t, err)
	return page.Messages
}

// Each call of another person or organization is read against the same
// call of the person's own.
func TestChatWorkView_ReachesThePersonsTurnsAlone(t *testing.T) {
	w := newWorkWorld(t, "viewown")
	ctx := context.Background()
	w.tell(w.report())
	message := w.message(w.turn)
	first := listfilter.Page{Size: chat.WorksPageSize}

	v := w.viewed(message)
	assert.Equal(t, chat.WorkRunning, v.State)
	assert.Equal(t, secret+" name", v.Work.Name)
	assert.Equal(t, w.bot.String(), v.Bot)
	require.Len(t, v.Work.Steps, 1)
	assert.Equal(t, secret+" command", v.Work.Steps[0].Words.Command)
	works, next, err := w.works.Works(ctx, w.org, w.owner, w.bot.String(), first)
	require.NoError(t, err)
	assert.Nil(t, next)
	require.Len(t, works, 1)
	assert.Equal(t, message, works[0].Message)
	assert.Empty(t, works[0].Work.Steps)
	current, err := w.works.CurrentWorks(ctx, w.org, w.owner, []string{w.bot.String()})
	require.NoError(t, err)
	assert.Len(t, current[w.bot.String()], 1)
	stamps, err := w.works.StepStamps(ctx, w.org, w.owner, message)
	require.NoError(t, err)
	assert.Len(t, stamps, 1)

	for name, as := range map[string]struct{ org, person grn.GRN }{
		"another person":       {w.org, grnOf("user", "other")},
		"another organization": {grnOf("org", "other"), w.owner},
	} {
		_, err := w.works.WorkOf(ctx, as.org, as.person, message, nil)
		assert.ErrorIs(t, err, chat.ErrNoTurn, name)
		_, _, err = w.works.Works(ctx, as.org, as.person, w.bot.String(), first)
		assert.ErrorIs(t, err, chat.ErrNoChat, name)
		current, err := w.works.CurrentWorks(ctx, as.org, as.person, []string{w.bot.String()})
		require.NoError(t, err, name)
		assert.Empty(t, current, name)
		_, err = w.works.StepStamps(ctx, as.org, as.person, message)
		assert.ErrorIs(t, err, chat.ErrNoTurn, name)
		assert.ErrorIs(t, w.works.Stop(ctx, as.org, as.person, message), chat.ErrNoTurn, name)
		require.NoError(t, w.works.Watch(ctx, as.org, as.person, message), name)
	}
	assert.Equal(t, chat.WorkRunning, w.viewed(message).State, "nobody else stopped it")
	state, _, err := w.works.TurnState(ctx, w.bot, w.turn.ID, w.turn.Cursor)
	require.NoError(t, err)
	assert.Equal(t, chat.TurnState{}, state, "nobody else watched it")

	require.NoError(t, w.works.Watch(ctx, w.org, w.owner, message))
	state, _, err = w.works.TurnState(ctx, w.bot, w.turn.ID, w.turn.Cursor)
	require.NoError(t, err)
	assert.Equal(t, chat.TurnState{Watched: true}, state)
}

func TestChatWorkView_AStopEndsAWaitingTurn(t *testing.T) {
	w := newWorkWorld(t, "viewwait")
	ctx := context.Background()
	require.NoError(t, w.chats.CompleteTurn(ctx, w.bot, w.turn.Cursor))
	before := len(w.said())
	_, err := w.chats.Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: w.bot.String(), Body: "next"})
	require.NoError(t, err)
	var message string
	for _, m := range w.said() {
		if m.Body == "next" {
			message = m.ID
		}
	}
	require.Equal(t, chat.WorkWaiting, w.viewed(message).State)

	require.NoError(t, w.works.Stop(ctx, w.org, w.owner, message))

	v := w.viewed(message)
	assert.Equal(t, chat.WorkStopped, v.State)
	assert.NotNil(t, v.Work.EndedAt)
	_, err = chat.PollTurn(ctx, w.chats, w.bot, "key-1", "", 50*time.Millisecond, 10*time.Millisecond, admitAll)
	assert.Error(t, err, "a stopped turn is not handed out")
	assert.Len(t, w.said(), before+1, "no notice answers it")
}

// A stopped turn in hand is ended by the sweep 30 seconds on, where no
// process ended it, and nothing says it was not answered.
func TestChatWorkView_AStoppedTurnIsEndedWithNoNotice(t *testing.T) {
	w := newWorkWorld(t, "viewstop")
	ctx := context.Background()
	message := w.message(w.turn)
	require.NoError(t, w.works.Stop(ctx, w.org, w.owner, message))
	state, _, err := w.works.TurnState(ctx, w.bot, w.turn.ID, w.turn.Cursor)
	require.NoError(t, err)
	assert.True(t, state.Stop)
	assert.Equal(t, chat.WorkStopped, w.viewed(message).State, "it shows stopped at once")
	ended := func() bool {
		var done bool
		require.NoError(t, w.pool.QueryRow(ctx,
			`SELECT completed_at IS NOT NULL FROM bot_chat_turns WHERE id = $1`, w.turn.ID).Scan(&done))
		return done
	}

	require.NoError(t, w.chats.EndOrphanedTurns(ctx))
	assert.False(t, ended(), "its process has 30 seconds")

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET stopped_at = now() - interval '31 seconds' WHERE id = $1`, w.turn.ID)
	require.NoError(t, w.chats.EndOrphanedTurns(ctx))

	assert.True(t, ended())
	assert.Len(t, w.said(), 1, "the person's message alone")
}

// A process that ends a stopped turn with no reply leaves no notice.
func TestChatWorkView_CompletingAStoppedTurnSaysNothing(t *testing.T) {
	w := newWorkWorld(t, "viewcomplete")
	ctx := context.Background()
	require.NoError(t, w.works.Stop(ctx, w.org, w.owner, w.message(w.turn)))

	require.NoError(t, w.chats.CompleteTurn(ctx, w.bot, w.turn.Cursor))

	assert.Len(t, w.said(), 1)
}

// A turn another transaction holds is left to the sweep's next pass.
func TestChatWorkView_TheSweepWaitsOnNoHeldTurn(t *testing.T) {
	w := newWorkWorld(t, "viewheld")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, w.works.Stop(ctx, w.org, w.owner, w.message(w.turn)))
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET stopped_at = now() - interval '31 seconds' WHERE id = $1`, w.turn.ID)
	held, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(context.Background()) }()
	_, err = held.Exec(ctx, `SELECT 1 FROM bot_chat_turns WHERE id = $1 FOR UPDATE`, w.turn.ID)
	require.NoError(t, err)

	require.NoError(t, w.chats.EndOrphanedTurns(ctx))

	require.NoError(t, held.Rollback(ctx))
	require.NoError(t, w.chats.EndOrphanedTurns(ctx))
	var ended bool
	require.NoError(t, w.pool.QueryRow(ctx,
		`SELECT completed_at IS NOT NULL FROM bot_chat_turns WHERE id = $1`, w.turn.ID).Scan(&ended))
	assert.True(t, ended)
}

// A stopped turn that spent its attempts is not ended as unanswered, so
// its process's last report is still taken.
func TestChatWorkView_AStoppedTurnIsNotSpent(t *testing.T) {
	w := newWorkWorld(t, "viewspent")
	ctx := context.Background()
	message := w.message(w.turn)
	require.NoError(t, w.works.Stop(ctx, w.org, w.owner, message))
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET attempts = $2, claim_expires_at = now() - interval '1 second' WHERE id = $1`,
		w.turn.ID, chat.TurnAttempts)

	require.NoError(t, w.chats.EndSpentTurns(ctx, w.bot))

	w.tell(w.report())
	assert.Len(t, w.viewed(message).Work.Steps, 1, "the report is kept")
	assert.Len(t, w.said(), 1, "no notice answers it")
}

// The steps of a hand-out that another replaced are stamped for no one.
func TestChatWorkView_StampsNoStepOfAHandOutReplaced(t *testing.T) {
	w := newWorkWorld(t, "viewreplaced")
	ctx := context.Background()
	message := w.message(w.turn)
	w.tell(w.report())
	stamps, err := w.works.StepStamps(ctx, w.org, w.owner, message)
	require.NoError(t, err)
	require.Len(t, stamps, 1)

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_id = gen_random_uuid() WHERE id = $1`, w.turn.ID)

	stamps, err = w.works.StepStamps(ctx, w.org, w.owner, message)
	require.NoError(t, err)
	assert.Empty(t, stamps)
}

func TestChatWorkView_StampsChangeWithWhatIsWritten(t *testing.T) {
	w := newWorkWorld(t, "viewstamp")
	ctx := context.Background()
	w.tell(w.report())
	message := w.message(w.turn)
	read := func() (string, []chat.StepStamp) {
		stamps, err := w.works.StepStamps(ctx, w.org, w.owner, message)
		require.NoError(t, err)
		return w.viewed(message).Stamp, stamps
	}
	stamp, steps := read()
	again, same := read()
	require.Equal(t, stamp, again)
	require.Equal(t, steps, same)

	added := chat.WorkReport{Claim: w.turn.Cursor, Steps: []chat.Step{{ID: "s2", State: chat.StepRunning, StartedAt: time.Now()}}}
	w.tell(added)

	changed, both := read()
	assert.NotEqual(t, stamp, changed)
	require.Len(t, both, 2)
	assert.Equal(t, steps[0], both[0], "the step left alone keeps its stamp")

	only, err := w.works.WorkOf(ctx, w.org, w.owner, message, map[string]bool{"s2": true})
	require.NoError(t, err)
	require.Len(t, only.Work.Steps, 1)
	assert.Equal(t, "s2", only.Work.Steps[0].ID)
}

// The pages of a conversation's works are the latest first and hold each
// once.
func TestChatWorkView_WorksAreReadAPageAtATime(t *testing.T) {
	w := newWorkWorld(t, "viewpage")
	ctx := context.Background()
	var sent []string
	for range 3 {
		w.tell(w.report())
		sent = append([]string{w.message(w.turn)}, sent...)
		require.NoError(t, w.chats.CompleteTurn(ctx, w.bot, w.turn.Cursor))
		w.turn = w.ask()
	}
	// The turn in hand has no report and is listed for being open.
	sent = append([]string{w.message(w.turn)}, sent...)
	var seen []string
	page := listfilter.Page{Size: 1}
	for {
		works, next, err := w.works.Works(ctx, w.org, w.owner, w.bot.String(), page)
		require.NoError(t, err)
		for _, v := range works {
			seen = append(seen, v.Message)
		}
		if next == nil {
			break
		}
		token := *next
		size := int32(1)
		page, err = listfilter.ParsePage(&size, &token, chat.WorksPageSize)
		require.NoError(t, err)
		require.Less(t, len(seen), 10)
	}

	assert.Equal(t, sent, seen)
}
