package integration_test

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// askedWorld is a row world with a bot of cara's, and runs of it on ada's
// task for bob.
type askedWorld struct {
	rowWorld
	t    *testing.T
	bot  task.Actor
	made task.State
	// asked is whom each write asked whether they may start the bot, and
	// refused are those who may not.
	asked, refused *[]string
}

func newAskedWorld(t *testing.T, name string) askedWorld {
	t.Helper()
	w := askedWorld{rowWorld: newRowWorld(t, name), t: t, asked: new([]string), refused: new([]string)}
	requested, err := w.store.Request(t.Context(), w.org, grnOf("user", name+"-cara"), offer)
	require.NoError(t, err)
	_, err = w.store.Approve(t.Context(), requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	w.bot = task.Actor{ID: requested.GRN.String(), Bot: true, Owner: w.cara.ID, Messages: true}
	starts := func(_ context.Context, _ string, who []string) (bool, error) {
		*w.asked = append(*w.asked, who...)
		return !slices.ContainsFunc(who, func(one string) bool { return slices.Contains(*w.refused, one) }), nil
	}
	w.ada.Starts, w.bob.Starts, w.bot.Starts = starts, starts, starts
	w.made = w.given(t, w.bob.ID)
	return w
}

// run is a run of the bot that who asked for, on the task id, or on none.
func (w askedWorld) run(id string, who ...string) string {
	w.t.Helper()
	var run string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id)
		VALUES ($1, $2, 'given', NULLIF($3, '')::uuid) RETURNING id::text`, w.org.String(), w.bot.ID, id).Scan(&run))
	for _, one := range who {
		execSQL(w.t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run, one)
	}
	return run
}

// askers are who asked for the run, and whether it was told to stop and
// is over already.
func (w askedWorld) askers(run string) (who []string, stopped, over bool) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT
		ARRAY(SELECT who_grn FROM bot_run_askers WHERE run_id = r.id ORDER BY who_grn),
		r.stop_at IS NOT NULL, coalesce(r.stop_at <= now() - interval '30 seconds', false)
		FROM bot_runs r WHERE r.id = $1`, run).Scan(&who, &stopped, &over))
	return who, stopped, over
}

func (w *askedWorld) retitle(by task.Actor, title string) {
	w.t.Helper()
	cur, err := w.tasks.Read(w.t.Context(), w.org, w.ada.ID, w.made.ID)
	require.NoError(w.t, err)
	w.made, err = w.tasks.Edit(w.t.Context(), w.org, by, w.made.ID, task.Edit{Version: cur.Version, Title: &title})
	require.NoError(w.t, err)
}

