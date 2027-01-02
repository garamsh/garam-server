//go:build policyservice

package integration_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// moveUnlessForbidden moves the tasks of acme as `serve api` does, and
// reports whether it was left for its rules.
func (w *accessWorld) moveUnlessForbidden() bool {
	w.t.Helper()
	held, err := w.store.MoveTasksUnlessForbidden(context.Background(), w.acme, w.tasks, mayAll(),
		w.srv.MoveRules(w.tasks.OldestOwner))
	require.NoError(w.t, err)
	return held
}

// An organization whose rules, drafts too, forbid documents on more than
// one page is not moved and keeps the old operations, until an operator
// passes it (garam-server ADR-0494).
func TestTaskMoveRules_AnOrganizationForbiddingDocumentsIsLeft(t *testing.T) {
	everywhere := `forbid (principal, action == Iam::Action::"document.write", resource) when { context has reach };`
	for name, active := range map[string]bool{"in force": true, "a draft": false} {
		t.Run(name, func(t *testing.T) {
			w := newAccessWorld(t)
			if active {
				w.guards("no-reach-writes", everywhere)
			} else {
				w.drafts("no-reach-writes", everywhere)
			}
			require.True(t, w.moveUnlessForbidden())
			left, err := w.tasks.Forbidden(context.Background())
			require.NoError(t, err)
			require.Len(t, left, 1)
			assert.Equal(t, []string{"no-reach-writes"}, left[0].Rules)
			status, out := w.as("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", map[string]any{"title": "Old"})
			assert.Equal(t, http.StatusCreated, status, out)

			passed, err := w.tasks.Pass(context.Background(), w.acme)
			require.NoError(t, err)
			require.True(t, passed)
			assert.False(t, w.moveUnlessForbidden())
			status, out = w.as("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", map[string]any{"title": "New"})
			assert.Equal(t, http.StatusGone, status, out)
		})
	}
}

// Rules on one page keep nothing from being moved, and one that names no
// action is a rule of tasks already.
func TestTaskMoveRules_RulesOnAPageAndOfEveryActionLeaveNothing(t *testing.T) {
	w := newAccessWorld(t)
	page := w.page("Plan", "page")["id"].(string)
	w.listOnly(page, "bob")
	w.guards("not-this-page", `forbid (principal, action == Iam::Action::"document.read", resource == Iam::Document::"`+
		grn.New("acme", "document", page).String()+`");`)
	cy := w.user("cy").String()
	w.guards("nothing-for-cy", `forbid (principal == Iam::User::"`+cy+`", action, resource);`)

	require.False(t, w.moveUnlessForbidden())
	draft := func() map[string]any { return map[string]any{"id": uuid.NewString(), "title": "New"} }
	status, out := w.as("bob", http.MethodPost, orgTasks, draft())
	assert.Equal(t, http.StatusCreated, status, out)
	status, out = w.as("cy", http.MethodPost, orgTasks, draft())
	assert.Equal(t, http.StatusForbidden, status, "the rule of every action is one of tasks: %v", out)
}

// Rules that cannot be read move nothing, and are read again the next turn.
func TestTaskMoveRules_UnreadRulesMoveNothing(t *testing.T) {
	w := newAccessWorld(t)
	_, err := w.store.MoveTasksUnlessForbidden(context.Background(), w.acme, w.tasks, mayAll(),
		func(context.Context, grn.GRN) ([]string, error) { return nil, errors.New("no answer") })
	require.Error(t, err)
	status, out := w.as("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", map[string]any{"title": "Old"})
	assert.Equal(t, http.StatusCreated, status, out)
	assert.False(t, w.moveUnlessForbidden())
}
