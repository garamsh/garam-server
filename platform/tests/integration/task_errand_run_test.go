package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
)

const myErrandsPath = "/v1/me/errands"

// waiting is a task of bob's that Scout, of the PC errandDesk, waits to
// do, and the errand's ID.
func (h taskErrandHTTP) waiting() (task, errand string) {
	h.t.Helper()
	execSQL(h.t, h.db, `UPDATE personal_bots SET pc = $1 WHERE grn = $2`, errandDesk, h.scout)
	task = h.bobs()
	d := h.draft(task, h.scout)
	status, body := h.give("bob", task, d)
	require.Equal(h.t, http.StatusOK, status, body)
	return task, d["id"].(string)
}

func (h taskErrandHTTP) mine(who, method, path string, body any) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, method, myErrandsPath+path, body)
	return status, out
}

// listed are the IDs of the errands bob's PC is to do or has in hand.
func (h taskErrandHTTP) listed() []string {
	h.t.Helper()
	status, out := h.mine("bob", http.MethodGet, "?pc="+errandDesk, nil)
	require.Equal(h.t, http.StatusOK, status, out)
	ids := []string{}
	for _, e := range out["errands"].([]any) {
		ids = append(ids, e.(map[string]any)["id"].(string))
	}
	return ids
}

func take(pc, key string) map[string]any { return map[string]any{"pc": pc, "key": runKey(key)} }

func TestTaskErrandRuns_ThePCTakesTheErrandAndItsRunEndsAndBeginsAgain(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task, errand := h.waiting()
	assert.Equal(t, []string{errand}, h.listed())

	status, out := h.mine("bob", http.MethodGet, "/"+errand, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, task, out["task"])
	assert.Equal(t, task, out["page"])
	assert.Equal(t, "waiting", out["state"])
	assert.NotContains(t, out, "closed")
	status, out = h.mine("ada", http.MethodGet, "/"+errand, nil)
	assert.Equal(t, http.StatusNotFound, status, "another's errand: %v", out)

	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandLaptop, "a"))
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "bot.other_pc", out["reason"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, float64(1), out["run"])
	assert.Equal(t, float64(1), out["conversation"])
	assert.Equal(t, true, out["fresh"])
	assert.Equal(t, "working", out["errand"].(map[string]any)["state"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	require.Equal(t, http.StatusOK, status, "the same request once more: %v", out)
	assert.Equal(t, float64(1), out["run"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "b"))
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_state", out["reason"])
	assert.Equal(t, []string{errand}, h.listed(), "what the session has in hand")

	end := map[string]any{"run": 1, "why": "failed"}
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/end", end)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "stopped", out["state"])
	assert.Empty(t, h.listed())

	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/restart", map[string]any{"run": 1})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, task, out["id"], "the task is answered")
	assert.Equal(t, "waiting", out["errand"].(map[string]any)["state"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "c"))
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, float64(2), out["run"])
	assert.Equal(t, float64(1), out["conversation"], "it goes on in the one it was in")
	assert.Equal(t, false, out["fresh"])
}

func TestTaskErrandRuns_ARunSilentTooLongIsStoppedAndAnotherWaitedTooLong(t *testing.T) {
	h := newTaskErrandHTTP(t)
	_, errand := h.waiting()
	execSQL(t, h.db, `UPDATE task_errands SET since = now() - interval '8 days' WHERE id = $1`, errand)
	assert.Empty(t, h.listed())
	status, out := h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_state", out["reason"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/restart", map[string]any{"run": 0})
	require.Equal(t, http.StatusOK, status, out)
	var why string
	require.NoError(t, h.db.QueryRow(context.Background(),
		`SELECT why FROM task_errand_events WHERE errand_id = $1 AND state = 'stopped'`, errand).Scan(&why))
	assert.Equal(t, "waited", why, "the audit says the clock stopped it")
	assert.Equal(t, []string{errand}, h.listed())
}

func TestTaskErrandRuns_TheOwnerIsToldThatTheTaskIsOver(t *testing.T) {
	h := newTaskErrandHTTP(t)
	task, errand := h.waiting()
	step := map[string]any{"move": "finish", "over": h.got("bob", task)["last"].(map[string]any)["id"]}
	status, _, body := h.do("bob", http.MethodPost, orgTasks+"/"+task+"/moves", step)
	require.Less(t, status, http.StatusMultipleChoices, body)
	status, out := h.mine("bob", http.MethodGet, "/"+errand, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "over", out["state"])
	assert.Equal(t, "done", out["closed"].(map[string]any)["why"])

	status, _, body = h.do("ada", http.MethodDelete, orgTasks+"/"+task, nil)
	require.Equal(t, http.StatusNoContent, status, body)
	status, out = h.mine("bob", http.MethodGet, "/"+errand, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "page_gone", out["closed"].(map[string]any)["why"])
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusConflict, status, out)
}

func TestTaskErrandRuns_APolicyAndASwitchKeepTheRunFromBeginning(t *testing.T) {
	h := newTaskErrandHTTP(t)
	_, errand := h.waiting()
	h.decisions.forbid(h.bob, org.ActionTaskErrand)
	status, out := h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.errand_forbidden", out["reason"])
	h.decisions.forbid(h.bob, org.ActionTaskRead)
	assert.Empty(t, h.listed())
}

