package integration_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	botwaitpg "github.com/garamsh/garam-server/platform/internal/botwait/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// waitWorld is a due world with the waits of its bot.
type waitWorld struct {
	dueWorld
	waits *botwaitpg.Store
}

func newWaitWorld(t *testing.T, name string, limits botrun.Limits) waitWorld {
	t.Helper()
	w := waitWorld{dueWorld: newDueWorld(t, name, limits)}
	w.waits = botwaitpg.New(keySpace(t, w.pool).Scoped(seal.Words))
	return w
}

func (w waitWorld) make(run, note string) (botwait.Wait, error) {
	return w.waits.Make(w.t.Context(), botwait.Draft{
		ID: uuid.NewString(), Org: w.org, Bot: w.bot, Run: run, At: time.Now().Add(time.Hour), Note: note,
	})
}

// wait is one that run makes.
func (w waitWorld) wait(run, note string) botwait.Wait {
	w.t.Helper()
	got, err := w.make(run, note)
	require.NoError(w.t, err)
	return got
}

// over has every wait due.
func (w waitWorld) over() {
	execSQL(w.t, w.pool, `UPDATE bot_waits SET at = now() - interval '1 second' WHERE turn_id IS NULL`)
}

func (w waitWorld) notes(run string) (out []string) {
	w.t.Helper()
	found, err := w.waits.List(w.t.Context(), w.org, w.bot, run, listfilter.Filter{Limit: 50})
	require.NoError(w.t, err)
	for _, one := range found {
		out = append(out, one.Note)
	}
	return out
}

// next is a poll of a process that takes all that starts by itself.
func (w waitWorld) next(cursor string) (chat.Turn, bool) {
	w.t.Helper()
	return w.pollAs(cursor, w.work.Of(w.org, w.bot, "key", w.may), w.work.WaitsOf(w.org, w.bot, "key", w.may),
		w.work.AutomationsOf(w.org, w.bot, "key", w.may))
}

// typed is the turn of a message who wrote, as it is handed out to the
// bot that is done with the turn of cursor.
func (w waitWorld) typed(cursor, who string) chat.Turn {
	w.t.Helper()
	_, err := w.chats().Post(w.t.Context(), w.org, who, false, chat.Draft{To: w.bot.String(), Body: "ping"})
	require.NoError(w.t, err)
	got, ok := w.next(cursor)
	require.True(w.t, ok)
	require.Empty(w.t, got.Kind)
	return got
}

func (w waitWorld) askersOf(run string) (out []string) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT coalesce(array_agg(who_grn ORDER BY who_grn), '{}') FROM bot_run_askers WHERE run_id = $1`, run).Scan(&out))
	return out
}

func TestBotWait_OneOfAChatGoesOnThereForWhoAskedOneDeeper(t *testing.T) {
	w := newWaitWorld(t, "waitchat", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	made := w.wait(asked.Run, "the oven")
	assert.Equal(t, "the oven", made.Note)
	assert.False(t, made.Outside)
	_, ok := w.next(asked.Cursor)
	assert.False(t, ok, "its time has not come")
	assert.Equal(t, 1, w.waitsThere())
	before := w.said()

	w.over()
	turn, ok := w.next("")
	require.True(t, ok)
	assert.Equal(t, chat.KindWait, turn.Kind)
	assert.Equal(t, asked.Sender, turn.Sender)
	assert.Equal(t, asked.Message, turn.Message)
	assert.Equal(t, asked.Context, turn.Context)
	assert.False(t, turn.Outside)
	assert.True(t, strings.HasPrefix(turn.Body, "[garam] The time you waited for has come."), turn.Body)
	assert.NotContains(t, turn.Body, "oven", "the line has nothing that anybody wrote")
	assert.Equal(t, before, w.said(), "nothing is written in the chat in a person's name")
	assert.Equal(t, []string{w.maker.String()}, w.askersOf(turn.Run))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND kind = 'wait' AND depth = 1`, turn.Run))
	assert.Empty(t, w.notes(turn.Run))

	require.False(t, w.begin(turn).Stop)
	assert.ErrorIs(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor), botrun.ErrNotFound, "its answer is the chat's")
	again := w.wait(turn.Run, "")
	assert.Empty(t, again.Note)
	_, _, err := w.chats().ReplyTurn(t.Context(), w.bot, turn.ID, turn.Cursor, chat.Answer{Body: "It is ready"})
	require.NoError(t, err)
	assert.Equal(t, "bot: It is ready", w.said()[len(w.said())-1])
	_, ok = w.next(turn.Cursor)
	assert.False(t, ok, "it is over once")

	w.over()
	deeper, ok := w.next("")
	require.True(t, ok)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND depth = 2`, deeper.Run))
}

func (w waitWorld) waitsThere() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM bot_waits WHERE turn_id IS NULL`)
}

