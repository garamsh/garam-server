package integration_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	automations "github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// given is a run of given work that ada asked for, and its task.
func (w waitWorld) given(cursor string) (task.State, chat.Turn) {
	w.t.Helper()
	made := w.give(w.ada)
	turn, ok := w.next(cursor)
	require.True(w.t, ok)
	require.Equal(w.t, chat.KindGiven, turn.Kind)
	return made, turn
}

// unbegun counts the waits that are not over.
func (w waitWorld) unbegun() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM bot_waits w LEFT JOIN bot_chat_turns t ON t.id = w.turn_id
		WHERE t.id IS NULL OR t.begun_at IS NULL AND t.completed_at IS NULL`)
}

// words has cara, who answers for ada's task s, write its due day.
func (w waitWorld) words(s task.State, may bool) {
	w.t.Helper()
	cur, err := w.tasks.Edit(w.by(w.ada), w.org, w.ada, s.ID, task.Edit{Version: s.Version, Accountable: &w.cara.ID})
	require.NoError(w.t, err)
	due, cara := "2027-03-01", w.cara
	cara.Starts = func(context.Context, string, []string) (bool, error) { return may, nil }
	_, err = w.tasks.Edit(w.by(cara), w.org, cara, s.ID, task.Edit{Version: cur.Version, Due: &due})
	require.NoError(w.t, err)
}

// waited is a poll of a process that takes the end of waits alone.
func (w waitWorld) waited() (chat.Turn, bool) {
	w.t.Helper()
	return w.pollAs("", w.work.WaitsOf(w.org, w.bot, "key", w.may))
}

// Decision 6 of garam ADR-0481 holds of what goes on by itself too.
func TestBotWait_OneOfGivenWorkGoesOnWhereAllWhoAskAskedInEveryRun(t *testing.T) {
	another := `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id, conversation, outside, ended_at, ended)
		SELECT org_grn, bot_grn, 'given', task_id, conversation, $2, now(), 'done' FROM bot_runs WHERE id = $1 RETURNING id`
	for name, c := range map[string]struct {
		before func(w waitWorld, run string)
		goesOn bool
		marked bool
	}{
		"the same people": {before: func(w waitWorld, run string) {
			execSQL(w.t, w.pool, `WITH r AS (`+another+`) INSERT INTO bot_run_askers (run_id, who_grn) SELECT r.id, $3 FROM r`, run, false, w.ada.ID)
		}, goesOn: true},
		"one who came midway": {before: func(w waitWorld, run string) {
			execSQL(w.t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES ($1, $2, true)`, run, w.bob.ID)
		}},
		"a run that one of them did not ask in": {before: func(w waitWorld, run string) {
			execSQL(w.t, w.pool, `WITH r AS (`+another+`) INSERT INTO bot_run_askers (run_id, who_grn) SELECT r.id, $3 FROM r`, run, false, w.bob.ID)
		}},
		"another run that is marked": {before: func(w waitWorld, run string) {
			execSQL(w.t, w.pool, `WITH r AS (`+another+`) INSERT INTO bot_run_askers (run_id, who_grn) SELECT r.id, $3 FROM r`, run, true, w.ada.ID)
		}},
		"the run that made it is marked": {before: func(w waitWorld, run string) {
			execSQL(w.t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, run)
		}, marked: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWaitWorld(t, "waitgoes-"+uuid.NewString()[:8], botrun.Limits{})
			_, given := w.given("")
			w.wait(given.Run, "the van")
			c.before(w, given.Run)
			w.done(given)
			w.over()
			turn, ok := w.next("")
			require.True(t, ok)
			require.Equal(t, chat.KindWait, turn.Kind)
			assert.Equal(t, c.goesOn, turn.Context == given.Context)
			assert.Equal(t, c.goesOn, turn.Continued)
			assert.Equal(t, c.marked, turn.Outside)
			assert.Equal(t, w.askersOf(given.Run), w.askersOf(turn.Run))
			assert.Zero(t, w.count(`SELECT count(*) FROM bot_run_askers WHERE run_id = $1 AND added_midway`, turn.Run))
			assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND conversation = $2`, turn.Run, turn.Context))
		})
	}
}

func TestBotWait_OneOfAnAutomationHasWhatItAllowsAsItStands(t *testing.T) {
	w := newWaitWorld(t, "waitallow", botrun.Limits{})
	id := w.due("Read the news", time.Minute)
	w.look()
	began, ok := w.next("")
	require.True(t, ok)
	require.Equal(t, chat.KindAutomationTurn, began.Kind)
	allowed := w.allows(began.Run)
	require.NotEmpty(t, allowed.Tools)
	w.wait(began.Run, "")
	w.over()
	first, ok := w.next(began.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindWait, first.Kind)
	assert.Equal(t, allowed, w.allows(first.Run))
	w.wait(first.Run, "")
	w.over()
	second, ok := w.next(first.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindWait, second.Kind)
	assert.Equal(t, allowed, w.allows(second.Run), "a wait that a wait made")

	typed := w.typed(second.Cursor, w.maker.String())
	w.wait(typed.Run, "")
	w.over()
	ofChat, ok := w.next(typed.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindWait, ofChat.Kind)
	assert.Nil(t, w.allows(ofChat.Run), "one of a chat is bounded by no automation")

	own, off := automations.Viewer{Who: w.maker, Own: true}, false
	_, err := w.store().Change(w.by(w.cara), automations.Change{
		ID: id, Org: w.org, Bot: w.bot, By: own, Version: w.find(id).Version, On: &off,
	})
	require.NoError(t, err)
	assert.Equal(t, &automations.Allow{}, w.allows(second.Run), "it was turned off")
	require.NoError(t, w.store().Delete(w.by(w.cara), w.org, w.bot, id, own))
	assert.Equal(t, &automations.Allow{}, w.allows(second.Run), "it is gone")
	require.NoError(t, w.chats().Delete(t.Context(), w.org, w.maker.String(), w.bot.String()))
	assert.Equal(t, &automations.Allow{}, w.allows(second.Run), "its chat is gone, and with it what began it")
}

func TestBotWait_OneThatWaitedLongGoesBeforeWhatPeopleType(t *testing.T) {
	for name, c := range map[string]struct {
		ago  string
		kind string
	}{"31 minutes": {"31 minutes", chat.KindWait}, "29 minutes": {"29 minutes", ""}} {
		t.Run(name, func(t *testing.T) {
			w := newWaitWorld(t, "waitlong-"+uuid.NewString()[:8], botrun.Limits{})
			asked := w.typed("", w.maker.String())
			later, first := w.wait(asked.Run, ""), w.wait(asked.Run, "")
			execSQL(t, w.pool, `UPDATE bot_waits SET at = now() - $2::text::interval WHERE id = $1`, first.ID, c.ago)
			execSQL(t, w.pool, `UPDATE bot_waits SET at = now() - interval '10 minutes' WHERE id = $1`, later.ID)
			for range 2 {
				_, err := w.chats().Post(t.Context(), w.org, w.ada.ID, false, chat.Draft{To: w.bot.String(), Body: "ping"})
				require.NoError(t, err)
			}
			got, ok := w.next(asked.Cursor)
			require.True(t, ok)
			assert.Equal(t, c.kind, got.Kind)
			if c.kind == chat.KindWait {
				assert.WithinDuration(t, time.Now().Add(-31*time.Minute), got.SentAt, time.Minute, "the one due first")
				got, ok = w.next(got.Cursor)
				require.True(t, ok)
				assert.Empty(t, got.Kind, "the other did not wait long")
			}
		})
	}
}

func TestBotWait_TheOneDueFirstStartsFirst(t *testing.T) {
	w := newWaitWorld(t, "waitorder", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	for i := range 6 {
		made := w.wait(asked.Run, "")
		execSQL(t, w.pool, `UPDATE bot_waits SET at = now() - make_interval(mins => $2) WHERE id = $1`, made.ID, i+1)
	}
	var was time.Time
	cursor := asked.Cursor
	for range 6 {
		got, ok := w.next(cursor)
		require.True(t, ok)
		assert.True(t, got.SentAt.After(was), "%s after %s", got.SentAt, was)
		was, cursor = got.SentAt, got.Cursor
	}
}

func TestBotWait_OnePastTheLimitOfWhoAskedHoldsUpNobodyElses(t *testing.T) {
	w := newWaitWorld(t, "waitasker", botrun.Limits{Asker: 1})
	caras := w.typed("", w.maker.String())
	w.wait(caras.Run, "")
	w.wait(caras.Run, "")
	adas := w.typed(caras.Cursor, w.ada.ID)
	w.wait(adas.Run, "")
	execSQL(t, w.pool, `UPDATE bot_waits SET at = now() - CASE WHEN message_id = $1 THEN interval '9 minutes' ELSE interval '1 minute' END`, caras.Message)
	first, ok := w.next(adas.Cursor)
	require.True(t, ok)
	assert.Equal(t, w.maker.String(), first.Sender)
	second, ok := w.next(first.Cursor)
	require.True(t, ok)
	assert.Equal(t, w.ada.ID, second.Sender, "cara's second is passed over")
	_, ok = w.next(second.Cursor)
	assert.False(t, ok)
	assert.Equal(t, 1, w.unbegun(), "it stays due")
}

func TestBotWait_OneOfATaskIsOverOnceTheTaskIsOverOrSomebodyElses(t *testing.T) {
	handed := func(w waitWorld, s task.State) { w.step(w.ada, s, task.Step{Move: rules.MoveAssign, To: w.bob.ID}) }
	for name, c := range map[string]struct {
		after  func(w waitWorld, s task.State)
		starts bool
	}{
		"nothing happened": {func(waitWorld, task.State) {}, true},
		"it is done": {after: func(w waitWorld, s task.State) {
			execSQL(w.t, w.pool, `UPDATE tasks SET done_at = now() WHERE id = $1`, s.ID)
		}},
		"it went to another": {after: handed},
		"it is gone":         {after: func(w waitWorld, s task.State) { execSQL(w.t, w.pool, `DELETE FROM tasks WHERE id = $1`, s.ID) }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWaitWorld(t, "waittask-"+uuid.NewString()[:8], botrun.Limits{})
			made, given := w.given("")
			w.wait(given.Run, "")
			w.done(given)
			c.after(w, made)
			w.over()
			turn, ok := w.next("")
			assert.Equal(t, c.starts, ok && turn.Kind == chat.KindWait)
			assert.Equal(t, c.starts, 1 == w.unbegun())
		})
	}
	t.Run("a task that was never its own", func(t *testing.T) {
		w := newWaitWorld(t, "waitcalled", botrun.Limits{})
		made, given := w.given("")
		w.wait(given.Run, "")
		w.done(given)
		handed(w, made)
		execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() + interval '1 second' WHERE id = $1`, given.Run)
		w.over()
		turn, ok := w.next("")
		require.True(t, ok, "it was called to it by a comment, which it still is")
		assert.Equal(t, chat.KindWait, turn.Kind)
	})
}

