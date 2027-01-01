package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// errandTaskRoutes are the routes an errand of a task reaches, each by
// its pattern: its task's, which names the task in the path, and the
// run's own word (garam-server ADR-0467 decision 16). Every other
// refuses it, one that is added later among them.
var errandTaskRoutes = map[string]bool{
	"POST /v1/me/errands/{errand}/keep":                true,
	"POST /v1/me/errands/{errand}/ask":                 true,
	"POST /v1/me/errands/{errand}/hand-back":           true,
	"GET /v1/orgs/{org}/cowork/pages":                  true,
	"POST /v1/orgs/{org}/cowork/pages":                 true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/edits":    true,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/comments": true,
	"GET /v1/orgs/{org}/cowork/pages/{page}":           true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/blocks":    true,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/comments":  true,
	"GET /v1/orgs/{org}/tasks/{task}":                  true,
	"GET /v1/orgs/{org}/tasks/{task}/moves":            true,
	"POST /v1/orgs/{org}/tasks/{task}/moves":           true,
	"GET /v1/orgs/{org}/tasks/{task}/questions":        true,
	"GET /v1/orgs/{org}/tasks/{task}/comments":         true,
	"POST /v1/orgs/{org}/tasks/{task}/comments":        true,
}

// taskErrandOf is the errand of a task that a token names, nil where it
// names none of a task. It is where the route is one such a run reaches
// and the path names the run's own task, which is read of the errand
// alone, before anything of who is in the task.
func (s *Server) taskErrandOf(r *http.Request, a identity.Accepted) (*user.Errand, error) {
	if s.tasks == nil {
		return nil, nil
	}
	e, err := s.tasks.HearErrand(r.Context(), task.ErrandWord{
		Owner: a.Owner.String(), Bot: a.Bot.String(), ID: a.Errand, Run: a.Run, Session: a.SessionID, Key: a.KeyThumbprint,
	})
	switch {
	case errors.Is(err, task.ErrUnknownErrand):
		return nil, nil
	case err != nil:
		return nil, meErrandError(err)
	case !errandTaskRoutes[r.Pattern]:
		return nil, identity.ErrInsufficientScope
	}
	if id := r.PathValue("task"); id != "" && id != e.Task {
		return nil, identity.ErrInsufficientScope
	}
	return &user.Errand{
		ID: e.ID, Org: e.Org, Task: e.Task, Bot: a.Bot, Run: a.Run, Session: a.SessionID, Key: a.KeyThumbprint,
		Clean: e.Clean, Conversation: e.Conversation,
	}, nil
}

// mayOnTaskErrand refuses a run whose owner may read their task no more,
// which ends the errand, an action the run's token or its owner does not
// hold, and a run where a policy forbids its owner errands. An empty
// action asks of the errand alone.
func (s *Server) mayOnTaskErrand(r *http.Request, c *caller, action string) error {
	on := c.user.Errand
	if on.Task == "" {
		return identity.ErrInsufficientScope
	}
	if action != "" {
		if err := identity.RequireScope(c.user.Scope, action); err != nil {
			return err
		}
	}
	reads, err := s.allows(r, c, c.org, org.ActionTaskRead)
	if err != nil {
		return err
	}
	if !reads {
		// Nobody could take it back or start it, and it would count
		// among the owner's 50.
		if err := s.endTaskErrand(r.Context(), c, task.ErrandUnreadable); err != nil {
			return err
		}
		return meErrandError(task.ErrErrandOver)
	}
	if action != "" && action != org.ActionTaskRead {
		allowed, err := s.allows(r, c, c.org, action)
		if err != nil {
			return err
		}
		if !allowed {
			return s.denial(r, c, c.org, c.org, action)
		}
	}
	allowed, err := s.allows(r, c, c.org, org.ActionTaskErrand)
	if err != nil {
		return err
	}
	if !allowed {
		return meErrandError(task.ErrErrandForbidden)
	}
	return nil
}

func (s *Server) endTaskErrand(ctx context.Context, c *caller, why task.ErrandEnd) error {
	return s.tasks.EndErrand(ctx, c.user.GRN.String(), c.user.Errand.ID, why)
}
