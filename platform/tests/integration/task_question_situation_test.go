package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestTaskQuestion_ItKeepsItsSituationAndTakesSeveralAnswers holds garam
// ADR-0520 of a task's question, from the draft to the inbox and the
// answer.
func TestTaskQuestion_ItKeepsItsSituationAndTakesSeveralAnswers(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob").String()
	id := uuid.NewString()

	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count the parcels", "assignee": bob,
		"ask": map[string]any{
			"text": "Which shelves?", "context": "The shelves were filled last night.", "multiple": true,
			"buttons": []any{
				map[string]any{"label": "Top", "kind": "primary"},
				map[string]any{"label": "Low", "kind": "primary"},
			},
		},
	})
	require.Equal(t, http.StatusCreated, status, made)
	one := orgTasks + "/" + id
	asked := func() map[string]any {
		t.Helper()
		status, _, out := h.do("bob", http.MethodGet, one+"/questions", nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["questions"].([]any)[0].(map[string]any)
	}
	q := asked()
	assert.Equal(t, "The shelves were filled last night.", q["context"])
	assert.Equal(t, true, q["multiple"])

	status, _, inbox := h.do("bob", http.MethodGet, "/v1/me/inbox", nil)
	require.Equal(t, http.StatusOK, status, inbox)
	rows := inbox["rows"].([]any)
	require.Len(t, rows, 1)
	ask := rows[0].(map[string]any)["ask"].(map[string]any)
	assert.Equal(t, "The shelves were filled last night.", ask["context"])
	assert.Equal(t, true, ask["multiple"])

	status, _, body := h.do("bob", http.MethodPost, one+"/questions/"+q["id"].(string)+"/answer",
		map[string]any{"picks": []int{1, 0}})
	require.Equal(t, http.StatusOK, status, body)
	answer := asked()["answer"].(map[string]any)
	assert.Equal(t, []any{float64(0), float64(1)}, answer["picks"])
	assert.NotContains(t, answer, "button")
}