func TestBotWait_WhoWritesToItsTaskMeanwhileAsksToo(t *testing.T) {
	t.Run("who may", func(t *testing.T) {
		w := newWaitWorld(t, "waitwrote", botrun.Limits{})
		made, given := w.given("")
		w.wait(given.Run, "")
		w.done(given)
		w.words(made, true)
		w.over()
		turn, ok := w.waited()
		require.True(t, ok)
		require.Equal(t, chat.KindWait, turn.Kind)
		assert.ElementsMatch(t, []string{w.ada.ID, w.cara.ID}, w.askersOf(turn.Run))
		assert.NotEqual(t, given.Context, turn.Context, "cara did not ask in what was said before")
	})
	t.Run("who may not any more", func(t *testing.T) {
		w := newWaitWorld(t, "waitwrotenot", botrun.Limits{})
		made, given := w.given("")
		w.wait(given.Run, "")
		w.done(given)
		w.words(made, true)
		w.refused[w.cara.ID] = true
		w.over()
		_, ok := w.waited()
		assert.False(t, ok)
		assert.Zero(t, w.unbegun())
	})
	t.Run("who may not", func(t *testing.T) {
		w := newWaitWorld(t, "waitwrotemaynot", botrun.Limits{})
		made, given := w.given("")
		w.wait(given.Run, "")
		w.done(given)
		w.words(made, false)
		assert.Zero(t, w.unbegun())
	})
	t.Run("nobody knows who", func(t *testing.T) {
		w := newWaitWorld(t, "waitwroteunknown", botrun.Limits{})
		made, given := w.given("")
		w.wait(given.Run, "")
		w.wait(given.Run, "")
		w.done(given)
		execSQL(t, w.pool, `UPDATE bot_waits SET at = now() WHERE id = (SELECT id FROM bot_waits LIMIT 1)`)
		began, ok := w.next("")
		require.True(t, ok)
		require.NoError(t, w.inTx(func(tx pgx.Tx) error {
			return botrunpg.AskOnTask(t.Context(), tx, botrunpg.Writing{Org: w.org.String(), Task: uuid.MustParse(made.ID)})
		}))
		assert.Zero(t, w.count(`SELECT count(*) FROM bot_waits`), "neither the one to come nor the one no process began")
		assert.Equal(t, "stopped", w.ended(began.Run))
	})
}

