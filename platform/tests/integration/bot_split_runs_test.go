// Integration tests for runs of given work split from another on a
// person's computer (garam ADR-0505 decision 22).
package integration_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// split asks for a run split from source, with what more holds.
func (w deskWorld) split(source apigen.BotRunHeld, more map[string]any) (int, apigen.BotRunHeld, string) {
	w.t.Helper()
	sent := map[string]any{"id": uuid.NewString(), "splitFrom": source.Run}
	for k, v := range more {
		sent[k] = v
	}
	status, _, held, body := w.beginWith(w.token, sent)
	return status, held, body
}

func (w deskWorld) splitOf(source apigen.BotRunHeld) apigen.BotRunHeld {
	w.t.Helper()
	status, held, body := w.split(source, nil)
	require.Equal(w.t, http.StatusOK, status, body)
	return held
}

// refusedSplit is the status and reason a split from source is refused
// with.
func (w deskWorld) refusedSplit(source apigen.BotRunHeld) [2]any {
	w.t.Helper()
	status, _, body := w.split(source, nil)
	require.NotEqual(w.t, http.StatusOK, status, body)
	return [2]any{status, problemReason(w.t, body)}
}

var notToSplit = [2]any{http.StatusConflict, "bot.run_state"}

// kept is what the store keeps of who a run is for.
type kept struct {
	Outside            bool
	Depth              int
	Task, Conversation string
	Asked              []botrun.Asker
}

