package integration_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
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
	// turns is the turns' store with the switches, as serve machine
	// wires it.
	turns    *botrunpg.Store
	switches *botswitchpg.Store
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
	w.switches = botswitchpg.New(w.pool)
	holds := func(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, bot grn.GRN) (bool, error) {
		held, err := w.switches.Held(ctx, tx, keys, org, bot)
		return held != botswitch.HeldNone, err
	}
	w.turns = botrunpg.New(w.pool).WithHolds(keySpace(t, w.pool), holds)
	w.tasks = w.tasks.WithHolds(holds)
	w.declare(`"apiKey"`)
	w.work = givenwork.New(w.turns, w.tasks, limits)
	return w
}

// declare writes how the bot's declaration signs in, auth being JSON.
func (w startWorld) declare(auth string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_declarations SET object = jsonb_build_object(
		'apiVersion', 'bot.garam.sh/v1alpha1', 'kind', 'Bot',
		'metadata', jsonb_build_object('name', id, 'namespace', namespace),
		'spec', jsonb_build_object('persona', jsonb_build_object('role', 'Reviewer'),
			'agent', jsonb_build_object('harness', 'claude-code', 'auth', $2::jsonb))) WHERE id = $1`,
		w.bot.Identifier, auth)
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
		"its switch is off": func(w *startWorld) {
			require.NoError(w.t, w.switches.SetBot(w.t.Context(), w.org, w.bot, false, grnOf("user", "startnot-ada")))
		},
		"the organization's switch is off": func(w *startWorld) {
			require.NoError(w.t, w.switches.SetOrg(w.t.Context(), w.org, false, grnOf("user", "startnot-ada")))
		},
		"it is on a subscription":       func(w *startWorld) { w.declare(`"subscription"`) },
		"its declaration does not read": func(w *startWorld) { w.declare(`7`) },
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

	_, err := w.tasks.Answer(w.by(w.ada), w.org, w.ada, made.ID, asked.Questions[0].ID, nil, nil, "The top one.")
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
	made := w.give(w.ada)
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
	// What a bot may read of its own task is judged by this column.
	assert.Equal(t, botrun.GivenAttempts, w.count(`SELECT count(*) FROM bot_runs WHERE task_id = $1`, made.ID),
		"the run of every hand-out names its task")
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
			if handed {
				// The organization is held before the task is waited for,
				// as a deletion of it takes the two.
				_, err = w.pool.Exec(t.Context(), `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE NOWAIT`, w.org.String())
				assert.Error(t, err)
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
	assert.ErrorIs(t, w.work.Answered(t.Context(), w.bot, typed.ID, typed.Cursor, "", false), botrun.ErrNotFound)

	w.give(w.ada)
	turn, ok := w.poll(typed.Cursor)
	require.True(t, ok)
	require.False(t, w.begin(turn).Stop)
	require.NoError(t, w.work.Answered(t.Context(), w.bot, turn.ID, turn.Cursor, "", false))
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

// A switch is asked in the transaction of every way in, so that one
// that starts to hold after a poll looked still holds.
func TestGivenWork_ASwitchHoldsAtEveryWayIn(t *testing.T) {
	w := newStartWorld(t, "startheld", botrun.Limits{})
	w.give(w.ada)
	found, err := w.tasks.Waiting(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	require.Len(t, found, 1)
	// A change of the declaration stops nothing that is in hand, which
	// leaves each way in to ask for itself.
	w.declare(`"subscription"`)
	err = w.tasks.Start(t.Context(), w.org, w.bot, found[0], botrun.DefaultLimits)
	assert.ErrorIs(t, err, botrun.ErrState)
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs`))

	w.declare(`"apiKey"`)
	turn, ok := w.poll("")
	require.True(t, ok)
	w.declare(`"subscription"`)
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now() - interval '1 minute'`)
	_, err = w.turns.Claim(t.Context(), w.bot, botrun.KindGiven, "key", chat.TurnLease, 0, botrun.DefaultLimits)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound), "%v", err)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs`), "no hand-out, and no run for one")

	assert.True(t, w.begin(turn).Stop)
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns WHERE begun_at IS NOT NULL`))
}

// adaGRN is ada's name, who turns the switches.
func (w startWorld) adaGRN() grn.GRN {
	w.t.Helper()
	got, err := grn.Parse(w.ada.ID)
	require.NoError(w.t, err)
	return got
}

// expire has the lease of every turn of given work run out, so that the
// next claim is another hand-out.
func (w startWorld) expire() {
	execSQL(w.t, w.pool, `UPDATE bot_chat_turns SET claim_expires_at = now() - interval '1 minute' WHERE kind = 'given'`)
}

// claim is a hand-out of a turn there already is, and of nothing new.
func (w startWorld) claim() error {
	_, err := w.turns.Claim(w.t.Context(), w.bot, botrun.KindGiven, "key", chat.TurnLease, 0, botrun.DefaultLimits)
	return err
}

func TestGivenWork_WhatGaramStoppedIsNotBroughtBack(t *testing.T) {
	for name, hold := range map[string]string{
		"its run was told to stop": `UPDATE bot_runs SET stop_at = now()`,
		"the task took a mark":     `UPDATE tasks SET outside = true`,
		"the task lost its mark":   `UPDATE tasks SET outside = NULL`,
		"the task was written":     `UPDATE tasks SET version = version + 1`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t, "startgone", botrun.Limits{})
			w.give(w.ada)
			_, ok := w.poll("")
			require.True(t, ok)
			execSQL(t, w.pool, hold)
			w.expire()

			assert.True(t, errorx.IsKind(w.claim(), errorx.KindNotFound))
			assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns`))
			assert.Equal(t, 1, w.waiting(), "what it was for waits to be weighed")
		})
	}
	t.Run("a run told to stop does not begin", func(t *testing.T) {
		w := newStartWorld(t, "startgone", botrun.Limits{})
		w.give(w.ada)
		turn, ok := w.poll("")
		require.True(t, ok)
		execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now()`)
		assert.True(t, w.begin(turn).Stop)
		assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns WHERE begun_at IS NOT NULL`))
	})
}