// A write to a task holds it until who wrote is among who asked.
func TestBotWait_ItWaitsForAWriteToItsTask(t *testing.T) {
	w := newWaitWorld(t, "waitwriting", botrun.Limits{})
	made, given := w.given("")
	w.wait(given.Run, "")
	w.done(given)
	w.over()
	got := make(chan chat.Waited, 1)
	require.NoError(t, w.inTx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM tasks WHERE id = $1 FOR UPDATE`, made.ID); err != nil {
			return err
		}
		go func() {
			turn, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
			assert.NoError(t, err)
			got <- turn
		}()
		w.blocked()
		_, err := tx.Exec(t.Context(), `INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES ($1, $2, true)`, given.Run, w.bob.ID)
		return err
	}))
	assert.ElementsMatch(t, []string{w.ada.ID, w.bob.ID}, (<-got).Askers)
}

// blocked waits until something waits for a lock.
func (w waitWorld) blocked() {
	w.t.Helper()
	require.Eventually(w.t, func() bool {
		return w.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	}, 10*time.Second, 10*time.Millisecond)
}

func TestBotWait_APersonsStopOfARunTakesWhatItWaitsFor(t *testing.T) {
	// A run that made two waits, of which one has a turn nobody began, and
	// another run with one of its own.
	waiting := func(t *testing.T, name string) (waitWorld, chat.Turn) {
		w := newWaitWorld(t, name, botrun.Limits{})
		adas := w.typed("", w.ada.ID)
		w.wait(adas.Run, "ada's")
		asked := w.typed(adas.Cursor, w.maker.String())
		w.wait(asked.Run, "to come")
		due := w.wait(asked.Run, "due")
		execSQL(t, w.pool, `UPDATE bot_waits SET at = now() WHERE id = $1`, due.ID)
		_, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
		require.NoError(t, err)
		return w, asked
	}
	t.Run("at the run", func(t *testing.T) {
		w, asked := waiting(t, "waitstopped")
		require.NoError(t, botrunpg.New(w.pool).Stop(t.Context(), asked.Run))
		assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_waits`))
		assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns WHERE kind = 'wait'`))
	})
	t.Run("in the chat", func(t *testing.T) {
		w, asked := waiting(t, "waitstoppedchat")
		works := chatpg.NewWorks(keySpace(t, w.pool).Scoped(seal.Words), slog.New(slog.DiscardHandler))
		require.NoError(t, works.Stop(t.Context(), w.org, w.maker, asked.Message))
		assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_waits`))
	})
	t.Run("but not garam's own", func(t *testing.T) {
		w, asked := waiting(t, "waitstoppedby")
		require.NoError(t, botrunpg.New(w.pool).StopAsked(t.Context(), asked.Run))
		assert.Equal(t, 3, w.count(`SELECT count(*) FROM bot_waits`))
	})
}