func TestBotWait_OneOfGivenWorkGoesOnInItsConversation(t *testing.T) {
	w := newWaitWorld(t, "waitgiven", botrun.Limits{})
	made := w.give(w.ada)
	given, ok := w.next("")
	require.True(t, ok)
	require.Equal(t, chat.KindGiven, given.Kind)
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES ($1, $2, true)`, given.Run, w.bob.ID)
	w.wait(given.Run, "the van")
	w.done(given)

	w.over()
	turn, ok := w.next("")
	require.True(t, ok)
	assert.Equal(t, chat.KindWait, turn.Kind)
	assert.Empty(t, turn.Sender)
	assert.Empty(t, turn.Message)
	assert.Equal(t, given.Context, turn.Context)
	assert.Equal(t, w.askersOf(given.Run), w.askersOf(turn.Run))
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_run_askers WHERE run_id = $1 AND added_midway`, turn.Run))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND task_id = $2 AND depth = 1`, turn.Run, made.ID))
	require.False(t, w.begin(turn).Stop)
	require.NoError(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor))
	assert.Equal(t, "done", w.ended(turn.Run))
}

func TestBotWait_ItBeginsWithTheMarkOfItsConversation(t *testing.T) {
	w := newWaitWorld(t, "waitmark", botrun.Limits{})
	clean := w.typed("", w.maker.String())
	w.wait(clean.Run, "clean")
	marked := w.typed(clean.Cursor, w.maker.String())
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, marked.Run)
	w.over()
	turn, ok := w.next(marked.Cursor)
	require.True(t, ok)
	assert.Equal(t, chat.KindWait, turn.Kind)
	assert.True(t, turn.Outside, "outside words came into the chat since")

	other := w.typed(turn.Cursor, w.ada.ID)
	w.wait(other.Run, "another's")
	w.over()
	turn, ok = w.next(other.Cursor)
	require.True(t, ok)
	assert.False(t, turn.Outside, "another's chat is another conversation")

	w.give(w.ada)
	given, ok := w.next(turn.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindGiven, given.Kind)
	w.wait(given.Run, "the van")
	execSQL(t, w.pool, `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id, conversation, outside, ended_at, ended)
		SELECT org_grn, bot_grn, 'given', task_id, conversation, true, now(), 'done' FROM bot_runs WHERE id = $1`, given.Run)
	w.over()
	turn, ok = w.next(given.Cursor)
	require.True(t, ok)
	assert.True(t, turn.Outside, "by another run of the same work")
}

func TestBotWait_OneIsStartedOnceAndAloneOfThoseThatWait(t *testing.T) {
	w := newWaitWorld(t, "waitonce", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	first := w.wait(asked.Run, "first")
	w.wait(asked.Run, "second")
	_, ok := w.next(asked.Cursor)
	require.False(t, ok)
	execSQL(t, w.pool, `UPDATE bot_waits SET at = now() WHERE id = $1`, first.ID)
	got := make(chan error, 4)
	for range cap(got) {
		go func() {
			_, _, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
			got <- err
		}()
	}
	handed := 0
	for range cap(got) {
		if err := <-got; err == nil {
			handed++
		} else {
			assert.ErrorIs(t, err, chat.ErrNoTurn)
		}
	}
	assert.Equal(t, 1, handed)
	assert.Equal(t, 1, w.waitsThere(), "the time of the second has not come")
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE kind = 'wait'`))
}