func TestTaskErrandRuns_AnOrganizationThatTurnedErrandsOffBeginsNoRun(t *testing.T) {
	h := newTaskErrandHTTP(t)
	_, errand := h.waiting()
	execSQL(t, h.db, `UPDATE orgs SET errands = false WHERE grn = $1`, h.acme.String())
	assert.Empty(t, h.listed())
	status, out := h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.errand_off", out["reason"])
}

func TestTaskErrandRuns_APagesErrandIsNoneOnceTheTasksAreTheBases(t *testing.T) {
	h := newTaskErrandHTTP(t)
	h.moveTasks(false)
	execSQL(t, h.db, `UPDATE personal_bots SET pc = $1 WHERE grn = $2`, errandDesk, h.scout)
	page := h.page("Count", "page")["id"]
	errand := uuid.NewString()
	execSQL(t, h.db, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name)
		VALUES ($1, $2, $3, $4, $5, 'Scout')`, h.bob.String(), errand, h.acme.String(), page, h.scout)
	status, out := h.mine("bob", http.MethodGet, "/"+errand, nil)
	require.Equal(t, http.StatusOK, status, "control, Cowork's until the move: %v", out)
	assert.Equal(t, []string{errand}, h.listed())

	h.moveTasks(true)
	status, out = h.mine("bob", http.MethodGet, "/"+errand, nil)
	assert.Equal(t, http.StatusNotFound, status, out)
	assert.Empty(t, h.listed())

	// What the move copied is the base's.
	task, copied := h.waiting()
	h.moveTasks(false)
	status, out = h.mine("bob", http.MethodGet, "/"+copied, nil)
	assert.Equal(t, http.StatusNotFound, status, "a task's errand before the move: %v, %s", out, task)
}

// errandState is the errand as bob reads it.
func (h taskErrandHTTP) errandState(errand string) any {
	h.t.Helper()
	status, out := h.mine("bob", http.MethodGet, "/"+errand, nil)
	require.Equal(h.t, http.StatusOK, status, out)
	return out["state"]
}

func TestTaskErrandRuns_OnlyTheRunAtWorkEndsAndOnlyItsStoppedErrandBeginsAgain(t *testing.T) {
	h := newTaskErrandHTTP(t)
	_, errand := h.waiting()
	status, out := h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	require.Equal(t, http.StatusOK, status, out)
	h.mine("bob", http.MethodPost, "/"+errand+"/end", map[string]any{"run": 2, "why": "failed"})
	assert.Equal(t, "working", h.errandState(errand), "the end of another run")
	h.mine("bob", http.MethodPost, "/"+errand+"/restart", map[string]any{"run": 1})
	assert.Equal(t, "working", h.errandState(errand), "a run at work does not begin again")

	var held string
	require.NoError(t, h.db.QueryRow(context.Background(),
		`SELECT session_id::text FROM task_errands WHERE id = $1`, errand).Scan(&held))
	execSQL(t, h.db, `UPDATE task_errands SET session_id = $2 WHERE id = $1`, errand, uuid.NewString())
	h.mine("bob", http.MethodPost, "/"+errand+"/end", map[string]any{"run": 1, "why": "failed"})
	assert.Equal(t, "working", h.errandState(errand), "the end of another session's run")
	execSQL(t, h.db, `UPDATE task_errands SET session_id = $2 WHERE id = $1`, errand, held)

	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/end", map[string]any{"run": 1, "why": "failed"})
	require.Equal(t, http.StatusOK, status, out)
	h.mine("bob", http.MethodPost, "/"+errand+"/restart", map[string]any{"run": 0})
	assert.Equal(t, "stopped", h.errandState(errand), "a press made of an earlier run")

	execSQL(t, h.db, `UPDATE personal_bots SET switched_off_at = now() WHERE grn = $1`, h.scout)
	// Switching off ends an errand by itself; the press is refused too
	// where that has not reached the row.
	execSQL(t, h.db, `UPDATE task_errands SET state = 'stopped', over_why = NULL, stopped_why = 'failed'
		WHERE id = $1`, errand)
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/restart", map[string]any{"run": 1})
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "stopped", h.errandState(errand))
}

func TestTaskErrandRuns_ABotSwitchedOffOrAnOwnerWhoMayNotWriteBeginsNoRun(t *testing.T) {
	h := newTaskErrandHTTP(t)
	_, errand := h.waiting()
	execSQL(t, h.db, `UPDATE personal_bots SET switched_off_at = now() WHERE grn = $1`, h.scout)
	execSQL(t, h.db, `UPDATE task_errands SET state = 'waiting', over_why = NULL WHERE id = $1`, errand)
	status, out := h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "waiting", h.errandState(errand))
	execSQL(t, h.db, `UPDATE personal_bots SET switched_off_at = NULL WHERE grn = $1`, h.scout)
	h.decisions.forbid(h.bob, org.ActionTaskWrite)
	status, out = h.mine("bob", http.MethodPost, "/"+errand+"/take", take(errandDesk, "a"))
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "waiting", h.errandState(errand))
}
