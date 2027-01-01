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

// A request names its writer to the database, and a read of tasks is a
// transaction that takes no statement before its terms are set.
func TestTaskHTTP_EveryReadOfAMovedOrganizationsTasksAnswersASignedInPerson(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob").String()
	id := uuid.NewString()
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count the parcels", "assignee": bob,
	})
	require.Equal(t, http.StatusCreated, status, made)
	h.comment("ada", id, "Today.")

	for _, path := range []string{
		"/v1/me/tasks",
		"/v1/me/inbox",
		orgTasks + "?id=" + id,
		orgTasks + "?link=grn:acme/iam/task/" + id,
		orgTasks + "/" + id,
		orgTasks + "/" + id + "/moves",
		orgTasks + "/" + id + "/questions",
		orgTasks + "/" + id + "/comments",
	} {
		status, _, body := h.do("bob", http.MethodGet, path, nil)
		assert.Equal(t, http.StatusOK, status, "%s: %v", path, body)
	}
}