func TestBotWait_EachConversationHasItsOwn(t *testing.T) {
	w := newWaitWorld(t, "waitown", botrun.Limits{})
	caras := w.typed("", w.maker.String())
	one := w.wait(caras.Run, "cara's")
	adas := w.typed(caras.Cursor, w.ada.ID)
	w.wait(adas.Run, "ada's")
	w.give(w.ada)
	given, ok := w.next(adas.Cursor)
	require.True(t, ok)
	w.wait(given.Run, "the task's")
	_, err := w.waits.Make(t.Context(), botwait.Draft{ID: one.ID, Org: w.org, Bot: w.bot, Run: given.Run, At: time.Now().Add(time.Hour)})
	assert.ErrorIs(t, err, botwait.ErrID)
	w.done(given)
	later := w.typed("", w.maker.String())
	assert.Equal(t, []string{"cara's"}, w.notes(later.Run), "another run of the same chat")
	assert.Equal(t, []string{"ada's"}, w.notes(adas.Run))
	assert.Equal(t, []string{"the task's"}, w.notes(given.Run))

	for _, run := range []string{adas.Run, given.Run, uuid.NewString()} {
		assert.ErrorIs(t, w.waits.Delete(t.Context(), w.org, w.bot, run, one.ID), botwait.ErrNotFound)
	}
	again, err := w.waits.Make(t.Context(), botwait.Draft{ID: one.ID, Org: w.org, Bot: w.bot, Run: later.Run, At: time.Now()})
	require.NoError(t, err, "the same ID answers the one there is")
	assert.Equal(t, one, again)
	require.NoError(t, w.waits.Delete(t.Context(), w.org, w.bot, later.Run, one.ID))
	assert.ErrorIs(t, w.waits.Delete(t.Context(), w.org, w.bot, later.Run, one.ID), botwait.ErrNotFound)

	w.over()
	assert.Empty(t, w.notes(adas.Run), "one that is due is not listed")
	var id string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id::text FROM bot_waits WHERE message_id IS NULL`).Scan(&id))
	assert.ErrorIs(t, w.waits.Delete(t.Context(), w.org, w.bot, given.Run, id), botwait.ErrNotFound, "nor taken back")
}

func TestBotWait_ItsBounds(t *testing.T) {
	w := newWaitWorld(t, "waitbounds", botrun.Limits{})
	run := w.typed("", w.maker.String()).Run
	for name, at := range map[string]time.Duration{"too soon": 50 * time.Second, "gone by": -time.Hour, "too late": 30*24*time.Hour + time.Minute} {
		_, err := w.waits.Make(t.Context(), botwait.Draft{ID: uuid.NewString(), Org: w.org, Bot: w.bot, Run: run, At: time.Now().Add(at)})
		assert.ErrorIs(t, err, botwait.ErrTime, name)
	}
	for _, note := range []string{"two\nlines", strings.Repeat("가", 201), "a\u2028b", "\xff"} {
		_, err := w.make(run, note)
		assert.Error(t, err, "%q", note)
	}
	w.wait(run, strings.Repeat("가", 200))
	for range botwait.MaxPerBot - 1 {
		w.wait(run, "")
	}
	_, err := w.make(run, "")
	assert.ErrorIs(t, err, botwait.ErrTooMany)
	execSQL(t, w.pool, `DELETE FROM bot_waits`)

	execSQL(t, w.pool, `UPDATE bot_runs SET depth = $2 WHERE id = $1`, run, botrun.MaxDepth)
	_, err = w.make(run, "")
	assert.ErrorIs(t, err, botwait.ErrTooDeep)
	execSQL(t, w.pool, `UPDATE bot_runs SET depth = $2, stop_at = now() WHERE id = $1`, run, botrun.MaxDepth-1)
	_, err = w.make(run, "")
	assert.ErrorIs(t, err, botrun.ErrOver, "it was told to stop")
	_, err = w.make(uuid.NewString(), "")
	assert.ErrorIs(t, err, botrun.ErrOver)
}

func TestBotWait_ItIsHeldOrEndedAsWhatStartsByItselfIs(t *testing.T) {
	due := func(t *testing.T, name string) (waitWorld, chat.Turn) {
		w := newWaitWorld(t, name, botrun.Limits{})
		asked := w.typed("", w.maker.String())
		w.wait(asked.Run, "")
		_, ok := w.next(asked.Cursor)
		require.False(t, ok)
		w.over()
		return w, asked
	}
	t.Run("a switch that is off", func(t *testing.T) {
		w, _ := due(t, "waitheld")
		require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
		_, ok := w.next("")
		assert.False(t, ok)
		require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.adaGRN()))
		first, ok := w.next("")
		require.True(t, ok)
		require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
		require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))
		require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.adaGRN()))
		second, ok := w.next("")
		require.True(t, ok)
		assert.Equal(t, first.ID, second.ID, "what did not begin waits")
		assert.Equal(t, 1, second.Attempt)
	})
	t.Run("who asked is asked about again", func(t *testing.T) {
		w, _ := due(t, "waitrecheck")
		first, ok := w.next("")
		require.True(t, ok)
		require.NoError(t, botrunpg.New(w.pool).StopAsked(t.Context(), first.Run))
		second, ok := w.next("")
		require.True(t, ok)
		assert.Equal(t, first.ID, second.ID, "it waits to be weighed as it is handed out")
		assert.Equal(t, 1, second.Attempt)
	})
	t.Run("who asked may not", func(t *testing.T) {
		w, _ := due(t, "waitrefused")
		w.refused[w.maker.String()] = true
		_, ok := w.next("")
		assert.False(t, ok)
		delete(w.refused, w.maker.String())
		_, ok = w.next("")
		assert.False(t, ok, "it is over")
		assert.Len(t, w.said(), 2, "a wait is told of to nobody: %v", w.said())
	})
	t.Run("no answer of the policy service", func(t *testing.T) {
		w, _ := due(t, "waitunasked")
		down := errors.New("no answer")
		_, err := w.work.WaitsOf(w.org, w.bot, "key", func(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, down }).
			Next(t.Context(), 0)
		assert.ErrorIs(t, err, down)
		got, ok := w.next("")
		require.True(t, ok)
		assert.Equal(t, 1, got.Attempt)
	})
	t.Run("a limit", func(t *testing.T) {
		w, _ := due(t, "waitlimit")
		_, _, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.Limits{Org: 600, Bot: 60, Asker: 0})
		assert.ErrorIs(t, err, chat.ErrNoTurn)
		assert.Equal(t, 1, w.waitsThere(), "it stays due")
	})
	t.Run("a process that does not take it", func(t *testing.T) {
		w, _ := due(t, "waitold")
		_, ok := w.polled("")
		assert.False(t, ok)
	})
	t.Run("one cut off, and one that never begins", func(t *testing.T) {
		w, _ := due(t, "waitcut")
		cut, ok := w.next("")
		require.True(t, ok)
		require.False(t, w.begin(cut).Stop)
		said := w.said()
		_, ok = w.next("")
		assert.False(t, ok)
		assert.Equal(t, "cut_off", w.ended(cut.Run))

		asked := w.typed("", w.maker.String())
		w.wait(asked.Run, "")
		w.over()
		_, ok = w.next(asked.Cursor)
		require.True(t, ok)
		for range botrun.GivenAttempts - 1 {
			w.lapse()
			_, ok = w.next("")
			require.True(t, ok)
		}
		w.lapse()
		_, ok = w.next("")
		assert.False(t, ok)
		assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE kind = 'wait' AND ended = 'set_aside'`))
		assert.Len(t, w.said(), len(said)+2, "the chat is told of its own turns alone")
	})
	t.Run("its chat is deleted", func(t *testing.T) {
		w, _ := due(t, "waitdeleted")
		require.NoError(t, w.chats().Delete(t.Context(), w.org, w.maker.String(), w.bot.String()))
		_, ok := w.next("")
		assert.False(t, ok)
		assert.Zero(t, w.count(`SELECT count(*) FROM bot_waits`))
	})
	t.Run("its bot is gone", func(t *testing.T) {
		w, _ := due(t, "waitgone")
		execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
		assert.Zero(t, w.count(`SELECT count(*) FROM bot_waits`))
		run := uuid.NewString()
		execSQL(t, w.pool, `INSERT INTO bot_runs (id, org_grn, bot_grn, kind) VALUES ($1, $2, $3, 'given')`, run, w.org.String(), w.bot.String())
		_, err := w.make(run, "")
		assert.ErrorIs(t, err, botwait.ErrNotFound)
	})
}

