package integration_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// startWorld is a row world with a bot on a cluster that names its runs,
// and the given work of its polls.
type startWorld struct {
	rowWorld
	t    *testing.T
	bot  grn.GRN
	as   task.Actor
	work *givenwork.Service
	// refused are those who may not give the bot work.
	refused map[string]bool
}

func newStartWorld(t *testing.T, name string, limits botrun.Limits) startWorld {
	t.Helper()
	w := startWorld{rowWorld: newRowWorld(t, name), t: t, refused: map[string]bool{}}
	w.bot = placeClusterBot(t, w.registrationWorld, "decl-"+name)
	execSQL(t, w.pool, `INSERT INTO bot_run_places (instance_grn)
		SELECT instance_grn FROM placed_bots WHERE grn = $1`, w.bot.String())
	w.as = task.Actor{ID: w.bot.String(), Bot: true, Messages: true}
	w.work = givenwork.New(botrunpg.New(w.pool), w.tasks, limits)
	return w
}

// by is a request of who: a person in their own session, or a bot in
// the run it names.
func (w startWorld) by(who task.Actor) context.Context {
	ctx := outside.WithWriter(w.t.Context())
	if who.Bot {
		outside.ByRun(ctx, who.Run)
	} else {
		by, err := grn.Parse(who.ID)
		require.NoError(w.t, err)
		outside.ByPerson(ctx, by)
	}
	return ctx
}

// give is a task who gives the bot, and move a step of who in one.
func (w startWorld) give(who task.Actor) task.State {
	w.t.Helper()
	got, err := w.tasks.Make(w.by(who), w.org, who, task.Draft{
		ID: uuid.NewString(), Title: "Count the parcels", Text: "All of them.", Assignee: w.bot.String(),
	})
	require.NoError(w.t, err)
	return got
}

func (w startWorld) step(who task.Actor, s task.State, step task.Step) task.State {
	w.t.Helper()
	step.Over = s.Last.ID
	got, err := w.tasks.Move(w.by(who), w.org, who, s.ID, step)
	require.NoError(w.t, err)
	return got
}

func (w startWorld) may(_ context.Context, who, _ grn.GRN) (bool, error) {
	return !w.refused[who.String()], nil
}

// poll is one poll of a process that takes given work, naming cursor.
func (w startWorld) poll(cursor string) (chat.Turn, bool) {
	w.t.Helper()
	return w.pollAs(cursor, w.work.Of(w.org, w.bot, "key", w.may))
}

func (w startWorld) pollAs(cursor string, given ...chat.Given) (chat.Turn, bool) {
	w.t.Helper()
	store := chatpg.New(w.pool, keySpace(w.t, w.pool))
	got, err := chat.PollTurn(w.t.Context(), store, w.bot, "key", cursor, 0, chat.TurnPollInterval, admitAll, given...)
	if err != nil {
		require.ErrorIs(w.t, err, chat.ErrNoTurn)
		return chat.Turn{}, false
	}
	return got, true
}

func (w startWorld) begin(turn chat.Turn) botrun.GivenStanding {
	w.t.Helper()
	got, err := w.work.Begin(w.t.Context(), w.org, w.bot, turn.ID, turn.Cursor, w.may)
	require.NoError(w.t, err)
	return got
}

// done begins turn and acknowledges it.
func (w startWorld) done(turn chat.Turn) {
	w.t.Helper()
	require.False(w.t, w.begin(turn).Stop)
	_, again := w.poll(turn.Cursor)
	require.False(w.t, again, "nothing is left to do")
}

func (w startWorld) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), query, args...).Scan(&n))
	return n
}

func (w startWorld) waiting() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM inbox_rows WHERE owner_grn = $1 AND NOT started`, w.bot.String())
}

// again has the rows that were put off weighed at the next poll.
func (w startWorld) again() { execSQL(w.t, w.pool, `UPDATE inbox_rows SET weigh_after = NULL`) }

func (w startWorld) comment(by task.Actor, id, body string) {
	w.t.Helper()
	_, err := w.tasks.Comment(w.by(by), w.org, by, id, uuid.NewString(), body)
	require.NoError(w.t, err)
}

func (w startWorld) ended(run string) string {
	w.t.Helper()
	var how string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT coalesce(ended, '') FROM bot_runs WHERE id = $1`, run).Scan(&how))
	return how
}

