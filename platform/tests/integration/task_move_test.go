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
