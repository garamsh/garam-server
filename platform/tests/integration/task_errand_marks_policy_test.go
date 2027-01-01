//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

var saysNone = map[string]any{"outside": false}

// mark is what a row keeps of outside words: "yes", "no" or "unknown".
func (r taskRun) mark(table, by string) string {
	r.t.Helper()
	var out string
	require.NoError(r.t, r.pool.QueryRow(context.Background(),
		`SELECT CASE outside WHEN true THEN 'yes' WHEN false THEN 'no' ELSE 'unknown' END
		FROM `+table+` WHERE `+by+` = $1`, r.task).Scan(&out))
	return out
}

// answered has bob answer what the run asked, and take the errand's
// next run saying no outside words are in it.
func (r *taskRun) answered() {
	r.t.Helper()
	status, out := r.answers("bob", r.asked("bob")["id"].(string), map[string]any{"words": "go on"})
	require.Equal(r.t, http.StatusOK, status, out)
	status, out = r.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take",
		map[string]any{"pc": errandDesk, "key": r.key, "outside": false})
	require.Equal(r.t, http.StatusOK, status, out)
	status, out = r.exchanges(taskScopes, r.held.key)
	require.Equal(r.t, http.StatusOK, status, out)
	r.held.token = out["access_token"].(string)
}

func TestTaskErrandMarks_WhatARunAndItsOwnerSayIsMarkedAsTheyAre(t *testing.T) {
	for name, c := range map[string]struct {
		route      string
		body       map[string]any
		take       map[string]any
		said, kept string
	}{
		"a clean run asks":       {"/ask", asksBoxes("Go on?"), saysNone, "no", "no"},
		"another run asks":       {"/ask", asksBoxes("Go on?"), nil, "unknown", "unknown"},
		"a clean run hands back": {"/hand-back", map[string]any{"done": "a", "left": "b", "why": "c"}, saysNone, "no", "no"},
		"another run hands back": {"/hand-back", map[string]any{"done": "a", "left": "b", "why": "c"}, nil, "unknown", "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTaskRunSaying(t, c.take)
			status, out := r.asksOwner(c.route, c.body)
			require.Equal(t, http.StatusNoContent, status, out)
			assert.Equal(t, c.said, r.mark("task_errand_questions", "task_id"))
			assert.Equal(t, c.kept, r.mark("tasks", "id"))
			status, out = r.answers("bob", r.asked("bob")["id"].(string), map[string]any{"words": "go on"})
			require.Equal(t, http.StatusOK, status, out)
			assert.Equal(t, "no", r.mark("task_errand_answers", "task_id"), "its owner in person")
			assert.Equal(t, c.kept, r.mark("tasks", "id"))
		})
	}
}

func TestTaskErrandMarks_ARunsMoveMarksItsTaskAsTheRunIs(t *testing.T) {
	for name, c := range map[string]struct {
		take map[string]any
		kept string
	}{"a clean run": {saysNone, "no"}, "another run": {nil, "unknown"}} {
		t.Run(name, func(t *testing.T) {
			r := newTaskRunSaying(t, c.take)
			status, out := r.asRun(http.MethodPost, r.of(r.task)+"/moves",
				map[string]any{"move": "progress", "note": "half", "over": r.last()})
			require.Equal(t, http.StatusOK, status, out)
			assert.Equal(t, c.kept, r.mark("tasks", "id"))
		})
	}
}