func TestGivenWork_ATaskGivenToABotStartsItOnceWithOneLine(t *testing.T) {
	w := newStartWorld(t, "startonce", botrun.Limits{})
	made := w.give(w.ada)

	_, ok := w.pollAs("")
	assert.False(t, ok, "a process that does not say it takes given work is handed none")
	assert.Equal(t, 1, w.waiting())

	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, chat.KindGiven, turn.Kind)
	assert.Equal(t, "[garam] In your Inbox: 1 change on the task "+made.ID+".", turn.Body)
	assert.NotEmpty(t, turn.On)
	assert.NotEmpty(t, turn.Context)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs r JOIN bot_run_askers a ON a.run_id = r.id
		WHERE r.id = $1 AND r.kind = 'given' AND NOT r.outside AND a.who_grn = $2`, turn.Run, w.ada.ID))
	w.done(turn)
	assert.Equal(t, "done", w.ended(turn.Run))
	assert.Zero(t, w.waiting())
}

func TestGivenWork_NothingStartsWhereItMayNot(t *testing.T) {
	for name, hold := range map[string]func(w *startWorld){
		"a place that names no runs": func(w *startWorld) { execSQL(w.t, w.pool, `DELETE FROM bot_run_places`) },
		"a task with outside words":  func(w *startWorld) { execSQL(w.t, w.pool, `UPDATE tasks SET outside = true`) },
		"a task with no mark kept":   func(w *startWorld) { execSQL(w.t, w.pool, `UPDATE tasks SET outside = NULL`) },
		"who asked is forbidden":     func(w *startWorld) { w.refused[w.ada.ID] = true },
		"who asked left": func(w *startWorld) {
			require.NoError(w.t, w.orgs.RemoveMember(w.t.Context(), w.org, grnOf("user", "startnot-cara"), ""))
		},
		"a switch holds it": func(w *startWorld) {
			w.work = givenwork.New(botrunpg.New(w.pool), w.tasks.WithHolds(
				func(context.Context, pgx.Tx, grn.GRN, grn.GRN) (bool, error) { return true, nil }), botrun.Limits{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t, "startnot", botrun.Limits{})
			by := w.ada
			if name == "who asked left" {
				by = w.cara
			}
			w.give(by)
			hold(&w)
			_, ok := w.poll("")
			assert.False(t, ok)
			assert.Equal(t, 1, w.waiting(), "what may not start is kept")
			assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs`))
		})
	}
}

func TestGivenWork_ItGoesOnOnlyForWhoAskedBefore(t *testing.T) {
	w := newStartWorld(t, "startgoon", botrun.Limits{})
	made := w.give(w.ada)
	first, ok := w.poll("")
	require.True(t, ok)
	w.done(first)

	w.comment(w.ada, made.ID, "One more thing.")
	same, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, first.Context, same.Context)
	assert.True(t, same.Continued)
	assert.Contains(t, same.Body, "1 comment")
	w.done(same)

	cur, err := w.tasks.Read(t.Context(), w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	_, err = w.tasks.SetReaders(w.by(w.ada), w.org, w.ada, made.ID, []string{w.cara.ID}, cur.Version)
	require.NoError(t, err)
	w.comment(w.cara, made.ID, "And another.")
	other, ok := w.poll("")
	require.True(t, ok)
	assert.NotEqual(t, first.Context, other.Context)
	assert.False(t, other.Continued)
}

