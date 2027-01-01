package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A page that was a task is in no to-do list once its organization's
// tasks are moved (garam-server ADR-0467 decision 17).
func TestTaskMove_APageThatWasATaskIsNoToDoAfterwards(t *testing.T) {
	h := newServiceHTTP(t)
	status, _, made := h.do("bob", http.MethodPost, "/v1/orgs/acme/cowork/nodes",
		map[string]any{"type": "todo", "name": "Pay the invoice"})
	require.Equal(t, http.StatusCreated, status, made)

	listed := func(path string) string {
		t.Helper()
		status, _, body := h.do("bob", http.MethodGet, "/v1/orgs/acme/cowork/"+path, nil)
		require.Equal(t, http.StatusOK, status, body)
		return fmt.Sprint(body)
	}
	paths := []string{"my-todos", "agenda/assigned"}
	for _, path := range paths {
		assert.Contains(t, listed(path), "Pay the invoice", path)
	}
	h.moveTasks(true)
	for _, path := range paths {
		assert.NotContains(t, listed(path), "Pay the invoice", path)
	}
}

// While an organization's tasks are moved, a page write that would change
// a task is refused and every other goes on (garam-server ADR-0467
// decision 18).
func TestTaskMove_AWriteThatWouldChangeATaskWaits(t *testing.T) {
	h := newServiceHTTP(t)
	const cowork = "/v1/orgs/acme/cowork"
	status, _, task := h.do("ada", http.MethodPost, cowork+"/tasks", map[string]any{"title": "Sweep"})
	require.Equal(t, http.StatusCreated, status, task)
	plain := h.page("Menu", "page")["id"].(string)
	id := task["page"].(string)
	h.moveTasks(false)

	waits := func(method, path string, body any) {
		t.Helper()
		status, _, out := h.do("ada", method, cowork+path, body)
		assert.Equal(t, http.StatusServiceUnavailable, status, "%s %s: %v", method, path, out)
		assert.Equal(t, "cowork.tasks_moving", out["reason"], "%s %s", method, path)
	}
	waits(http.MethodPost, "/tasks", map[string]any{"title": "Mop"})
	waits(http.MethodPost, "/nodes", map[string]any{"type": "todo", "name": "Dust"})
	waits(http.MethodDelete, "/nodes/"+id, nil)
	status, _, out := h.do("ada", http.MethodDelete, cowork+"/nodes/"+plain, nil)
	assert.Less(t, status, http.StatusBadRequest, "a page that is no task: %v", out)
	status, _, out = h.do("ada", http.MethodPost, cowork+"/nodes", map[string]any{"type": "page", "name": "Notes"})
	assert.Equal(t, http.StatusCreated, status, out)
}