func (w deskWorld) kept(run apigen.BotRunHeld) (out kept) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT outside, depth, coalesce(task_id::text, ''), coalesce(conversation::text, '') FROM bot_runs WHERE id = $1`,
		run.Run).Scan(&out.Outside, &out.Depth, &out.Task, &out.Conversation))
	var err error
	out.Asked, err = w.runs.Asked(w.t.Context(), run.Run.String(), w.org, w.bot)
	require.NoError(w.t, err)
	return out
}

func (w deskWorld) stopping(run apigen.BotRunHeld) bool {
	w.t.Helper()
	status, renewed := w.renew(run)
	require.Equal(w.t, http.StatusOK, status)
	return renewed.Stop
}

// working is a run of given work of bob's that cara wrote to since.
func (w deskWorld) working() apigen.BotRunHeld {
	w.t.Helper()
	w.give(w.bob)
	run := w.begin(w.rows()...)
	execSQL(w.t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run.Run, w.cara.ID)
	return run
}

// [safety] Who asked, the mark, the depth and the conversation are those
// kept of the run split from, whatever the request says. A request only
// adds the mark. What a run may use is decided by who asked and the mark,
// so the split run may use no more than its source.
func TestBotSplitRuns_ItIsForWhoTheKeptRunIsFor(t *testing.T) {
	w := newDeskWorld(t, "splitkept", botrun.Limits{})
	source := w.working()
	execSQL(t, w.pool, `UPDATE bot_runs SET depth = 2 WHERE id = $1`, source.Run)
	want := w.kept(source)
	require.Len(t, want.Asked, 2)
	require.False(t, want.Outside)

	status, split, body := w.split(source, map[string]any{
		"askers": []string{w.owner.String()}, "depth": 0, "conversation": uuid.NewString(), "outside": false,
	})
	require.Equal(t, http.StatusOK, status, body)
	assert.NotEqual(t, source.Run, split.Run)
	assert.Equal(t, apigen.BotRunKind(botrun.KindGiven), split.Kind)
	assert.ElementsMatch(t, []string{w.bob.ID, w.cara.ID}, askedOfRun(split))
	assert.Equal(t, source.Conversation, split.Conversation)
	assert.Nil(t, split.Rows, "it takes no row")
	assert.Equal(t, want, w.kept(split))

	// The mark of the source stays whatever is said, and one may be added.
	status, marked, body := w.split(source, map[string]any{"outside": true})
	require.Equal(t, http.StatusOK, status, body)
	assert.True(t, w.kept(marked).Outside)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, source.Run)
	status, still, body := w.split(source, map[string]any{"outside": false})
	require.Equal(t, http.StatusOK, status, body)
	assert.True(t, w.kept(still).Outside)
}

// The same request answers the same run, and one that says another source
// does not.
func TestBotSplitRuns_TheSameRequestMakesOne(t *testing.T) {
	w := newDeskWorld(t, "splitonce", botrun.Limits{})
	source := w.working()
	other := w.splitOf(source)
	id := uuid.NewString()
	status, first, body := w.split(source, map[string]any{"id": id})
	require.Equal(t, http.StatusOK, status, body)
	_, again, body := w.split(source, map[string]any{"id": id})
	assert.Equal(t, first, again, body)
	status, _, body = w.split(other, map[string]any{"id": id})
	assert.Equal(t, http.StatusConflict, status, body)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": id, "owner": true})
	assert.Equal(t, http.StatusConflict, status, body)
	status, _, body = w.split(source, map[string]any{"owner": true})
	assert.Equal(t, http.StatusBadRequest, status, body)
}

// Only a run of given work of this session, not split itself, that stands
// or whose work went on, is one to split from.
func TestBotSplitRuns_WhichRunIsSplitFrom(t *testing.T) {
	w := newDeskWorld(t, "splitwhich", botrun.Limits{})
	source := w.working()
	split := w.splitOf(source)
	assert.Equal(t, notToSplit, w.refusedSplit(split), "one split itself")
	assert.Equal(t, [2]any{http.StatusNotFound, ""}, w.refusedSplit(apigen.BotRunHeld{Run: uuid.New()}))

	other, _ := w.signIn("splitwhich-other")
	status, _, _, body := w.beginWith(other, map[string]any{"id": uuid.NewString(), "splitFrom": source.Run})
	assert.Equal(t, http.StatusNotFound, status, "another session: %s", body)

	status, _, own, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "owner": true})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, notToSplit, w.refusedSplit(own), "the owner's own")

	// Nothing goes on in place of one split off.
	w.quiet(split)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": split.Run})
	assert.Equal(t, notToSplit, [2]any{status, problemReason(t, body)})

	for _, how := range []string{"done", "failed", "stopped"} {
		run := w.working()
		w.end(run, how)
		w.splitOf(run)
	}
	for _, how := range []string{"not_begun", "not_chosen"} {
		run := w.working()
		w.end(run, how)
		assert.Equal(t, notToSplit, w.refusedSplit(run), how)
	}
	aside := w.working()
	execSQL(t, w.pool, `UPDATE bot_runs SET ended = 'set_aside', ended_at = now() WHERE id = $1`, aside.Run)
	assert.Equal(t, notToSplit, w.refusedSplit(aside))

	second := activeRegistration(t, w.registrationWorld, w.owner).GRN
	elsewhere := w
	elsewhere.name = second.Identifier
	status, _, _, body = elsewhere.beginWith(w.token, map[string]any{"id": uuid.NewString(), "splitFrom": source.Run})
	assert.Equal(t, http.StatusNotFound, status, "another bot: %s", body)

	quiet := w.working()
	w.quiet(quiet)
	assert.Equal(t, notToSplit, w.refusedSplit(quiet), "quiet, not yet swept")
	w.sweep()
	assert.Equal(t, notToSplit, w.refusedSplit(quiet), "cut off")
	told := w.working()
	require.NoError(t, w.runs.Stop(t.Context(), told.Run.String()))
	assert.Equal(t, notToSplit, w.refusedSplit(told))
	w.end(told, "stopped")
	assert.Equal(t, notToSplit, w.refusedSplit(told), "told to stop and then ended")
}

// [safety] Each who asked is asked again at the split, and a split run is
// stopped for one of them though the run it was split from is over.
func TestBotSplitRuns_SuspendingOneWhoAskedStopsIt(t *testing.T) {
	w := newDeskWorld(t, "splitsuspend", botrun.Limits{})
	source := w.working()
	split := w.splitOf(source)
	w.end(source, "done")
	require.False(t, w.stopping(split), "the turn that split it ending is no reason")

	cara, err := grn.Parse(w.cara.ID)
	require.NoError(t, err)
	_, err = w.orgs.SuspendMember(t.Context(), w.org, cara, "")
	require.NoError(t, err)
	assert.True(t, w.stopping(split))
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.no_asker"}, w.refusedSplit(source))
}

// [safety] One who left, and one who may no longer start the bot, stop it
// as a suspended one does.
func TestBotSplitRuns_OneWhoLeftOrLostTheRightStopsIt(t *testing.T) {
	for name, lose := range map[string]func(deskWorld, grn.GRN){
		"left": func(w deskWorld, cara grn.GRN) {
			require.NoError(w.t, w.orgs.RemoveMember(w.t.Context(), w.org, cara, ""))
		},
		"lost the right": func(w deskWorld, cara grn.GRN) {
			w.givers.refuse(cara, true)
			require.NoError(w.t, botrun.Recheck(w.t.Context(), w.runs, givenwork.MayStill(w.givers)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDeskWorld(t, "splitlost"+name[:4], botrun.Limits{})
			source := w.working()
			split := w.splitOf(source)
			w.end(source, "done")
			cara, err := grn.Parse(w.cara.ID)
			require.NoError(t, err)
			lose(w, cara)
			assert.True(t, w.stopping(split))
		})
	}
}

// told reports whether the run was told to stop. One stopped for an
// unknown writer is past renewing at once.
func (w deskWorld) told(run apigen.BotRunHeld) (is bool) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT stop_at IS NOT NULL FROM bot_runs WHERE id = $1`,
		run.Run).Scan(&is))
	return is
}

