//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

const taskScopes = "iam:task.read iam:task.write"

// taskRun is a run of a task's errand of Bob's on his PC, with the token
// his desktop exchanged for it.
type taskRun struct {
	deskRun
	task, other string
	key         string
	device      *dpoptest.Key
}

// exchanges asks for a token of the run as the desktop that took it,
// bound to key.
func (r taskRun) exchanges(scope string, key *dpoptest.Key) (int, map[string]any) {
	r.t.Helper()
	return r.exchangeFor(scope, "bob", r.device, key, r.bot, r.errand)
}

// newTaskRun has Bob give his bot a task Ada made him, beside another of
// his, take the run and exchange for its token.
func newTaskRun(t *testing.T) taskRun {
	t.Helper()
	w := newAccessWorld(t)
	w.db = w.pool
	w.moveTasks(true)
	execSQL(t, w.pool, `DELETE FROM task_errands`)
	bot, _, err := botrecord.DeclarePersonal(context.Background(), botrecordpg.New(w.pool), w.user("bob"),
		botrecord.Declaration{Name: "Scout", PC: errandDesk})
	require.NoError(t, err)
	r := taskRun{deskRun: deskRun{accessWorld: w, errand: uuid.NewString(), bot: bot.GRN.String()}}
	made := w.task("ada", "Count the parcels", "bob")
	r.task, r.other = made["id"].(string), w.task("ada", "Count the boxes", "bob")["id"].(string)
	status, out := w.as("bob", http.MethodPut, orgTasks+"/"+r.task+"/errand",
		map[string]any{"id": r.errand, "bot": r.bot, "over": made["last"].(map[string]any)["id"]})
	require.Equal(t, http.StatusOK, status, out)
	device, key := w.signsIn("bob"), dpoptest.NewKey(t)
	r.key, r.device = key.Thumbprint(t), device
	status, out = w.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take",
		map[string]any{"pc": errandDesk, "key": r.key})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.exchanges(taskScopes, dpoptest.NewKey(t))
	require.Equal(t, http.StatusBadRequest, status, "a key that did not take the run: %v", out)
	status, out = r.exchanges(taskScopes, key)
	require.Equal(t, http.StatusOK, status, out)
	r.held = heldToken{token: out["access_token"].(string), key: key}
	return r
}

func (r taskRun) of(id string) string { return orgTasks + "/" + id }

func (r taskRun) last() string {
	r.t.Helper()
	status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	return out["last"].(map[string]any)["id"].(string)
}

// TestTaskErrandToken_ARunReachesItsTaskAloneAndWritesAsItsBot holds
// garam-server ADR-0467 decisions 8 and 16 from the desktop's exchange.
func TestTaskErrandToken_ARunReachesItsTaskAloneAndWritesAsItsBot(t *testing.T) {
	r := newTaskRun(t)
	status, out := r.asRun(http.MethodPost, "/v1/me/errands/"+r.errand+"/keep", nil)
	require.Equal(t, http.StatusNoContent, status, out)

	status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, false, out["writes"])
	assert.Equal(t, false, out["deletes"])
	assert.Subset(t, []any{"progress", "wait", "return", "finish"}, out["moves"])
	assert.NotEmpty(t, out["moves"])
	for _, path := range []string{"/moves", "/questions", "/comments"} {
		status, out = r.asRun(http.MethodGet, r.of(r.task)+path, nil)
		assert.Equal(t, http.StatusOK, status, "%s: %v", path, out)
		status, out = r.asRun(http.MethodGet, r.of(r.other)+path, nil)
		assert.Equal(t, http.StatusForbidden, status, "another task's %s: %v", path, out)
	}
	status, out = r.asRun(http.MethodGet, r.of(r.other), nil)
	assert.Equal(t, http.StatusForbidden, status, "another task of its owner's: %v", out)
	status, out = r.asRun(http.MethodGet, r.of(uuid.NewString()), nil)
	assert.Equal(t, http.StatusForbidden, status, "a task there is none of is refused the same: %v", out)

	for name, c := range map[string][2]string{
		"the list":         {http.MethodGet, orgTasks},
		"a new task":       {http.MethodPost, orgTasks},
		"a change":         {http.MethodPatch, r.of(r.task)},
		"a delete":         {http.MethodDelete, r.of(r.task)},
		"the readers":      {http.MethodPut, r.of(r.task) + "/readers"},
		"another errand":   {http.MethodPut, r.of(r.task) + "/errand"},
		"taking it back":   {http.MethodDelete, r.of(r.task) + "/errand"},
		"the pages":        {http.MethodGet, pages},
		"asking":           {http.MethodPost, "/v1/me/errands/" + r.errand + "/ask"},
		"the organization": {http.MethodGet, "/v1/orgs/acme"},
	} {
		status, out = r.asRun(c[0], c[1], nil)
		// A route that takes no delegated token at all finds no session.
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, "%s: %v", name, out)
	}

	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{"id": uuid.NewString(), "body": "counted"})
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, r.bot, out["by"].(map[string]any)["id"])
	assert.Equal(t, r.user("bob").String(), out["for"].(map[string]any)["id"])

	// A reader is in the task and no party of it: a run sends them nothing.
	status, out = r.as("ada", http.MethodGet, r.of(r.task), nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.as("ada", http.MethodPut, r.of(r.task)+"/readers",
		map[string]any{"readers": []string{r.user("dee").String()}, "version": out["version"]})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{
		"id": uuid.NewString(), "body": "ask [@Dee](person:" + r.user("dee").String() + ")",
	})
	assert.Equal(t, http.StatusForbidden, status, "a mention of no party: %v", out)

	over := r.last()
	for name, step := range map[string]map[string]any{
		"give it on":   {"move": "assign", "to": r.user("dee").String(), "over": over},
		"ask":          {"move": "ask", "ask": map[string]any{"text": "?"}, "over": over},
		"return it to": {"move": "return", "to": r.user("dee").String(), "over": over},
	} {
		status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", step)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", name, out)
	}
	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "progress", "note": "half", "over": over})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.as("ada", http.MethodGet, r.of(r.task)+"/moves", nil)
	require.Equal(t, http.StatusOK, status, out)
	last := out["moves"].([]any)[0].(map[string]any)
	assert.Equal(t, r.bot, last["by"].(map[string]any)["id"])
	assert.Equal(t, r.user("bob").String(), last["for"].(map[string]any)["id"])
	var via, by, errand string
	require.NoError(t, r.pool.QueryRow(context.Background(), `SELECT via, by_grn, errand_id::text FROM task_changes
		WHERE task_id = $1 ORDER BY version DESC LIMIT 1`, r.task).Scan(&via, &by, &errand))
	assert.Equal(t, []string{"errand", r.bot, r.errand}, []string{via, by, errand})

	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "finish", "over": r.last()})
	require.Equal(t, http.StatusOK, status, "finishing ends the errand itself: %v", out)
	status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_over", reason(out))
}

