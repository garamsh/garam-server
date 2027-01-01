package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

const orgTasks = "/v1/orgs/acme/tasks"

// moveTasks marks acme's tasks as step 12 of ADR-0475 will: moving, and
// then moved.
func (h *coworkHTTP) moveTasks(moved bool) {
	h.t.Helper()
	_, err := h.db.Exec(context.Background(), `INSERT INTO task_moving (org_grn, moved_at)
		VALUES ($1, CASE WHEN $2::boolean THEN now() END)
		ON CONFLICT (org_grn) DO UPDATE SET moved_at = excluded.moved_at`, h.acme.String(), moved)
	require.NoError(h.t, err)
}

// asBeforeTheMove takes the mark every new organization is made with
// off the ones there are, so that they are as one made before the move.
func asBeforeTheMove(t testing.TB, db *pgxpool.Pool) {
	t.Helper()
	_, err := db.Exec(context.Background(), `DELETE FROM task_moving`)
	require.NoError(t, err)
}

func TestTaskHTTP_IsShutUntilTheOrganizationsTasksAreMoved(t *testing.T) {
	h := newCoworkHTTP(t)
	draft := map[string]any{"id": uuid.NewString(), "title": "Count"}

	status, _, body := h.do("ada", http.MethodPost, orgTasks, draft)
	assert.Equal(t, http.StatusNotFound, status, body)
	h.moveTasks(false)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draft)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	assert.Equal(t, "cowork.tasks_moving", body["reason"], body)
	h.moveTasks(true)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draft)
	assert.Equal(t, http.StatusCreated, status, body)
}

func TestTaskHTTP_ATaskIsMadeAnsweredAndSpokenOfByThoseInIt(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob").String()
	id := uuid.NewString()

	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count the parcels", "assignee": bob,
		"ask": map[string]any{"text": "Today?", "buttons": []any{map[string]any{"label": "Yes", "kind": "primary"}}},
	})
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, true, made["writes"])
	assert.Equal(t, float64(1), made["questions"])
	one := orgTasks + "/" + id

	status, _, _ = h.do("eve", http.MethodGet, one, nil)
	assert.Equal(t, http.StatusForbidden, status)

	status, _, asked := h.do("bob", http.MethodGet, one+"/questions", nil)
	require.Equal(t, http.StatusOK, status, asked)
	question := asked["questions"].([]any)[0].(map[string]any)
	assert.Equal(t, true, question["yours"])
	answer := one + "/questions/" + question["id"].(string) + "/answer"
	status, _, body := h.do("bob", http.MethodPost, answer, map[string]any{"button": 0})
	require.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("bob", http.MethodPost, answer, map[string]any{"words": "No"})
	assert.Equal(t, http.StatusConflict, status, body)
	assert.Equal(t, "Yes", body["question"].(map[string]any)["answer"].(map[string]any)["label"], body)

	status, _, said := h.do("bob", http.MethodPost, one+"/comments", map[string]any{"id": uuid.NewString(), "body": "By noon."})
	require.Equal(t, http.StatusCreated, status, said)
	status, _, list := h.do("ada", http.MethodGet, one+"/comments", nil)
	require.Equal(t, http.StatusOK, status, list)
	assert.Len(t, list["comments"], 1)
	assert.NotContains(t, list["comments"].([]any)[0], "unreadable")
	_, err := h.db.Exec(context.Background(), `UPDATE task_comments SET said = set_byte(said,
		octet_length(said) - 1, (get_byte(said, octet_length(said) - 1) + 1) % 256)
		WHERE task_id = $1`, id)
	require.NoError(t, err)
	status, _, list = h.do("ada", http.MethodGet, one+"/comments", nil)
	require.Equal(t, http.StatusOK, status, list)
	assert.Equal(t, true, list["comments"].([]any)[0].(map[string]any)["unreadable"], list)

	status, _, moves := h.do("ada", http.MethodGet, one+"/moves?pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, moves)
	assert.Len(t, moves["moves"], 1)
	assert.NotEmpty(t, moves["nextPageToken"])

	status, _, body = h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Read it", "links": []any{"grn:acme/iam/document/" + uuid.NewString()},
	})
	assert.Equal(t, http.StatusNotFound, status, body)
	page := h.page("Plans", "page")
	status, _, body = h.do("ada", http.MethodPost, orgTasks, map[string]any{"id": page["id"], "title": "Over a page"})
	assert.Equal(t, http.StatusConflict, status, body)

	status, _, body = h.do("bob", http.MethodDelete, one, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	status, _, body = h.do("ada", http.MethodDelete, one, nil)
	assert.Equal(t, http.StatusNoContent, status, body)
	status, _, _ = h.do("ada", http.MethodGet, one, nil)
	assert.Equal(t, http.StatusNotFound, status)
}