// write is a write of the words of source's task by who, who may start the
// bot or may not. Nobody is who it is not known for.
func (w deskWorld) write(source apigen.BotRunHeld, may bool, who ...string) {
	w.t.Helper()
	of := uuid.MustParse(w.kept(source).Task)
	require.NoError(w.t, pgx.BeginFunc(w.t.Context(), w.pool, func(tx pgx.Tx) error {
		return botrunpg.AskOnTask(w.t.Context(), tx, botrunpg.Writing{
			Org: w.org.String(), Task: of, Askers: who,
			Starts: func(context.Context, string, []string) (bool, error) { return may, nil },
		})
	}))
}

// [safety] Who writes to the task after the lead's turn ended is among who
// asked in what is split from it next, and what garam stops for a write
// is not split from again.
func TestBotSplitRuns_WhoWroteSinceTheTurnEndedAsksToo(t *testing.T) {
	w := newDeskWorld(t, "splitsince", botrun.Limits{})
	ended := func() apigen.BotRunHeld {
		w.give(w.bob)
		run := w.begin(w.rows()...)
		w.end(run, "done")
		return run
	}
	source := ended()
	w.write(source, true, w.cara.ID)
	assert.ElementsMatch(t, []string{w.bob.ID, w.cara.ID}, askedOfRun(w.splitOf(source)))
	cara, err := grn.Parse(w.cara.ID)
	require.NoError(t, err)
	w.givers.refuse(cara, true)
	assert.Equal(t, [2]any{http.StatusForbidden, "bot.no_asker"}, w.refusedSplit(source))
	w.givers.refuse(cara, false)

	for name, write := range map[string]func(apigen.BotRunHeld){
		"one who may not start the bot": func(run apigen.BotRunHeld) { w.write(run, false, w.cara.ID) },
		"nobody known":                  func(run apigen.BotRunHeld) { w.write(run, true) },
	} {
		source := ended()
		split := w.splitOf(source)
		write(source)
		assert.True(t, w.told(split), name)
		assert.Equal(t, notToSplit, w.refusedSplit(source), name)
	}
}

