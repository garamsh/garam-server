//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam/lib/grn"
)

// comments has the run comment on its task.
func (r taskRun) comments() (int, map[string]any) {
	r.t.Helper()
	return r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{"id": uuid.NewString(), "body": "counted"})
}

// adds has ada name who a reader of the task.
func (r taskRun) adds(who string) {
	r.t.Helper()
	_, now := r.as("ada", http.MethodGet, r.of(r.task), nil)
	status, out := r.as("ada", http.MethodPut, r.of(r.task)+"/readers",
		map[string]any{"version": now["version"], "readers": []string{r.user(who).String()}})
	require.Equal(r.t, http.StatusOK, status, out)
}

// again has bob's PC take the next run of the errand and exchange for
// its token, saying it begins with no outside words.
func (r *taskRun) again() map[string]any {
	r.t.Helper()
	key := dpoptest.NewKey(r.t)
	r.key, r.signing = key.Thumbprint(r.t), key
	status, run := r.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take",
		map[string]any{"pc": errandDesk, "key": r.key, "outside": false})
	require.Equal(r.t, http.StatusOK, status, run)
	status, out := r.exchanges(taskScopes+" iam:document.read iam:document.write", key)
	require.Equal(r.t, http.StatusOK, status, out)
	r.held = heldToken{token: out["access_token"].(string), key: key}
	return run
}

// shut has a policy of the organization's own forbid who the page.
func (r taskRun) shut(who, page string) {
	r.t.Helper()
	r.guards(who+"-reads-no-page", `forbid (principal == Iam::User::"`+r.user(who).String()+
		`", action == Iam::Action::"document.read", resource == Iam::Document::"`+grn.New("acme", "document", page).String()+`");`)
}

// refusedForReaders is a run that read a page ada and bob alone may read, on a
// task cy is then a reader of, whose next comment is refused. It answers
// the page and the question its owner has.
func refusedForReaders(t *testing.T) (taskRun, string, map[string]any) {
	t.Helper()
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.shut("cy", page)
	r.shut("dee", page)
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.comments()
	require.Equal(t, http.StatusCreated, status, "control: everybody in the task may read it: %v", out)
	r.adds("cy")
	status, out = r.comments()
	require.Equal(t, http.StatusConflict, status, out)
	require.Equal(t, "cowork.errand_readers", out["reason"])
	return r, page, r.asked("bob")
}

// TestTaskErrandReaders_AWriteSomebodyInTheTaskMayNotReadOfAsksTheOwner
// holds garam-server ADR-0467 decision 16.
func TestTaskErrandReaders_AWriteSomebodyInTheTaskMayNotReadOfAsksTheOwner(t *testing.T) {
	r, page, q := refusedForReaders(t)
	assert.Equal(t, "readers", q["kind"])
	assert.Equal(t, []any{map[string]any{"id": page, "title": "Plan"}}, q["pages"])
	readers := q["readers"].([]any)
	require.Len(t, readers, 1)
	assert.Equal(t, r.user("cy").String(), readers[0].(map[string]any)["id"])
	assert.Equal(t, []any{"let", "start_over"}, q["presses"])
	assert.Equal(t, true, q["yours"])
	for _, private := range []string{"pages", "readers", "presses"} {
		assert.NotContains(t, r.asked("cy"), private)
	}
	assert.Equal(t, 1, countRows(t, r.pool, `SELECT count(*) FROM task_comments`), "nothing was written")
	status, out := r.comments()
	assert.NotEqual(t, http.StatusCreated, status, "the run is over: %v", out)

	id := q["id"].(string)
	status, out = r.answers("bob", id, map[string]any{"words": "go on"})
	assert.Equal(t, "cowork.errand_answer", out["reason"], "%d", status)
	status, out = r.answers("bob", id, map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "let", r.asked("bob")["answer"].(map[string]any)["press"])
	assert.Equal(t, 1, countRows(t, r.pool,
		`SELECT count(*) FROM task_errand_events WHERE let_page = $1 AND let_readers = $2`, page, []string{r.user("cy").String()}))

	run := r.again()
	assert.Equal(t, false, run["fresh"], "what it read was let, so the conversation goes on")
	status, out = r.comments()
	assert.Equal(t, http.StatusCreated, status, out)

	// What was let is cy's alone.
	r.adds("dee")
	status, out = r.comments()
	require.Equal(t, http.StatusConflict, status, out)
	readers = r.asked("bob")["readers"].([]any)
	require.Len(t, readers, 1)
	assert.Equal(t, r.user("dee").String(), readers[0].(map[string]any)["id"])
}

func TestTaskErrandReaders_StartingOverBeginsAConversationThatReadNothing(t *testing.T) {
	r, _, q := refusedForReaders(t)
	status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "start_over"})
	require.Equal(t, http.StatusOK, status, out)
	run := r.again()
	assert.Equal(t, true, run["fresh"])
	status, out = r.comments()
	assert.Equal(t, http.StatusCreated, status, out)
}

// An owner who may read a page no more lets nobody else be told of it.
func TestTaskErrandReaders_AnOwnerLetsOnlyWhatTheyReadThemselves(t *testing.T) {
	r, page, q := refusedForReaders(t)
	r.shut("bob", page)
	assert.Equal(t, []any{"start_over"}, r.asked("bob")["presses"])
	status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	assert.Equal(t, http.StatusNotFound, status, out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_errand_pages WHERE errand_id = $1`, r.errand))
}

// A conversation that goes on holds what its earlier runs read, so a
// run of it bears the mark they bore, whatever its PC says.
func TestTaskErrandReaders_ARunThatGoesOnInAMarkedConversationIsMarked(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)
	execSQL(t, r.pool, `UPDATE cowork_nodes SET outside = true WHERE id = $1`, page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	require.True(t, r.writesMarked(), "control: the run read outside words")
	stop := func() {
		execSQL(t, r.pool, `UPDATE task_errands SET state = 'waiting', session_id = NULL, run_key = NULL, heard_at = NULL`)
	}
	stop()
	run := r.again()
	require.Equal(t, false, run["fresh"])
	assert.True(t, r.writesMarked())

	// One that begins a conversation holds none of it. The task's words
	// stay marked, so the run's own mark is read.
	stop()
	execSQL(t, r.pool, `UPDATE task_errands SET start_over = true`)
	run = r.again()
	require.Equal(t, true, run["fresh"])
	assert.Equal(t, 1, countRows(t, r.pool, `SELECT count(*) FROM task_errands WHERE id = $1 AND clean_run = runs`, r.errand))
}