func TestGivenWork_AnAnswerToItsQuestionGoesOn(t *testing.T) {
	w := newStartWorld(t, "startanswer", botrun.Limits{})
	made := w.give(w.ada)
	first, ok := w.poll("")
	require.True(t, ok)
	require.False(t, w.begin(first).Stop)
	as := w.as
	as.Run = first.Run
	doing := w.step(as, made, task.Step{Move: rules.MoveTake})
	asked := w.step(as, doing, task.Step{Move: rules.MoveAsk, To: w.ada.ID, Ask: &rules.Question{Text: "Which shelf?"}})
	_, again := w.poll(first.Cursor)
	require.False(t, again, "its own moves start nothing")

	_, err := w.tasks.Answer(w.by(w.ada), w.org, w.ada, made.ID, asked.Questions[0].ID, nil, "The top one.")
	require.NoError(t, err)
	next, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, first.Context, next.Context)
}

func TestGivenWork_TwoReplicasHandOneOut(t *testing.T) {
	w := newStartWorld(t, "starttwo", botrun.Limits{})
	w.give(w.ada)
	var wait sync.WaitGroup
	handed := make(chan string, 4)
	for range 4 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			got, err := w.work.Of(w.org, w.bot, "key", w.may).Next(context.Background(), 0)
			if err == nil {
				handed <- got.ID
			}
		}()
	}
	wait.Wait()
	assert.Len(t, handed, 1)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs`))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns`))
}

func TestGivenWork_AtALimitNothingIsLost(t *testing.T) {
	w := newStartWorld(t, "startlimit", botrun.Limits{Asker: 1})
	w.give(w.ada)
	first, ok := w.poll("")
	require.True(t, ok)
	w.done(first)
	w.give(w.ada)

	_, ok = w.poll("")
	assert.False(t, ok)
	assert.Equal(t, 1, w.waiting())

	w.work = givenwork.New(botrunpg.New(w.pool), w.tasks, botrun.Limits{})
	w.again()
	_, ok = w.poll("")
	assert.True(t, ok)
}

func TestGivenWork_WhatBeganIsNotHandedOutAgain(t *testing.T) {
	w := newStartWorld(t, "startcut", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)
	_, err := w.work.Begin(t.Context(), w.org, w.bot, turn.ID, uuid.NewString(), w.may)
	assert.ErrorIs(t, err, botrun.ErrState, "a claim that is not the turn's")
	require.False(t, w.begin(turn).Stop)
	require.False(t, w.begin(turn).Stop, "said again it answers the same")

	_, ok = w.poll("")
	assert.False(t, ok)
	assert.Equal(t, "cut_off", w.ended(turn.Run))
}

func TestGivenWork_WhatNeverBeginsIsSetAsideAfterThree(t *testing.T) {
	w := newStartWorld(t, "startaside", botrun.Limits{})
	w.give(w.ada)
	var runs []string
	for attempt := 1; attempt <= botrun.GivenAttempts; attempt++ {
		turn, ok := w.poll("")
		require.True(t, ok)
		assert.Equal(t, attempt, turn.Attempt)
		runs = append(runs, turn.Run)
	}
	_, ok := w.poll("")
	assert.False(t, ok)
	assert.Equal(t, []string{"not_begun", "not_begun", "set_aside"},
		[]string{w.ended(runs[0]), w.ended(runs[1]), w.ended(runs[2])})
}

func TestGivenWork_OneForbiddenSinceTheHandOutStopsTheBeginning(t *testing.T) {
	w := newStartWorld(t, "startforbid", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)
	w.refused[w.ada.ID] = true
	assert.True(t, w.begin(turn).Stop)
	_, ok = w.poll("")
	assert.False(t, ok, "and it is not handed out again")
	assert.Equal(t, 1, w.waiting(), "what it was for waits")
}

// chats is the chat turns of the bot, and post a message ada typed to it.
func (w startWorld) chats() *chatpg.Store { return chatpg.New(w.pool, keySpace(w.t, w.pool)) }

func (w startWorld) post() {
	w.t.Helper()
	_, err := w.chats().Post(w.by(w.ada), w.org, w.ada.ID, false, chat.Draft{To: w.bot.String(), Body: "ping"})
	require.NoError(w.t, err)
}