// stop is stopBotRun of who's browser.
func (w deskWorld) stop(who task.Actor, run apigen.BotRunHeld) {
	w.t.Helper()
	by, err := grn.Parse(who.ID)
	require.NoError(w.t, err)
	token := deskToken(w.t, w.registrationWorld, by, uuid.NewString())
	req, err := http.NewRequest(http.MethodPost,
		w.server.URL+"/v1/orgs/"+w.org.Identifier+"/bots/"+w.name+"/runs/"+run.Run.String()+"/stop", nil)
	require.NoError(w.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := w.server.Client().Do(req)
	require.NoError(w.t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(w.t, http.StatusNoContent, resp.StatusCode)
}

// A person who stops the lead's run after its turn ended stops the whole
// work, and one who stops a split run stops that one.
func TestBotSplitRuns_StoppingAnEndedSourceStopsTheWork(t *testing.T) {
	w := newDeskWorld(t, "splitover", botrun.Limits{})
	source := w.working()
	first, second := w.splitOf(source), w.splitOf(source)
	w.end(source, "done")
	w.stop(w.bob, first)
	assert.True(t, w.stopping(first))
	require.False(t, w.stopping(second))
	w.splitOf(source)
	w.stop(w.bob, source)
	assert.True(t, w.stopping(second))
	assert.Equal(t, notToSplit, w.refusedSplit(source))
}

// A run split off is told to stop where the one it was split from is: by a
// person, and by a write of its task.
func TestBotSplitRuns_StoppingTheSourceStopsIt(t *testing.T) {
	w := newDeskWorld(t, "splitstop", botrun.Limits{})
	source := w.working()
	split := w.splitOf(source)
	require.NoError(t, w.runs.Stop(t.Context(), source.Run.String()))
	assert.True(t, w.stopping(split))

	made := w.give(w.bob)
	second := w.begin(w.rows()...)
	execSQL(t, w.pool, `UPDATE bot_run_askers SET who_grn = $2 WHERE run_id = $1`, second.Run, w.cara.ID)
	off := w.splitOf(second)
	// On no task, so that the write reaches the split run through its
	// source alone.
	execSQL(t, w.pool, `UPDATE bot_runs SET task_id = NULL WHERE id = $1`, off.Run)
	require.False(t, w.stopping(off))
	// Bob rewords the task, and nobody says he may start the bot.
	words := "and the crates"
	_, err := w.tasks.Edit(outside.WithWriter(t.Context()), w.org, w.bob, made.ID, task.Edit{Version: made.Version, Text: &words})
	require.NoError(t, err)
	assert.True(t, w.stopping(off))
}

// A split run counts the hour of given work from the first run.
func TestBotSplitRuns_ItLastsAnHourFromTheFirstRun(t *testing.T) {
	w := newDeskWorld(t, "splithour", botrun.Limits{})
	source := w.working()
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '59 minutes' WHERE id = $1`, source.Run)
	split := w.splitOf(source)
	w.sweep()
	require.False(t, w.stopping(split))
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, source.Run)
	assert.Equal(t, notToSplit, w.refusedSplit(source))
	w.sweep()
	assert.True(t, w.stopping(split))
}

// A split run counts in no limit of starts, and in the open runs of its
// session.
func TestBotSplitRuns_ItCountsInTheOpenRunsAlone(t *testing.T) {
	w := newDeskWorld(t, "splitlimits", botrun.Limits{Asker: 2, Bot: 2, Org: 2})
	source := w.working()
	for range 3 {
		w.splitOf(source)
	}
	w.give(w.bob)
	w.end(w.begin(w.rows()...), "done")

	for range botrun.MaxOpen - 4 {
		w.splitOf(source)
	}
	status, _, body := w.split(source, nil)
	assert.Equal(t, http.StatusTooManyRequests, status, body)
}

// splitBySQL keeps a run split from source under id, as Split does.
const splitBySQL = `INSERT INTO bot_runs (id, org_grn, bot_grn, kind, session_id, request_id, split_from, task_id,
    conversation, depth, task_version, renewed_at)
SELECT $2, org_grn, bot_grn, kind, session_id, gen_random_uuid(), id, task_id, conversation, depth, task_version, now()
FROM bot_runs WHERE id = $1`

// waiting holds until some statement waits for a lock.
func (w deskWorld) waiting() {
	w.t.Helper()
	require.Eventually(w.t, func() bool {
		var n int
		require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n))
		return n > 0
	}, 10*time.Second, 10*time.Millisecond)
}

// A stop pressed while a run is being split from the one stopped reaches
// the new run.
func TestBotSplitRuns_AStopDuringASplitReachesIt(t *testing.T) {
	w := newDeskWorld(t, "splitrace", botrun.Limits{})
	source := w.working()
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(t.Context(), `SELECT 1 FROM bot_runs WHERE id = $1 FOR UPDATE`, source.Run)
	require.NoError(t, err)
	id := uuid.New()
	_, err = tx.Exec(t.Context(), splitBySQL, source.Run, id)
	require.NoError(t, err)
	stopped := make(chan error, 1)
	go func() { stopped <- w.runs.Stop(t.Context(), source.Run.String()) }()
	w.waiting()
	require.NoError(t, tx.Commit(t.Context()))
	require.NoError(t, <-stopped)
	var told bool
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT stop_at IS NOT NULL FROM bot_runs WHERE id = $1`, id).Scan(&told))
	assert.True(t, told)
}