func TestBotWait_ItsTurnIsNoneOfThePersonsOwn(t *testing.T) {
	w := newWaitWorld(t, "waitviewed", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	w.wait(asked.Run, "")
	_, _, err := w.chats().ReplyTurn(t.Context(), w.bot, asked.ID, asked.Cursor, chat.Answer{Body: "I will look again"})
	require.NoError(t, err)
	w.over()
	turn, ok := w.next("")
	require.True(t, ok)
	require.Equal(t, chat.KindWait, turn.Kind)
	// A stop of the message is of its own turn, which is over.
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE message_id = $1 AND kind <> 'wait'`, asked.Message))
	_, err = w.pool.Exec(t.Context(), `INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq)
		SELECT org_grn, bot_grn, message_id, message_seq FROM bot_chat_turns WHERE id = $1`, asked.ID)
	assert.ErrorContains(t, err, "bot_chat_turns_one_of_message", "a message has one turn of its own")
}

func TestBotWait_TheBotAloneReachesThemAtItsRun(t *testing.T) {
	w := newAutomationWorld(t, "waithttp")
	w.api.WithWaits(botwaitpg.New(keySpace(t, w.pool).Scoped(seal.Words)))
	path := "/bots/" + w.bot.Identifier + "/waits"
	draft := func() map[string]any {
		return map[string]any{"id": uuid.NewString(), "at": time.Now().Add(time.Hour).UTC(), "note": secret + " the oven"}
	}
	var made apigen.BotWait
	status, body := w.asBot(w.turnRun, http.MethodPost, path, draft(), &made)
	require.Equal(t, http.StatusCreated, status, body)
	assert.Equal(t, secret+" the oven", *made.Note)
	require.NotNil(t, made.Outside)
	assert.False(t, *made.Outside)

	var list apigen.BotWaitList
	status, body = w.asBot(w.turnRun, http.MethodGet, path, nil, &list)
	require.Equal(t, http.StatusOK, status, body)
	require.Len(t, list.Waits, 1)
	assert.Equal(t, made.Id, list.Waits[0].Id)

	for _, who := range []grn.GRN{w.owner, w.admin, w.sender} {
		for _, ask := range [][2]string{{http.MethodGet, path}, {http.MethodPost, path}, {http.MethodDelete, path + "/" + made.Id.String()}} {
			status, body := w.send(who, ask[0], ask[1], draft(), nil)
			assert.GreaterOrEqual(t, status, http.StatusForbidden, "%s: %s", ask, body)
			assert.NotContains(t, body, secret)
		}
	}
	status, body = w.asBot("", http.MethodGet, path, nil, nil)
	assert.GreaterOrEqual(t, status, http.StatusForbidden, body)
	assert.NotContains(t, body, secret)

	// What was noted with outside words about marks the turn of a person
	// that reads it, and is not given to a run nobody typed.
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, w.turnRun)
	given := w.run("automation", w.bot)
	w.asked(given, w.owner)
	w.turnOf(given)
	execSQL(t, w.pool, `UPDATE bot_runs SET instance_grn = $2 WHERE id = $1`, given, w.instance.String())
	execSQL(t, w.pool, `UPDATE org_messages m SET sender_grn = (SELECT o.sender_grn FROM org_messages o
			JOIN bot_chat_turns t ON t.message_id = o.id JOIN bot_runs r ON r.turn_id = t.id WHERE r.id = $2)
		FROM bot_chat_turns t JOIN bot_runs r ON r.turn_id = t.id WHERE m.id = t.message_id AND r.id = $1`, given, w.turnRun)
	status, body = w.asBot(given, http.MethodGet, path, nil, &list)
	require.Equal(t, http.StatusOK, status, body)
	assert.Empty(t, list.Waits)
	var isMarked bool
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT outside FROM bot_runs WHERE id = $1`, given).Scan(&isMarked))
	assert.False(t, isMarked)

	status, body = w.asBot(w.turnRun, http.MethodDelete, path+"/"+made.Id.String(), nil, nil)
	assert.Equal(t, http.StatusNoContent, status, body)
	status, _ = w.asBot(w.turnRun, http.MethodDelete, path+"/"+made.Id.String(), nil, nil)
	assert.Equal(t, http.StatusNotFound, status)
}