// kept is who the latest change row says a write was made for.
func (w askedWorld) kept() []string {
	w.t.Helper()
	var who []string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT asked_for FROM task_changes
		WHERE task_id = $1 ORDER BY version DESC LIMIT 1`, w.made.ID).Scan(&who))
	return who
}

func sorted(who ...string) []string { slices.Sort(who); return who }

// Who words a task or gives it has asked each run on it for something.
func TestTaskAskers_AWriteOfTheWordsAddsItsWriterToTheRunsOnTheTask(t *testing.T) {
	w := newAskedWorld(t, "askedadd")
	on := w.run(w.made.ID, w.ada.ID)
	other := w.run(w.given(t, w.bob.ID).ID, w.ada.ID)
	none := w.run("", w.ada.ID)

	_, err := w.tasks.Comment(t.Context(), w.org, w.bob, w.made.ID, uuid.NewString(), "By noon.")
	require.NoError(t, err)
	who, _, _ := w.askers(on)
	assert.Equal(t, []string{w.ada.ID}, who, "a comment is material")
	w.made = w.move(t, w.bob, w.made, task.Step{Move: rules.MoveTake})
	who, _, _ = w.askers(on)
	assert.Equal(t, []string{w.ada.ID}, who, "taking it gives it to nobody")

	w.retitle(w.bob, "Count the boxes")
	who, stopped, _ := w.askers(on)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID), who)
	assert.False(t, stopped)
	assert.Equal(t, []string{w.bob.ID}, *w.asked)
	for _, run := range []string{other, none} {
		who, _, _ = w.askers(run)
		assert.Equal(t, []string{w.ada.ID}, who, "a run on another thing takes nobody in")
	}
}

func TestTaskAskers_GivingATaskAddsTheGiver(t *testing.T) {
	w := newAskedWorld(t, "askedgive")
	on := w.run(w.made.ID, w.ada.ID)
	w.move(t, w.bob, w.made, task.Step{Move: rules.MoveAssign, To: w.cara.ID})
	who, _, _ := w.askers(on)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID), who)
}

func TestTaskAskers_AnAnswerAddsWhoAnswered(t *testing.T) {
	w := newAskedWorld(t, "askedanswer")
	w.made = w.move(t, w.bob, w.made, task.Step{Move: rules.MoveAsk, To: w.ada.ID, Ask: &rules.Question{Text: "Where?"}})
	on := w.run(w.made.ID, w.bob.ID)
	_, err := w.tasks.Answer(t.Context(), w.org, w.ada, w.made.ID, w.made.Questions[0].ID, nil, nil, "Here")
	require.NoError(t, err)
	who, _, _ := w.askers(on)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID), who)
}

func TestTaskAskers_ARunIsStoppedForOneWhoMayNotStartTheBot(t *testing.T) {
	w := newAskedWorld(t, "askedrefused")
	on := w.run(w.made.ID, w.ada.ID)
	*w.refused = []string{w.bob.ID}
	w.retitle(w.bob, "Count the boxes")
	who, stopped, over := w.askers(on)
	assert.True(t, stopped)
	assert.False(t, over, "it is told to stop")
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID), who, "and is asked of them while it stands")

	again := w.run(w.made.ID, w.ada.ID)
	w.bob.Starts = nil
	w.retitle(w.bob, "Count the crates")
	_, stopped, _ = w.askers(again)
	assert.True(t, stopped, "a caller that cannot tell lets nobody")
}

func TestTaskAskers_ARunIsStoppedPastTwentyWhoAsked(t *testing.T) {
	w := newAskedWorld(t, "askedmany")
	others := func(n int) []string {
		who := make([]string, n)
		for i := range who {
			who[i] = grnOf("user", "askedmany-"+strconv.Itoa(i)).String()
		}
		return who
	}
	room := w.run(w.made.ID, others(botrun.MaxAskers-1)...)
	full := w.run(w.made.ID, others(botrun.MaxAskers)...)
	w.retitle(w.bob, "Count the boxes")
	_, stopped, _ := w.askers(room)
	assert.False(t, stopped, "the twentieth")
	_, stopped, _ = w.askers(full)
	assert.True(t, stopped, "the twenty-first")
}

// A bot's write is made for it, its owner and who asked in its run.
func TestTaskAskers_ABotsWriteIsForWhoAskedInItsRun(t *testing.T) {
	w := newAskedWorld(t, "askedbot")
	w.made = w.move(t, w.ada, w.made, task.Step{Move: rules.MoveAssign, To: w.bot.ID})
	assert.Empty(t, w.kept(), "a person's write is for them, which the writer says")

	writing := w.bot
	writing.Run = w.run("", w.ada.ID, w.bob.ID)
	on := w.run(w.made.ID, w.ada.ID)
	w.retitle(writing, "Count the boxes")
	everybody := sorted(w.ada.ID, w.bob.ID, w.cara.ID, w.bot.ID)
	assert.Equal(t, everybody, w.kept())
	who, stopped, _ := w.askers(on)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID, w.cara.ID), who, "the run's own bot is asked already")
	assert.False(t, stopped)

	// The same bot in a run others asked for writes again: the two are not
	// kept as one.
	writing.Run = w.run("", w.cara.ID)
	w.retitle(writing, "Count the crates")
	assert.Equal(t, sorted(w.cara.ID, w.bot.ID), w.kept())
	var rows int
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT count(*) FROM task_changes
		WHERE task_id = $1 AND by_grn = $2`, w.made.ID, w.bot.ID).Scan(&rows))
	assert.Equal(t, 2, rows)
}

// What an errand writes is asked for by its owner and its bot, whose
// words they are.
func TestTaskAskers_AnErrandsWriteIsForItsOwnerAndItsBot(t *testing.T) {
	w := newAskedWorld(t, "askederrand")
	on := w.run(w.made.ID, w.bob.ID)
	errand := grnOf("registered-bot", "askederrand-desk").String()
	writing := w.ada
	writing.Under = &task.ErrandWord{Owner: w.ada.ID, Bot: errand, ID: uuid.NewString()}

	w.retitle(writing, "Count the boxes")

	assert.Equal(t, sorted(w.ada.ID, errand), w.kept())
	who, _, _ := w.askers(on)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID, errand), who)
}

