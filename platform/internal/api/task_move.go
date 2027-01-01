package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// errTasksLeft is the refusal a write makes too, which meets a move that
// ended after its request was let through.
var errTasksLeft = document.ErrTasksLeft

// oldTaskPaths are the paths whose every operation is one of before the
// move (garam ADR-0475 decision 22).
var oldTaskPaths = map[string]bool{
	"/v1/orgs/{org}/cowork/tasks":                                             true,
	"/v1/orgs/{org}/cowork/tasks/{page}/errand":                               true,
	"/v1/orgs/{org}/cowork/pages/{page}/task":                                 true,
	"/v1/orgs/{org}/cowork/pages/{page}/tasks":                                true,
	"/v1/orgs/{org}/cowork/pages/{page}/task/moves":                           true,
	"/v1/orgs/{org}/cowork/pages/{page}/task/later":                           true,
	"/v1/orgs/{org}/cowork/pages/{page}/questions":                            true,
	"/v1/orgs/{org}/cowork/pages/{page}/questions/{question}/answer":          true,
	"/v1/orgs/{org}/cowork/pages/{page}/questions/{question}/withdraw":        true,
	"/v1/orgs/{org}/cowork/pages/{page}/room/meetings/{meeting}/action-items": true,
	"/v1/orgs/{org}/registered-bots/{bot}/cowork/tasks":                       true,
	"/v1/orgs/{org}/registered-bots/{bot}/cowork/notices":                     true,
	"/v1/orgs/{org}/registered-bots/{bot}/cowork/notices/read":                true,
}

// tasksLeft reports whether the tasks of of have moved.
func (s *Server) tasksLeft(ctx context.Context, of grn.GRN) (bool, error) {
	if s.tasks == nil {
		return false, nil
	}
	switch err := s.tasks.Open(ctx, of); {
	case err == nil:
		return true, nil
	case errors.Is(err, task.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// goneTasks refuses an old operation on tasks for an organization they have
// left, once its caller is known.
func (s *Server) goneTasks(r *http.Request, of grn.GRN) error {
	_, path, _ := strings.Cut(r.Pattern, " ")
	if !oldTaskPaths[path] {
		return nil
	}
	left, err := s.tasksLeft(r.Context(), of)
	if err != nil || !left {
		return err
	}
	return errTasksLeft
}

// orgsLeft answers which of orgs the tasks have left, and refuses where
// they have left each of them.
func (s *Server) orgsLeft(ctx context.Context, orgs []grn.GRN) (map[grn.GRN]bool, error) {
	out := map[grn.GRN]bool{}
	for _, of := range orgs {
		left, err := s.tasksLeft(ctx, of)
		if err != nil {
			return nil, err
		}
		if left {
			out[of] = true
		}
	}
	if len(orgs) > 0 && len(out) == len(orgs) {
		return nil, errTasksLeft
	}
	return out, nil
}