// A deletion of a chat holds its messages, then their turns and runs.
func TestBotWait_ADeletionOfItsChatAndItWaitForEachOtherInOneOrder(t *testing.T) {
	w := newWaitWorld(t, "waitlocks", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	w.wait(asked.Run, "")
	w.over()
	made := make(chan error, 1)
	require.NoError(t, w.inTx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM org_messages WHERE id = $1 FOR UPDATE`, asked.Message); err != nil {
			return err
		}
		_, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
		assert.ErrorIs(t, err, chat.ErrNoTurn, "it is left to the next poll, and not waited for")
		go func() {
			_, err := w.make(asked.Run, "")
			made <- err
		}()
		w.blocked()
		// What the deletion locks next is not held by the one that waits.
		for _, next := range []string{
			`SELECT 1 FROM bot_chat_turns WHERE message_id = $1 FOR UPDATE NOWAIT`,
			`SELECT 1 FROM bot_runs r JOIN bot_chat_turns t ON t.id = r.turn_id WHERE t.message_id = $1 FOR UPDATE OF r NOWAIT`,
		} {
			if _, err := tx.Exec(t.Context(), next, asked.Message); err != nil {
				return err
			}
		}
		return nil
	}))
	require.NoError(t, <-made)
	_, err := w.starts.ClaimWait(t.Context(), w.bot, "key", 0, botrun.DefaultLimits)
	require.NoError(t, err)
}

func TestBotWait_OneThatDidNotBeginIsInNobodysHands(t *testing.T) {
	w := newWaitWorld(t, "waithands", botrun.Limits{})
	asked := w.typed("", w.maker.String())
	w.wait(asked.Run, "")
	w.over()
	turn, ok := w.next(asked.Cursor)
	require.True(t, ok)
	cards := chatpg.NewCards(keySpace(t, w.pool))
	_, err := cards.Turn(t.Context(), w.bot)
	assert.ErrorIs(t, err, chat.ErrNoCardTurn)
	askers, err := cards.Askers(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.Empty(t, askers)
	require.False(t, w.begin(turn).Stop)
	in, err := cards.Turn(t.Context(), w.bot)
	require.NoError(t, err)
	assert.Equal(t, turn.ID, in.ID)
}

// A turn of a wait answers an old message, and reads after turns of
// later ones.
func TestContentFrom_OfAWaitIsOfWhatCameBeforeIt(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAllow)
	w.asksToBeNamed()
	first, second := w.turnOf(t, w.cal), w.turnOf(t, w.cal)
	w.readIn(t, second)
	wait := func() (turn, reply uuid.UUID) {
		t.Helper()
		require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
			VALUES ($1, $2, $3, false, 'words') RETURNING id`, w.acme.String(), w.bot.String(), w.cal.String()).Scan(&reply))
		require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq, reply_id, kind)
			SELECT org_grn, bot_grn, message_id, message_seq, $2, 'wait' FROM bot_chat_turns WHERE id = $1 RETURNING id`, first.id, reply).Scan(&turn))
		run := w.beginRun(t)
		execSQL(t, w.pool, `UPDATE bot_runs SET turn_id = $2 WHERE id = $1`, run, turn)
		return turn, reply
	}
	turn, reply := wait()
	got, err := w.service.ContentFrom(t.Context(), w.acme, first.reply, first.message, second.reply, turn, reply)
	require.NoError(t, err)
	assert.Empty(t, got[first.reply], "it was answered before the reading")
	assert.Empty(t, got[first.message], "a message is of its own turn")
	assert.NotEmpty(t, got[second.reply])
	assert.NotEmpty(t, got[reply], "the wait came after the reading")
	assert.NotEmpty(t, got[turn])
}
