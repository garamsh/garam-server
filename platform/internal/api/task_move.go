package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errTasksLeft is an old operation on tasks asked of an organization whose
// tasks have moved to the base (garam-server ADR-0467 decision 21).
var errTasksLeft = errorx.NewWithCode(errorx.KindFailedPrecondition, reasonUpdateNeeded,
	"tasks have moved: update the app", nil)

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

// tasksLeft reports whether the tasks of of have moved. While they are
// being moved the old rows still answer.
func (s *Server) tasksLeft(ctx context.Context, of grn.GRN) (bool, error) {
	if s.tasks == nil {
		return false, nil
	}
	switch err := s.tasks.Open(ctx, of); {
	case err == nil:
		return true, nil
	case errors.Is(err, task.ErrNotFound), errors.Is(err, task.ErrMoving):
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

// MoveReads answers the move of tasks who may read a page (garam-server
// ADR-0467 decision 17), each asked of the policy service as a call of
// theirs is. readers are whoever of an organization could.
func (s *Server) MoveReads(readers func(context.Context, grn.GRN) ([]document.ErrandReader, error)) document.MayRead {
	return func(ctx context.Context, of grn.GRN, page string, who []string) (map[string]bool, []string, error) {
		on := docOf(of, page)
		may := make(map[string]bool, len(who))
		var asked []string
		var questions []policydecision.Question
		for _, w := range who {
			may[w] = false
			q, ok, err := s.readerQuestion(ctx, w)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				asked, questions = append(asked, w), append(questions, q)
			}
		}
		if len(questions) > 0 {
			allowed, err := s.mayRead(ctx, questions, []grn.GRN{on})
			if err != nil {
				return nil, nil, err
			}
			for i, w := range asked {
				may[w] = allowed[i]
			}
		}
		for _, w := range who {
			if !may[w] {
				managers, err := s.managingPeople(ctx, of, on, readers)
				return may, managers, err
			}
		}
		return may, nil, nil
	}
}

// managingPeople is the people of of who manage the page on and may read it.
func (s *Server) managingPeople(
	ctx context.Context, of, on grn.GRN, readers func(context.Context, grn.GRN) ([]document.ErrandReader, error),
) ([]string, error) {
	all, err := readers(ctx, of)
	if err != nil {
		return nil, err
	}
	var people []policydecision.Question
	for _, r := range all {
		if g, err := grn.Parse(r.ID); err == nil && g.ServiceType == user.ServiceType {
			people = append(people, policydecision.Question{Subject: g})
		}
	}
	reads, err := s.mayRead(ctx, people, []grn.GRN{on})
	if err != nil {
		return nil, err
	}
	var out []string
	for i, q := range people {
		if !reads[i] {
			continue
		}
		q.Action, q.Resource, q.Probe = org.ActionDocumentManage, on, true
		decision, err := s.decisions.Evaluations(ctx, []policydecision.Question{q})
		if err != nil {
			return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		if decision[0].Allowed {
			out = append(out, q.Subject.String())
		}
	}
	return out, nil
}