func TestGivenWork_APersonsTurnGoesFirstUnlessGivenWorkWaitedLong(t *testing.T) {
	w := newStartWorld(t, "startorder", botrun.Limits{})
	w.give(w.ada)
	w.post()
	first, ok := w.poll("")
	require.True(t, ok)
	require.NotEqual(t, chat.KindGiven, first.Kind)
	second, ok := w.poll(first.Cursor)
	require.True(t, ok)
	require.Equal(t, chat.KindGiven, second.Kind)

	// It has no lease left, and waited past the half hour.
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now(), created_at = now() - interval '31 minutes'
		WHERE kind = 'given'`)
	w.post()
	next, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, second.ID, next.ID)
}

func TestGivenWork_AProcessThatTakesNoneIsHandedNoneThereAlreadyIs(t *testing.T) {
	w := newStartWorld(t, "startold", botrun.Limits{})
	w.give(w.ada)
	_, ok := w.poll("")
	require.True(t, ok)
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now()`)

	_, ok = w.pollAs("")
	assert.False(t, ok)
}

func TestGivenWork_ADeeperChainOrASuspendedAskerWaits(t *testing.T) {
	for name, hold := range map[string]func(w startWorld){
		"too deep": func(w startWorld) {
			execSQL(w.t, w.pool, `UPDATE task_changes SET depth = $1`, botrun.MaxDepth+1)
		},
		"who asked is suspended": func(w startWorld) {
			cara, err := grn.Parse(w.cara.ID)
			require.NoError(w.t, err)
			_, err = w.orgs.SuspendMember(w.t.Context(), w.org, cara, "")
			require.NoError(w.t, err)
		},
		"only bots that nobody owns asked": func(w startWorld) {
			var instance string
			require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT instance_grn FROM placed_bots WHERE grn = $1`,
				w.bot.String()).Scan(&instance))
			at, err := grn.Parse(instance)
			require.NoError(w.t, err)
			other := declareClusterBot(w.t, w.registrationWorld, at, "decl-startwait-other").String()
			execSQL(w.t, w.pool, `UPDATE task_changes SET by_grn = $1, asked_for = ARRAY[$1]`, other)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t, "startwait", botrun.Limits{})
			w.give(w.cara)
			hold(w)
			_, ok := w.poll("")
			assert.False(t, ok)
			assert.Equal(t, 1, w.waiting())
		})
	}
}

func TestGivenWork_EachAttemptIsAStart(t *testing.T) {
	w := newStartWorld(t, "startretry", botrun.Limits{})
	w.give(w.ada)
	_, ok := w.poll("")
	require.True(t, ok)

	w.work = givenwork.New(botrunpg.New(w.pool), w.tasks, botrun.Limits{Asker: 1})
	_, ok = w.poll("")
	assert.False(t, ok)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs`))

	w.work = givenwork.New(botrunpg.New(w.pool), w.tasks, botrun.Limits{})
	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, 2, turn.Attempt)
}

// Whoever writes to the task holds its row, and a hand-out waits for the
// write so that who asked is read with it.
func TestGivenWork_AHandOutWaitsForAWriteOfItsTask(t *testing.T) {
	for name, handed := range map[string]bool{"the first": false, "another attempt": true} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t, "startlock", botrun.Limits{})
			made := w.give(w.ada)
			if handed {
				_, ok := w.poll("")
				require.True(t, ok)
			}
			tx, err := w.pool.Begin(t.Context())
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			_, err = tx.Exec(t.Context(), `SELECT 1 FROM tasks WHERE id = $1 FOR UPDATE`, made.ID)
			require.NoError(t, err)

			done := make(chan bool, 1)
			go func() {
				_, err := chat.PollTurn(t.Context(), w.chats(), w.bot, "key", "", 0, chat.TurnPollInterval,
					admitAll, w.work.Of(w.org, w.bot, "key", w.may))
				done <- err == nil
			}()
			select {
			case <-done:
				t.Fatal("it was handed out over a write in flight")
			case <-time.After(500 * time.Millisecond):
			}
			require.NoError(t, tx.Rollback(t.Context()))
			assert.True(t, <-done)
		})
	}
}

