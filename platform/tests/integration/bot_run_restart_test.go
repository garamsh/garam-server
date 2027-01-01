package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// startedFor gives the run a row of its bot's Inbox that it started on,
// and answers whether that row waits again.
func (w switchWorld) startedFor(run string) (waits func() bool) {
	w.t.Helper()
	made, err := taskpg.New(keySpace(w.t, w.pool).Scoped(seal.Tasks)).Make(w.t.Context(), w.org,
		task.Actor{ID: w.sender.String()}, task.Draft{ID: uuid.NewString(), Title: "Look at it", Assignee: w.sender.String()})
	require.NoError(w.t, err)
	row := uuid.NewString()
	execSQL(w.t, w.pool, `INSERT INTO inbox_rows (id, owner_grn, org_grn, kind, link, task_id, of_type, of_id, started)
		VALUES ($1, $2, $3, 'task', 'task', $4, 'move', $5, true)`,
		row, w.bot.String(), w.org.String(), made.ID, uuid.NewString())
	execSQL(w.t, w.pool, `INSERT INTO bot_run_rows (run_id, row_id) VALUES ($1, $2)`, run, row)
	return func() (waits bool) {
		require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT NOT started FROM inbox_rows WHERE id = $1`, row).Scan(&waits))
		return waits
	}
}

func (w switchWorld) restart(who grn.GRN, run string) (int, string) {
	w.t.Helper()
	return w.send(who, http.MethodPost, w.runsOf()+"/"+run+"/restart", nil, nil)
}

func TestBotRunRestart_WhatWasCutOffOrSetAsideWaitsAgainOnce(t *testing.T) {
	for _, how := range []string{"cut_off", "set_aside"} {
		t.Run(how, func(t *testing.T) {
			w := newBoardWorld(t, "restart"+how[:3])
			run := w.run("given", w.bot)
			w.asked(run, w.sender)
			waits := w.startedFor(run)
			w.ended(run, how)

			got, _ := w.listed(w.sender, "")
			assert.True(t, got[run].MayRestart)
			got, _ = w.listed(w.admin, "")
			assert.False(t, got[run].MayRestart, "who did not ask may not")

			status, body := w.restart(w.sender, run)
			require.Equal(t, http.StatusNoContent, status, body)
			assert.True(t, waits())
			got, _ = w.listed(w.sender, "")
			assert.False(t, got[run].MayRestart)

			execSQL(t, w.pool, `UPDATE inbox_rows SET started = true`)
			status, body = w.restart(w.sender, run)
			assert.Equal(t, http.StatusNoContent, status, body)
			assert.False(t, waits(), "a second press starts nothing")
		})
	}
}

func TestBotRunRestart_NothingElseIsStartedAgain(t *testing.T) {
	w := newBoardWorld(t, "restartnot")
	done, bare := w.run("given", w.bot), w.run("chat", w.bot)
	w.asked(done, w.sender)
	w.asked(bare, w.sender)
	waits := w.startedFor(done)
	w.ended(done, "done")
	w.ended(bare, "cut_off")

	got, _ := w.listed(w.sender, "")
	for _, run := range []string{done, bare} {
		assert.False(t, got[run].MayRestart)
		status, body := w.restart(w.sender, run)
		assert.Equal(t, http.StatusConflict, status, body)
	}
	assert.False(t, waits())
	var kept int
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT count(*) FROM bot_runs WHERE restarted_at IS NOT NULL`).Scan(&kept))
	assert.Zero(t, kept)
}

func TestBotRunRestart_IsWhoAskedAndMayStillChat(t *testing.T) {
	w := newBoardWorld(t, "restartwho")
	run := w.run("given", w.bot)
	w.asked(run, w.sender)
	waits := w.startedFor(run)
	w.ended(run, "cut_off")

	status, body := w.restart(w.admin, run)
	assert.Equal(t, http.StatusForbidden, status, "one who is listed it: %s", body)
	others := w.run("given", w.bot)
	w.asked(others, w.admin)
	w.ended(others, "cut_off")
	status, body = w.restart(w.sender, others)
	assert.Equal(t, http.StatusNotFound, status, "one who is not: %s", body)
	w.decisions.forbid(w.sender, org.ActionBotChat)
	status, body = w.restart(w.sender, run)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.False(t, waits())
}

// recheck asks again of who asked in every run, where refused may no
// longer give work.
func (w switchWorld) recheck(refused ...grn.GRN) {
	w.t.Helper()
	no := map[grn.GRN]bool{}
	for _, who := range refused {
		no[who] = true
	}
	require.NoError(w.t, botrun.Recheck(w.t.Context(), botrunpg.New(w.pool), func(_ context.Context, who, _ grn.GRN) (bool, error) {
		return !no[who], nil
	}))
}

func TestBotRunRecheck_TheRunOfOneWhoMayNoLongerGiveWorkStops(t *testing.T) {
	w := newBoardWorld(t, "rechecked")
	gone, kept, owners := w.run("given", w.bot), w.run("given", w.bot), w.run("owner", w.bot)
	w.asked(gone, w.sender)
	w.asked(kept, w.owner)
	w.asked(owners, w.sender)
	stopped := w.turnOf(gone)

	w.recheck()
	assert.False(t, w.told(gone), "who may runs on")

	w.recheck(w.sender)
	assert.True(t, w.told(gone))
	assert.True(t, stopped())
	assert.False(t, w.told(kept))
	assert.False(t, w.told(owners), "a computer's own turn is its owner's")
}

func TestBotRunRecheck_ALeavingOrSuspensionStopsInItsOwnChange(t *testing.T) {
	for name, leave := range map[string]func(w switchWorld) error{
		"removed": func(w switchWorld) error { return w.orgs.RemoveMember(w.t.Context(), w.org, w.sender, "") },
		"suspended": func(w switchWorld) error {
			_, err := w.orgs.SuspendMember(w.t.Context(), w.org, w.sender, "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newBoardWorld(t, "stopwith"+name[:3])
			gone, kept := w.run("given", w.bot), w.run("given", w.bot)
			w.asked(gone, w.sender)
			w.asked(kept, w.owner)
			stopped := w.turnOf(gone)

			require.NoError(t, leave(w))
			assert.True(t, w.told(gone))
			assert.True(t, stopped())
			assert.False(t, w.told(kept))
		})
	}
}

// Given work that no process began is not lost: its rows wait, and start
// by the rule once who asked may again.
func TestBotRunRecheck_WhatDidNotBeginIsTakenBack(t *testing.T) {
	w := newStartWorld(t, "recheckunbegun", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)
	require.NoError(t, botrun.Recheck(t.Context(), w.turns, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		return false, nil
	}))
	assert.Equal(t, 1, w.waiting())
	assert.Zero(t, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1`, turn.Run))

	turn, ok = w.poll("")
	require.True(t, ok)
	require.False(t, w.begin(turn).Stop)
	require.NoError(t, botrun.Recheck(t.Context(), w.turns, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		return false, nil
	}))
	assert.Equal(t, 1, w.count(`SELECT count(*) FROM bot_runs WHERE id = $1 AND stop_at IS NOT NULL`, turn.Run))
	assert.Zero(t, w.waiting(), "what began is not started again by itself")
}
