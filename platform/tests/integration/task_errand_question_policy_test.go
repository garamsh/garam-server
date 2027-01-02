//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

func asksBoxes(text string) map[string]any {
	return map[string]any{"kind": "question", "text": text, "buttons": []any{
		map[string]any{"label": "All", "kind": "primary"}, map[string]any{"label": "None", "kind": "default"},
	}}
}

func (r taskRun) asksOwner(route string, body any) (int, map[string]any) {
	r.t.Helper()
	return r.asRun(http.MethodPost, "/v1/me/errands/"+r.errand+route, body)
}

// errandOf is the task's errand as who reads it.
func (r taskRun) errandOf(who string) map[string]any {
	r.t.Helper()
	status, out := r.as(who, http.MethodGet, r.of(r.task), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	e, _ := out["errand"].(map[string]any)
	return e
}

func (r taskRun) asked(who string) map[string]any {
	r.t.Helper()
	q, _ := r.errandOf(who)["question"].(map[string]any)
	require.NotNil(r.t, q)
	return q
}

func (r taskRun) answers(who, question string, answer map[string]any) (int, map[string]any) {
	r.t.Helper()
	return r.as(who, http.MethodPost, "/v1/me/errands/"+r.errand+"/questions/"+question+"/answer", answer)
}

// TestTaskErrandQuestion_TheBotAsksAndItsOwnerAnswersOnce holds ADR-0395
// decision 15 of a task (garam-server ADR-0467 decision 16).
func TestTaskErrandQuestion_TheBotAsksAndItsOwnerAnswersOnce(t *testing.T) {
	r := newTaskRun(t)
	for name, body := range map[string]map[string]any{
		"no text":         {"kind": "question"},
		"garam's own":     {"kind": "readers"},
		"a kind of later": {"kind": "vote", "text": "?"},
	} {
		status, out := r.asksOwner("/ask", body)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
	}

	status, out := r.asksOwner("/ask", asksBoxes("Count every box?"))
	require.Equal(t, http.StatusNoContent, status, out)
	status, out = r.asksOwner("/ask", asksBoxes("Once more?"))
	assert.Equal(t, http.StatusConflict, status, "its run is over: %v", out)

	assert.Equal(t, "asking", r.errandOf("ada")["state"])
	q := r.asked("ada")
	assert.Equal(t, "Count every box?", q["text"])
	assert.Equal(t, "question", q["kind"])
	assert.Equal(t, r.bot, q["by"].(map[string]any)["id"])
	assert.Len(t, q["buttons"], 2)
	assert.Equal(t, false, q["yours"])
	assert.NotContains(t, q, "presses")
	q = r.asked("bob")
	assert.Equal(t, true, q["yours"])
	assert.Equal(t, []any{}, q["presses"])
	id := q["id"].(string)
	var said []byte
	require.NoError(t, r.pool.QueryRow(context.Background(),
		`SELECT said FROM task_errand_questions WHERE id = $1`, id).Scan(&said))
	assert.NotContains(t, string(said), "Count every box", "sealed")

	status, out = r.answers("ada", id, map[string]any{"words": "yes"})
	assert.Equal(t, http.StatusNotFound, status, "not her errand: %v", out)
	status, out = r.answers("bob", uuid.NewString(), map[string]any{"words": "yes"})
	assert.Equal(t, http.StatusNotFound, status, "no such question: %v", out)
	for name, answer := range map[string]map[string]any{
		"nothing":           {},
		"two":               {"words": "yes", "button": 0},
		"no such button":    {"button": 2},
		"a button to let":   {"press": "let"},
		"a button to start": {"press": "start_over"},
	} {
		status, out = r.answers("bob", id, answer)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
		assert.Equal(t, "cowork.errand_answer", out["reason"], name)
	}

	status, out = r.answers("bob", id, map[string]any{"button": 1})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, r.task, out["id"], "the task is answered")
	assert.Equal(t, "waiting", out["errand"].(map[string]any)["state"])
	a := r.asked("ada")["answer"].(map[string]any)
	assert.Equal(t, "None", a["label"])
	assert.Equal(t, float64(1), a["button"])
	assert.Equal(t, r.user("bob").String(), a["by"].(map[string]any)["id"])
	assert.Equal(t, false, r.asked("bob")["yours"])
	status, out = r.answers("bob", id, map[string]any{"button": 0})
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.answered", out["reason"])
}

func TestTaskErrandQuestion_WhatIsHandedBackIsAnsweredInWords(t *testing.T) {
	r := newTaskRun(t)
	status, out := r.asksOwner("/hand-back", map[string]any{"done": "half", "left": "the rest", "why": "no key"})
	require.Equal(t, http.StatusNoContent, status, out)
	q := r.asked("bob")
	assert.Equal(t, "handed_back", q["kind"])
	assert.Equal(t, map[string]any{"done": "half", "left": "the rest", "why": "no key"}, q["handedBack"])
	assert.NotContains(t, q, "buttons")
	status, out = r.answers("bob", q["id"].(string), map[string]any{"button": 0})
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = r.answers("bob", q["id"].(string), map[string]any{"words": "here is the key's name"})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "here is the key's name", r.asked("bob")["answer"].(map[string]any)["words"])
}