// What stops several runs takes the one split from before those split
// from it, so that it and a stop of that one do not wait for each other.
func TestBotSplitRuns_ARunIsHeldBeforeWhatIsSplitFromIt(t *testing.T) {
	w := newDeskWorld(t, "splitorder", botrun.Limits{})
	bob, err := grn.Parse(w.bob.ID)
	require.NoError(t, err)
	for name, stops := range map[string]func(pgx.Tx, uuid.UUID) error{
		"who asked left": func(tx pgx.Tx, _ uuid.UUID) error {
			return botrunpg.StopAskedBy(t.Context(), tx, w.org, bob)
		},
		"a write of the task": func(tx pgx.Tx, of uuid.UUID) error {
			return botrunpg.AskOnTask(t.Context(), tx, botrunpg.Writing{Org: w.org.String(), Task: of})
		},
	} {
		source := w.working()
		// Under an ID that sorts before the source's.
		split := uuid.MustParse("00000000-0000-4000-8000-" + uuid.NewString()[24:])
		execSQL(t, w.pool, splitBySQL, source.Run, split)
		execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, split, w.bob.ID)
		of := uuid.MustParse(w.kept(source).Task)

		first, err := w.pool.Begin(t.Context())
		require.NoError(t, err)
		_, err = first.Exec(t.Context(), `SELECT 1 FROM bot_runs WHERE id = $1 FOR NO KEY UPDATE`, source.Run)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() {
			done <- pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error { return stops(tx, of) })
		}()
		w.waiting()
		_, err = first.Exec(t.Context(), `SELECT 1 FROM bot_runs WHERE id = $1 FOR NO KEY UPDATE`, split)
		assert.NoError(t, err, name)
		require.NoError(t, first.Commit(t.Context()), name)
		assert.NoError(t, <-done, name)
		w.end(source, "stopped")
		execSQL(t, w.pool, `UPDATE bot_runs SET ended = 'stopped', ended_at = now() WHERE id = $1`, split)
	}
}

// The mark of one run of the conversation is the next split run's too,
// whatever its request says.
func TestBotSplitRuns_TheMarkOfTheConversationStays(t *testing.T) {
	w := newDeskWorld(t, "splitmark", botrun.Limits{})
	source := w.working()
	status, marked, body := w.split(source, map[string]any{"outside": true})
	require.Equal(t, http.StatusOK, status, body)
	w.end(marked, "done")
	assert.True(t, w.kept(w.splitOf(source)).Outside)
}

// The hour is counted from the first of the runs that went on in each
// other's place before the one split from.
func TestBotSplitRuns_TheHourFollowsWhatWasGoneOnWith(t *testing.T) {
	w := newDeskWorld(t, "splitchain", botrun.Limits{})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	w.quiet(first)
	status, _, after, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": first.Run})
	require.Equal(t, http.StatusOK, status, body)
	w.splitOf(after)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, first.Run)
	assert.Equal(t, notToSplit, w.refusedSplit(after))
}

// The same request twice at once makes one split run.
func TestBotSplitRuns_TwoAtOnceMakeOne(t *testing.T) {
	w := newDeskWorld(t, "splitatonce", botrun.Limits{})
	source := w.working()
	for range 5 {
		sent := map[string]any{"id": uuid.NewString(), "splitFrom": source.Run}
		var wg sync.WaitGroup
		status, runs := make([]int, 2), make([]apigen.BotRunHeld, 2)
		for i := range status {
			wg.Go(func() { status[i], _, runs[i], _ = w.beginWith(w.token, sent) })
		}
		wg.Wait()
		require.Equal(t, []int{http.StatusOK, http.StatusOK}, status)
		assert.Equal(t, runs[0].Run, runs[1].Run)
	}
}

// A split run has no row, so nothing waits again for one that did not
// begin, and it is neither restarted nor gone on from.
func TestBotSplitRuns_ItIsNeitherRestartedNorGoneOnFrom(t *testing.T) {
	w := newDeskWorld(t, "splitended", botrun.Limits{})
	source := w.working()
	for _, how := range []string{"not_begun", "not_chosen"} {
		split := w.splitOf(source)
		w.end(split, how)
		assert.Empty(t, w.rows(), how)
		require.ErrorIs(t, w.runs.Restart(t.Context(), split.Run.String()), botrun.ErrState, how)
	}
	split := w.splitOf(source)
	w.quiet(split)
	_, err := w.runs.Begin(t.Context(), w.after(split))
	require.ErrorIs(t, err, botrun.ErrState)
}

// Exactly one of the four is what a run is for.
func TestBotSplitRuns_ARequestSaysOneThing(t *testing.T) {
	w := newDeskWorld(t, "splitbody", botrun.Limits{})
	source := w.working()
	for name, sent := range map[string]map[string]any{
		"none":            {},
		"with owner":      {"splitFrom": source.Run, "owner": true},
		"with after":      {"splitFrom": source.Run, "after": source.Run},
		"with rows":       {"splitFrom": source.Run, "rows": []string{uuid.NewString()}},
		"with byPerson":   {"splitFrom": source.Run, "byPerson": true},
		"owner and after": {"owner": true, "after": source.Run},
	} {
		sent["id"] = uuid.NewString()
		status, _, _, body := w.beginWith(w.token, sent)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %s", name, body)
	}
}