func TestTaskErrandToken_ARunIsRefusedOnceItsErrandOrItsRightIsGone(t *testing.T) {
	t.Run("taken back", func(t *testing.T) {
		r := newTaskRun(t)
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		require.Equal(t, http.StatusNoContent, status, out)
		status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
	})
	t.Run("not heard from in time", func(t *testing.T) {
		r := newTaskRun(t)
		execSQL(t, r.pool, `UPDATE task_errands SET heard_at = now() - interval '11 minutes' WHERE id = $1`, r.errand)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
		var state string
		require.NoError(t, r.pool.QueryRow(context.Background(),
			`SELECT state FROM task_errands WHERE id = $1`, r.errand).Scan(&state))
		assert.Equal(t, "stopped", state, "the refusal keeps it")
	})
	t.Run("the organization turned errands off", func(t *testing.T) {
		r := newTaskRun(t)
		execSQL(t, r.pool, `UPDATE orgs SET errands = false`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, "cowork.errand_off", out["reason"])
	})
	t.Run("a token that only reads", func(t *testing.T) {
		r := newTaskRun(t)
		over := r.last()
		var key = dpoptest.NewKey(t)
		execSQL(t, r.pool, `UPDATE task_errands SET run_key = $2 WHERE id = $1`, r.errand, key.Thumbprint(t))
		status, out := r.exchanges("iam:task.read", key)
		require.Equal(t, http.StatusOK, status, out)
		r.held = heldToken{token: out["access_token"].(string), key: key}
		status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "progress", "over": over})
		assert.Equal(t, http.StatusForbidden, status, out)
	})
	t.Run("a policy forbids errands", func(t *testing.T) {
		r := newTaskRun(t)
		r.guards("no-errands", `forbid (principal, action == Iam::Action::"task.errand", resource);`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, "cowork.errand_forbidden", reason(out))
	})
	t.Run("a policy forbids the owner the tasks", func(t *testing.T) {
		r := newTaskRun(t)
		r.guards("no-reading", `forbid (principal, action == Iam::Action::"task.read", resource);`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
		var why string
		require.NoError(t, r.pool.QueryRow(context.Background(),
			`SELECT over_why FROM task_errands WHERE id = $1`, r.errand).Scan(&why))
		assert.Equal(t, "unreadable", why)
	})
	t.Run("the run went on between the request and its write", func(t *testing.T) {
		r := newTaskRun(t)
		ctx := context.Background()
		var session string
		require.NoError(t, r.pool.QueryRow(ctx, `SELECT session_id::text FROM task_errands WHERE id = $1`, r.errand).Scan(&session))
		word := task.ErrandWord{Owner: r.user("bob").String(), Bot: r.bot, ID: r.errand, Run: 1, Session: session, Key: r.key}
		by := task.Actor{ID: word.Owner, Under: &word}
		step := task.Step{Move: rules.MoveProgress, Note: "late", Over: r.last()}
		another := by
		another.Under = &task.ErrandWord{Owner: word.Owner, Bot: r.bot, ID: r.errand, Run: 2, Session: session, Key: r.key}
		_, err := r.tasks.Move(ctx, r.acme, another, r.task, step)
		assert.ErrorIs(t, err, task.ErrErrandState, "another run")
		_, err = r.tasks.Comment(ctx, r.acme, by, r.other, uuid.NewString(), "elsewhere")
		assert.ErrorIs(t, err, task.ErrErrandState, "another task")
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		require.Equal(t, http.StatusNoContent, status, out)
		step.Over = r.lastAs("bob", r.task)
		_, err = r.tasks.Move(ctx, r.acme, by, r.task, step)
		assert.ErrorIs(t, err, task.ErrErrandOver)
		_, err = r.tasks.Comment(ctx, r.acme, by, r.task, uuid.NewString(), "late")
		assert.ErrorIs(t, err, task.ErrErrandOver)
	})
}

// lastAs is the last move of the task as who reads it.
func (r taskRun) lastAs(who, id string) string {
	r.t.Helper()
	status, out := r.as(who, http.MethodGet, r.of(id), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	return out["last"].(map[string]any)["id"].(string)
}

// TestTaskErrandToken_ARunOfAPageIsOverOnceTheTasksAreMoved holds that
// the rows of before the move let no run on.
func TestTaskErrandToken_ARunOfAPageIsOverOnceTheTasksAreMoved(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Ship", "page")["id"].(string)
	status, out := w.assign("ada", page, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	r := w.begins(page)
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, "control: %v", out)
	w.db = w.pool
	w.moveTasks(true)
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_over", reason(out))
}