func TestTaskErrandMarks_EachRowOfWordsMarksTheRunAlone(t *testing.T) {
	// round has a task asked and answered, then a clean run ask, be
	// answered and take the next run clean.
	round := func(t *testing.T) taskRun {
		r := newTaskRunSaying(t, saysNone)
		status, out := r.as("bob", http.MethodPost, r.of(r.task)+"/moves", map[string]any{
			"move": "ask", "ask": map[string]any{"text": "Which?"}, "over": r.lastAs("bob", r.task)})
		require.Equal(t, http.StatusOK, status, out)
		var question string
		require.NoError(t, r.pool.QueryRow(context.Background(), `SELECT id::text FROM task_questions WHERE task_id = $1`, r.task).Scan(&question))
		status, out = r.as("ada", http.MethodPost, r.of(r.task)+"/questions/"+question+"/answer",
			map[string]any{"words": "that one"})
		require.Equal(t, http.StatusOK, status, out)
		status, out = r.asksOwner("/ask", asksBoxes("Go on?"))
		require.Equal(t, http.StatusNoContent, status, out)
		r.answered()
		require.Equal(t, "no", r.mark("tasks", "id"))
		return r
	}
	t.Run("none marked", func(t *testing.T) {
		r := round(t)
		assert.False(t, r.writesMarked())
	})
	for _, table := range []string{"task_questions", "task_answers", "task_errand_questions", "task_errand_answers"} {
		t.Run(table, func(t *testing.T) {
			r := round(t)
			execSQL(t, r.pool, `UPDATE `+table+` SET outside = true WHERE task_id = $1`, r.task)
			require.Equal(t, "no", r.mark("tasks", "id"), "the row alone")
			assert.True(t, r.writesMarked())
		})
	}
}

// beforeComments has then happen once a request is heard and before it
// reads the comments.
type beforeComments struct {
	task.Repository
	then func()
}

func (b beforeComments) Comments(ctx context.Context, org grn.GRN, viewer, id, after string, max int) ([]task.Comment, error) {
	b.then()
	return b.Repository.Comments(ctx, org, viewer, id, after, max)
}

// A marked comment that lands after a request is heard may be deleted
// before the next one, so reading it marks the run.
func TestTaskErrandMarks_AMarkedCommentReadMarksTheRun(t *testing.T) {
	r := newTaskRunSaying(t, saysNone)
	status, out := r.as("ada", http.MethodPost, r.of(r.task)+"/comments",
		map[string]any{"id": uuid.NewString(), "body": "from elsewhere"})
	require.Equal(t, http.StatusCreated, status, out)
	r.srv.WithTasks(beforeComments{Repository: r.tasks, then: func() {
		_, err := r.pool.Exec(context.Background(), `UPDATE task_comments SET outside = true WHERE task_id = $1`, r.task)
		assert.NoError(t, err)
	}})
	status, out = r.asRun(http.MethodGet, r.of(r.task)+"/comments", nil)
	require.Equal(t, http.StatusOK, status, out)
	require.Len(t, out["comments"], 1)
	r.srv.WithTasks(r.tasks)
	execSQL(t, r.pool, `DELETE FROM task_comments WHERE task_id = $1`, r.task)
	assert.True(t, r.writesMarked())
}

// What a PC says of outside words only makes its run more careful, so
// it is kept where the request is then refused.
func TestTaskErrandMarks_ARaiseIsKeptWhereTheWordIsRefused(t *testing.T) {
	r := newTaskRunSaying(t, saysNone)
	unmarked := `SELECT count(*) FROM task_errands WHERE id = $1 AND clean_run = runs`
	require.Equal(t, 1, countRows(t, r.pool, unmarked, r.errand))
	r.guards("no-errands", `forbid (principal, action == Iam::Action::"task.errand", resource);`)
	assert.Equal(t, http.StatusForbidden, r.keeps(map[string]any{"outside": true}))
	assert.Zero(t, countRows(t, r.pool, unmarked, r.errand))
}

// Asking and handing back need the right to write the task alone.
func TestTaskErrandMarks_ATokenThatOnlyWritesTasksAsksAndHandsBack(t *testing.T) {
	for route, body := range map[string]map[string]any{
		"/ask":       asksBoxes("Go on?"),
		"/hand-back": {"done": "a", "left": "b", "why": "c"},
	} {
		t.Run(route[1:], func(t *testing.T) {
			r := newTaskRun(t)
			status, out := r.exchanges("iam:task.write", r.held.key)
			require.Equal(t, http.StatusOK, status, out)
			r.held.token = out["access_token"].(string)
			status, out = r.asksOwner(route, body)
			assert.Equal(t, http.StatusNoContent, status, out)
		})
	}
}