func TestTaskAskers_AWriterWhoAskedIsNotKnownEndsTheRunsAtOnce(t *testing.T) {
	w := newAskedWorld(t, "askedunknown")
	w.made = w.move(t, w.ada, w.made, task.Step{Move: rules.MoveAssign, To: w.bot.ID})
	// A run of another bot says nothing of who asked this one.
	others := w.run("", w.bob.ID)
	execSQL(t, w.pool, `UPDATE bot_runs SET bot_grn = bot_grn || '-other' WHERE id = $1`, others)
	for _, named := range []string{"", w.run(""), others} {
		on := w.run(w.made.ID, w.ada.ID)
		writing := w.bot
		writing.Run = named
		w.retitle(writing, "Count "+uuid.NewString())
		_, _, over := w.askers(on)
		assert.True(t, over, "run %q", named)
		assert.Empty(t, w.kept())
	}
}

// One who confirmed a task saw that version of it.
func TestTaskConfirm_APartyConfirmsTheVersionTheySaw(t *testing.T) {
	ctx := context.Background()
	w := newAskedWorld(t, "confirm")
	w.made = w.move(t, w.ada, w.made, task.Step{Move: rules.MoveAssign, To: w.bot.ID})
	var chatted []string
	may := true
	chats := func(_ context.Context, bot string) (bool, error) {
		chatted = append(chatted, bot)
		return may, nil
	}
	confirm := func(by task.Actor, version int64) error {
		_, err := w.tasks.Confirm(ctx, w.org, by, w.made.ID, version, chats)
		return err
	}
	confirmed := func() (by string, version int64) {
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT coalesce(confirmed_by, ''), coalesce(confirmed_version, 0)
			FROM tasks WHERE id = $1`, w.made.ID).Scan(&by, &version))
		return by, version
	}
	version := w.made.Version

	assert.ErrorIs(t, confirm(w.cara, version), rules.ErrParty, "an owner of its bot reads it and is no party")
	assert.ErrorIs(t, confirm(w.bot, version), rules.ErrParty, "a bot asks for its own work by no confirming")
	assert.ErrorIs(t, confirm(w.ada, version-1), rules.ErrChanged)
	may = false
	assert.ErrorIs(t, confirm(w.ada, version), task.ErrNoAsker)
	by, _ := confirmed()
	assert.Empty(t, by, "a refusal keeps nothing")

	may = true
	require.NoError(t, confirm(w.ada, version))
	assert.Equal(t, w.bot.ID, chatted[len(chatted)-1])
	by, at := confirmed()
	assert.Equal(t, w.ada.ID, by)
	assert.Equal(t, version, at)

	w.retitle(w.ada, "Count the boxes")
	may = false
	require.NoError(t, confirm(w.ada, version), "what they confirmed before is answered as it is")
	_, at = confirmed()
	assert.Equal(t, version, at)
	assert.ErrorIs(t, confirm(w.ada, w.made.Version), task.ErrNoAsker)
}

func TestTaskConfirm_ByAPersonsSessionOverHTTP(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	id := uuid.NewString()
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{"id": id, "title": "Count"})
	require.Equal(t, http.StatusCreated, status, made)
	confirm := orgTasks + "/" + id + "/confirm"

	status, _, body := h.do("bob", http.MethodPost, confirm, map[string]any{"version": 1})
	assert.Equal(t, http.StatusNotFound, status, body)
	status, _, body = h.do("eve", http.MethodPost, confirm, map[string]any{"version": 1})
	assert.Equal(t, http.StatusForbidden, status, body)
	status, _, body = h.do("ada", http.MethodPost, confirm, map[string]any{"version": 2})
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Equal(t, "task.changed", body["reason"], body)
	status, _, body = h.do("ada", http.MethodPost, confirm, map[string]any{"version": 1})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, id, body["id"])
}

// Who reopens a task, or asks in it, writes to it while a bot is on it.
func TestTaskAskers_ReopeningAndAskingAddWhoDidIt(t *testing.T) {
	w := newAskedWorld(t, "askedreopen")
	asked := w.run(w.made.ID, w.ada.ID)
	w.made = w.move(t, w.bob, w.made, task.Step{Move: rules.MoveAsk, To: w.ada.ID, Ask: &rules.Question{Text: "Where?"}})
	who, _, _ := w.askers(asked)
	assert.Equal(t, sorted(w.ada.ID, w.bob.ID), who)

	done := w.given(t, w.bob.ID)
	done = w.move(t, w.bob, done, task.Step{Move: rules.MoveFinish})
	reopened := w.run(done.ID, w.cara.ID)
	w.move(t, w.ada, done, task.Step{Move: rules.MoveReopen})
	who, _, _ = w.askers(reopened)
	assert.Equal(t, sorted(w.ada.ID, w.cara.ID), who)
}

// A run on a real task that was cut off, and what begins in its place.
func cutRun(t *testing.T, w askedWorld) (botrun.Holder, botrun.Beginning) {
	t.Helper()
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(t.Context(), w.org.Identifier, &authn.Session{
		User: grnOf("user", w.org.Identifier+"-cara"), CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(time.Hour), Kind: authn.SessionBrowser,
	}))
	var session string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id::text FROM sessions WHERE user_grn = $1`,
		grnOf("user", w.org.Identifier+"-cara").String()).Scan(&session))
	bot, err := grn.Parse(w.bot.ID)
	require.NoError(t, err)
	runs := botrunpg.New(w.pool)
	b := botrun.Beginning{Org: w.org, Bot: bot, Owner: grnOf("user", w.org.Identifier+"-cara"),
		Session: session, Request: uuid.NewString()}
	before, err := runs.Begin(t.Context(), b)
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE bot_runs SET task_id = $2, ended_at = now(), ended = 'cut_off' WHERE id = $1`,
		before.ID, w.made.ID)
	b.After, b.Request = before.ID, uuid.NewString()
	return runs, b
}

// Who words the task between a run's being cut off and another's going on
// in its place asked for that one.
func TestTaskAskers_AWriteAfterARunWasCutOffCountsForWhatGoesOn(t *testing.T) {
	w := newAskedWorld(t, "askedcut")
	runs, next := cutRun(t, w)

	w.retitle(w.bob, "Count the boxes")

	made, err := runs.Begin(t.Context(), next)
	require.NoError(t, err)
	who, _, _ := w.askers(made.ID)
	assert.Equal(t, sorted(w.cara.ID, w.bob.ID), who)
}

func TestTaskAskers_NothingGoesOnFromARunCutOffThatAWriteStopped(t *testing.T) {
	w := newAskedWorld(t, "askedcutstop")
	runs, next := cutRun(t, w)
	*w.refused = []string{w.bob.ID}

	w.retitle(w.bob, "Count the boxes")

	_, err := runs.Begin(t.Context(), next)
	assert.ErrorIs(t, err, botrun.ErrState)
}

func TestTaskAskers_NothingGoesOnWithMoreThanTwentyWhoAsked(t *testing.T) {
	w := newAskedWorld(t, "askedcutmany")
	runs, next := cutRun(t, w)
	// Twenty beside the owner, who asks for the run that goes on.
	execSQL(t, w.pool, `DELETE FROM bot_run_askers WHERE run_id = $1`, next.After)
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn)
		SELECT $1, 'grn:root/iam/user/many-' || n FROM generate_series(1, $2::int) n`, next.After, botrun.MaxAskers)

	_, err := runs.Begin(t.Context(), next)
	assert.ErrorIs(t, err, botrun.ErrState)
}

// Going on from a run waits for a write of its task that is under way.
func TestTaskAskers_GoingOnWaitsForAWriteOfTheTask(t *testing.T) {
	w := newAskedWorld(t, "askedcutwait")
	runs, next := cutRun(t, w)
	write, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = write.Rollback(context.Background()) }()
	_, err = write.Exec(t.Context(), `SELECT 1 FROM tasks WHERE id = $1 FOR UPDATE`, w.made.ID)
	require.NoError(t, err)

	began := make(chan error, 1)
	go func() {
		_, err := runs.Begin(t.Context(), next)
		began <- err
	}()
	select {
	case err := <-began:
		t.Fatalf("it did not wait for the write: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	require.NoError(t, write.Commit(t.Context()))
	require.NoError(t, <-began)
}