func TestGivenWork_WhatASwitchStopsBeforeItBeginsIsKept(t *testing.T) {
	w := newStartWorld(t, "startkept", botrun.Limits{})
	w.give(w.ada)
	_, ok := w.poll("")
	require.True(t, ok)
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
	require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))
	assert.Equal(t, 1, w.waiting())
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns`))

	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.adaGRN()))
	w.again()
	turn, ok := w.poll("")
	require.True(t, ok, "the switch back on, it is handed out again")

	require.False(t, w.begin(turn).Stop)
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns WHERE stopped_at IS NOT NULL`),
		"what began is stopped")
}

// One who writes to the task of a run in hand did not ask for it from the
// start, and does not go on with what it read.
func TestGivenWork_OneWhoWroteMidwayDoesNotGoOn(t *testing.T) {
	w := newStartWorld(t, "startmidway", botrun.Limits{})
	made := w.give(w.ada)
	// cara answers for the task, and may write its due day.
	cur, err := w.tasks.Edit(w.by(w.ada), w.org, w.ada, made.ID,
		task.Edit{Version: made.Version, Accountable: &w.cara.ID})
	require.NoError(t, err)
	first, ok := w.poll("")
	require.True(t, ok)
	require.False(t, w.begin(first).Stop)

	midway := `SELECT count(*) FROM bot_run_askers WHERE run_id = $1 AND who_grn = $2 AND added_midway`
	cur, err = w.tasks.Read(t.Context(), w.org, w.cara.ID, made.ID)
	require.NoError(t, err)
	due := "2027-03-01"
	_, err = w.tasks.Edit(w.by(w.cara), w.org, w.cara, made.ID, task.Edit{Version: cur.Version, Due: &due})
	require.NoError(t, err)
	require.Equal(t, 1, w.count(midway, first.Run, w.cara.ID))
	require.NoError(t, w.work.Answered(t.Context(), w.bot, first.ID, first.Cursor, "", false))
	w.comment(w.cara, made.ID, "And what did you read?")

	next, ok := w.poll(first.Cursor)
	require.True(t, ok)
	assert.NotEqual(t, first.Context, next.Context)
	assert.False(t, next.Continued)
}

func TestGivenWork_AnotherAttemptKeepsWhoWroteMidway(t *testing.T) {
	w := newStartWorld(t, "startcopy", botrun.Limits{})
	w.give(w.ada)
	_, ok := w.poll("")
	require.True(t, ok)
	// A write moves the task, which takes the turn back instead.
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway)
		SELECT id, $1, true FROM bot_runs`, w.cara.ID)
	w.expire()

	second, ok := w.poll("")
	require.True(t, ok)
	require.Equal(t, 2, second.Attempt)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_run_askers
		WHERE run_id = $1 AND who_grn = $2 AND added_midway`, second.Run, w.cara.ID))
}