func TestGivenWork_WhatRunsLongIsTold(t *testing.T) {
	w := newStartWorld(t, "startlong", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)
	require.False(t, w.begin(turn).Stop)

	require.NoError(t, botrunpg.New(w.pool).EndQuiet(t.Context()))
	assert.False(t, w.begin(turn).Stop)
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET begun_at = now() - interval '61 minutes'`)
	require.NoError(t, botrunpg.New(w.pool).EndQuiet(t.Context()))
	assert.True(t, w.begin(turn).Stop)
}

func TestGivenWork_OnlyItsOwnTurnsAreBegunAndAnswered(t *testing.T) {
	w := newStartWorld(t, "startanswered", botrun.Limits{})
	w.post()
	typed, ok := w.poll("")
	require.True(t, ok)
	_, err := w.work.Begin(t.Context(), w.org, w.bot, typed.ID, typed.Cursor, w.may)
	assert.ErrorIs(t, err, botrun.ErrTyped)
	assert.ErrorIs(t, w.work.Answered(t.Context(), w.bot, typed.ID, typed.Cursor), botrun.ErrNotFound)

	w.give(w.ada)
	turn, ok := w.poll(typed.Cursor)
	require.True(t, ok)
	require.False(t, w.begin(turn).Stop)
	require.NoError(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor))
	assert.Equal(t, "done", w.ended(turn.Run))
}

func TestGivenWork_TheEndOfWorkItGaveStartsItForThoseItGaveItFor(t *testing.T) {
	w := newStartWorld(t, "startend", botrun.Limits{})
	w.give(w.ada)
	first, ok := w.poll("")
	require.True(t, ok)
	require.False(t, w.begin(first).Stop)
	as := w.as
	as.Run = first.Run
	passed, err := w.tasks.Make(w.by(as), w.org, as, task.Draft{
		ID: uuid.NewString(), Title: "Count the crates", Text: "Those too.", Assignee: w.bob.ID,
	})
	require.NoError(t, err)
	w.step(w.bob, passed, task.Step{Move: rules.MoveFinish})

	w.refused[w.bob.ID] = true
	_, ok = w.poll(first.Cursor)
	require.False(t, ok, "who finished must be one who may start the bot")
	delete(w.refused, w.bob.ID)
	w.again()

	next, ok := w.poll("")
	require.True(t, ok)
	assert.Contains(t, next.Body, passed.ID)
	// Who finished is asked of, and does not count among who asked.
	var asked []string
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT array_agg(who_grn) FROM bot_run_askers WHERE run_id = $1`, next.Run).Scan(&asked))
	assert.Equal(t, []string{w.ada.ID}, asked)
}

func TestGivenWork_ACommentThatCallsTheBotStartsIt(t *testing.T) {
	w := newStartWorld(t, "startcalled", botrun.Limits{})
	made, err := w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count the parcels", Assignee: w.bob.ID,
	})
	require.NoError(t, err)
	_, err = w.tasks.SetReaders(w.by(w.ada), w.org, w.ada, made.ID, []string{w.bot.String()}, made.Version)
	require.NoError(t, err)
	w.comment(w.ada, made.ID, "[the bot](person:"+w.bot.String()+") what do you make of it?")

	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Contains(t, turn.Body, "1 comment on the task "+made.ID)
}

// A write of a bot in no run says for nobody, and what follows on it
// waits though a person wrote too.
func TestGivenWork_WorkOfABotThatDoesNotSayForWhomWaits(t *testing.T) {
	w := newStartWorld(t, "startunknown", botrun.Limits{})
	passed, err := w.tasks.Make(w.by(w.as), w.org, w.as, task.Draft{
		ID: uuid.NewString(), Title: "Count the crates", Assignee: w.bob.ID,
	})
	require.NoError(t, err)
	w.step(w.bob, passed, task.Step{Move: rules.MoveFinish})

	_, ok := w.poll("")
	assert.False(t, ok)
	assert.Equal(t, 1, w.waiting())
}