func TestTaskErrandQuestion_IsRefusedToARunOrAnOwnerWhoLostTheRight(t *testing.T) {
	// asked has the run ask, and answers the question's ID.
	asked := func(t *testing.T) (taskRun, string) {
		r := newTaskRun(t)
		status, out := r.asksOwner("/ask", asksBoxes("Go on?"))
		require.Equal(t, http.StatusNoContent, status, out)
		return r, r.asked("bob")["id"].(string)
	}
	refused := func(t *testing.T, r taskRun, id string, status int, why string) {
		t.Helper()
		got, out := r.answers("bob", id, map[string]any{"button": 0})
		assert.Equal(t, status, got, out)
		assert.Equal(t, why, out["reason"])
		assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM task_errand_answers`))
	}
	t.Run("a token that only reads asks nothing", func(t *testing.T) {
		r := newTaskRun(t)
		key := dpoptest.NewKey(t)
		execSQL(t, r.pool, `UPDATE task_errands SET run_key = $2 WHERE id = $1`, r.errand, key.Thumbprint(t))
		status, out := r.exchanges("iam:task.read", key)
		require.Equal(t, http.StatusOK, status, out)
		r.held = heldToken{token: out["access_token"].(string), key: key}
		status, out = r.asksOwner("/ask", asksBoxes("Go on?"))
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM task_errand_questions`))
	})
	t.Run("taken back", func(t *testing.T) {
		r, id := asked(t)
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		require.Equal(t, http.StatusNoContent, status, out)
		refused(t, r, id, http.StatusConflict, "cowork.errand_over")
	})
	t.Run("the errand does not ask", func(t *testing.T) {
		r, id := asked(t)
		execSQL(t, r.pool, `UPDATE task_errands SET state = 'stopped', stopped_why = 'failed' WHERE id = $1`, r.errand)
		refused(t, r, id, http.StatusConflict, "cowork.errand_state")
	})
	t.Run("the organization turned errands off", func(t *testing.T) {
		r, id := asked(t)
		execSQL(t, r.pool, `UPDATE orgs SET errands = false`)
		refused(t, r, id, http.StatusForbidden, "cowork.errand_off")
	})
	t.Run("a policy forbids errands", func(t *testing.T) {
		r, id := asked(t)
		r.guards("no-errands", `forbid (principal, action == Iam::Action::"task.errand", resource);`)
		assert.Equal(t, false, r.asked("bob")["yours"])
		refused(t, r, id, http.StatusForbidden, "cowork.errand_forbidden")
	})
}

// TestTaskErrandQuestion_IsHeldToItsErrandAsItIsKept holds what the
// store reads again under the task's lock, after a request was let in.
func TestTaskErrandQuestion_IsHeldToItsErrandAsItIsKept(t *testing.T) {
	r := newTaskRun(t)
	ctx := context.Background()
	owner := r.user("bob").String()
	var session string
	require.NoError(t, r.pool.QueryRow(ctx, `SELECT session_id::text FROM task_errands WHERE id = $1`, r.errand).Scan(&session))
	e, err := r.tasks.OwnErrand(ctx, owner, r.errand)
	require.NoError(t, err)
	word := task.ErrandWord{Owner: owner, Bot: r.bot, ID: r.errand, Run: 1, Session: session, Key: r.key}
	asked := task.ErrandQuestion{Kind: task.ErrandAsksQuestion, Asks: rules.Question{Text: "Go on?"}}

	another := word
	another.Key = dpoptest.NewKey(t).Thumbprint(t)
	assert.ErrorIs(t, r.tasks.AskOwner(ctx, e, another, asked), task.ErrErrandState, "a key that holds no run")
	require.NoError(t, r.tasks.AskOwner(ctx, e, word, asked), "control")
	assert.ErrorIs(t, r.tasks.AskOwner(ctx, e, word, asked), task.ErrErrandState, "the run asked and is over")

	id := r.asked("bob")["id"].(string)
	status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
	require.Equal(t, http.StatusNoContent, status, out)
	words := task.ErrandAnswer{Words: "yes"}
	assert.ErrorIs(t, r.tasks.AnswerOwner(ctx, e, id, session, words, nil), task.ErrErrandOver, "taken back since")
}

// A run's question keeps the situation it is asked in, which its owner
// is answered, and one that is no plain text asks nothing (garam
// ADR-0520).
func TestTaskErrandQuestion_ItsSituationIsKeptAndHeldToPlainText(t *testing.T) {
	r := newTaskRun(t)
	body := asksBoxes("Count every box?")
	body["context"] = "See https://example.com"
	status, out := r.asksOwner("/ask", body)
	require.Equal(t, http.StatusBadRequest, status, out)

	body["context"] = "The shelves were filled last night."
	status, out = r.asksOwner("/ask", body)
	require.Equal(t, http.StatusNoContent, status, out)
	q := r.asked("bob")
	assert.Equal(t, "The shelves were filled last night.", q["context"])
	var said []byte
	require.NoError(t, r.pool.QueryRow(context.Background(),
		`SELECT said FROM task_errand_questions WHERE id = $1`, q["id"]).Scan(&said))
	assert.NotContains(t, string(said), "shelves", "sealed")
}