func TestGivenWork_WhatThePolicyServiceDoesNotAnswerSpendsNoAttempt(t *testing.T) {
	w := newStartWorld(t, "startdown", botrun.Limits{})
	w.give(w.ada)
	_, ok := w.poll("")
	require.True(t, ok)
	w.expire()

	down := errors.New("no answer")
	of := w.work.Of(w.org, w.bot, "key", func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		return false, down
	})
	_, err := of.Next(t.Context(), 0)
	require.ErrorIs(t, err, down)
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs`))
	assert.Equal(t, 1, w.waiting())

	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, 1, turn.Attempt)
}

func TestGivenWork_OneTaskThatFailsKeepsNoOtherFromStarting(t *testing.T) {
	w := newStartWorld(t, "startbroken", botrun.Limits{})
	made := w.give(w.cara)
	good := w.give(w.ada)
	of := w.work.Of(w.org, w.bot, "key", func(_ context.Context, who, _ grn.GRN) (bool, error) {
		if who.String() == w.cara.ID {
			return false, errors.New("no answer for " + made.ID)
		}
		return true, nil
	})

	turn, err := of.Next(t.Context(), 0)
	require.NoError(t, err)
	assert.Contains(t, turn.Body, good.ID)
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM inbox_rows WHERE weigh_after IS NOT NULL`))
}

func TestGivenWork_OnlyAClaimThatHoldsAndDidNotBeginIsTakenBack(t *testing.T) {
	w := newStartWorld(t, "starttakeback", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)

	require.NoError(t, w.turns.TakeBack(t.Context(), w.bot, turn.ID, uuid.NewString()))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs`), "another's claim")

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET stopped_at = now()`)
	require.NoError(t, w.turns.TakeBack(t.Context(), w.bot, turn.ID, turn.Cursor))
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.adaGRN()))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_chat_turns`), "what a person stopped")
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.adaGRN()))
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET stopped_at = NULL`)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = NULL, ended_at = NULL, ended = NULL`)

	require.False(t, w.begin(turn).Stop)
	require.NoError(t, w.turns.TakeBack(t.Context(), w.bot, turn.ID, turn.Cursor))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs`), "what began")
	assert.Zero(t, w.waiting())
}

func TestGivenWork_ABotSwitchedOffIsNobodyWhoAsks(t *testing.T) {
	w := newStartWorld(t, "startoffby", botrun.Limits{})
	var instance string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT instance_grn FROM placed_bots WHERE grn = $1`,
		w.bot.String()).Scan(&instance))
	at, err := grn.Parse(instance)
	require.NoError(t, err)
	other := declareClusterBot(t, w.registrationWorld, at, "decl-startoffby-other")
	w.give(w.cara)
	execSQL(t, w.pool, `UPDATE task_changes SET by_grn = $1, asked_for = ARRAY[$2]`, other.String(), w.cara.ID)
	// Its owner's switch.
	execSQL(t, w.pool, `INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`, other.String(), w.org.String())

	active, err := w.tasks.Active(t.Context(), w.org, []string{other.String()})
	require.NoError(t, err)
	assert.False(t, active)
	found, err := w.tasks.Waiting(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	assert.Empty(t, found)
	_, ok := w.poll("")
	assert.False(t, ok)
	assert.Equal(t, 1, w.waiting())
}

// The policy service is asked with no lock held, and the turn begins
// only where who asked are still those it was asked of.
func TestGivenWork_ABeginningAsksOutsideItsTransaction(t *testing.T) {
	w := newStartWorld(t, "startasks", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)

	got, err := w.work.Begin(t.Context(), w.org, w.bot, turn.ID, turn.Cursor,
		func(ctx context.Context, _, _ grn.GRN) (bool, error) {
			_, err := w.pool.Exec(ctx, `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE NOWAIT`, w.org.String())
			assert.NoError(t, err)
			execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway)
				SELECT id, $1, true FROM bot_runs ON CONFLICT DO NOTHING`, w.cara.ID)
			return true, nil
		})
	require.NoError(t, err)
	assert.True(t, got.Stop)
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_chat_turns WHERE begun_at IS NOT NULL`))
}

// A start holds the organization before it waits for the task.
func TestGivenWork_AStartTakesTheOrganizationBeforeTheTask(t *testing.T) {
	w := newStartWorld(t, "startfirst", botrun.Limits{})
	made := w.give(w.ada)
	found, err := w.tasks.Waiting(t.Context(), w.org, w.bot)
	require.NoError(t, err)
	require.Len(t, found, 1)
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), `SELECT 1 FROM tasks WHERE id = $1 FOR UPDATE`, made.ID)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- w.tasks.Start(context.Background(), w.org, w.bot, found[0], botrun.DefaultLimits)
	}()
	select {
	case err := <-done:
		t.Fatalf("it did not wait for the task: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	_, err = w.pool.Exec(t.Context(), `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE NOWAIT`, w.org.String())
	assert.Error(t, err)
	require.NoError(t, tx.Rollback(t.Context()))
	assert.NoError(t, <-done)
}
