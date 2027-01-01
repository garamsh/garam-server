package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The routes under /v1/me/errands serve the errands of pages and of
// tasks (ADR-0475 decision 21). An organization's errands are the
// base's once its tasks are moved, and Cowork's until then, so what
// was copied is read in one place.

// findErrand answers one of owner's errands, of a task or of a page:
// exactly one of the two where it answers no error.
func (s *Server) findErrand(ctx context.Context, owner, id string) (*document.Errand, *task.OwnErrand, error) {
	if s.tasks != nil {
		e, err := s.tasks.OwnErrand(ctx, owner, id)
		switch {
		case err == nil:
			return nil, &e, nil
		case !errors.Is(err, task.ErrUnknownErrand):
			return nil, nil, err
		}
	}
	e, err := s.cowork.Errand(ctx, owner, id)
	if err != nil {
		return nil, nil, err
	}
	moved, err := s.tasksMoved(ctx, e.Org)
	if err == nil && moved {
		err = document.ErrUnknownErrand
	}
	if err != nil {
		return nil, nil, err
	}
	return &e, nil, nil
}

// tasksMoved reports whether the organization's tasks are the base's.
func (s *Server) tasksMoved(ctx context.Context, org grn.GRN) (bool, error) {
	if s.tasks == nil {
		return false, nil
	}
	err := s.tasks.Open(ctx, org)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, task.ErrMoving), errors.Is(err, task.ErrNotFound):
		return false, nil
	}
	return false, err
}

// meErrandError is err in the words these routes have for a refusal,
// which a PC of before reads too.
func meErrandError(err error) error {
	for _, as := range []struct{ of, is error }{
		{task.ErrUnknownErrand, document.ErrUnknownErrand},
		{task.ErrErrandState, document.ErrErrandState},
		{task.ErrErrandOver, document.ErrErrandOver},
		{task.ErrErrandPC, document.ErrErrandPC},
		{task.ErrErrandBot, document.ErrErrandBot},
		{task.ErrErrandBotOff, document.ErrErrandBotOff},
		{task.ErrErrandOff, document.ErrErrandOff},
		{task.ErrErrandForbidden, document.ErrErrandForbidden},
		{task.ErrErrandAnswer, document.ErrErrandAnswer},
		{task.ErrUnknownErrandQuestion, document.ErrUnknownErrandQuestion},
		{task.ErrAnswered, document.ErrAnswered},
		{rules.ErrParty, cowork.ErrTaskParty},
	} {
		if errors.Is(err, as.of) {
			return as.is
		}
	}
	return err
}

// taskErrandToAPI is an errand of a task as its owner's PC reads it,
// without whether the task is over.
func taskErrandToAPI(e task.OwnErrand) apigen.MyErrand {
	return apigen.MyErrand{
		Id: e.ID, Org: e.Org.Identifier, Page: e.Task, Task: &e.Task, Bot: e.Bot,
		State: apigen.MyErrandState(e.State), Run: e.Runs,
	}
}

// writeTaskErrand answers a task's errand as it stands now.
func (s *Server) writeTaskErrand(w http.ResponseWriter, r *http.Request, owner, id string) {
	e, err := s.tasks.OwnErrand(r.Context(), owner, id)
	var closed task.ErrandClosed
	if err == nil {
		closed, err = s.tasks.ErrandClosed(r.Context(), e)
	}
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	out := taskErrandToAPI(e)
	if closed.Why != "" {
		out.Closed = &apigen.ErrandClosed{Why: apigen.ErrandClosedWhy(closed.Why), At: closed.At}
	}
	writeJSON(w, http.StatusOK, out)
}

// taskErrandOwner is who a press on an errand of a task acts for: the
// assignee, who may write the organization's tasks and have a bot of
// theirs do them.
func (s *Server) taskErrandOwner(r *http.Request, e task.OwnErrand) (*caller, error) {
	c, err := s.errandCaller(r, e.Org.Identifier, org.ActionTaskWrite)
	if err != nil {
		if _, failed := s.endUnreadTaskErrands(r, func(live task.OwnErrand) bool { return live.ID == e.ID }); failed != nil {
			return nil, failed
		}
		return nil, err
	}
	may, err := s.allows(r, c, c.org, org.ActionTaskErrand)
	if err == nil && !may {
		err = document.ErrErrandForbidden
	}
	return c, err
}

// taskErrandsOf answers the errands of tasks a PC is to do or has in
// hand. One whose organization's tasks the caller may not read, or that
// the policy service does not answer for, is left out and stands.
func (s *Server) taskErrandsOf(r *http.Request, owner, pc, session string) ([]waitingErrand, error) {
	if s.tasks == nil {
		return nil, nil
	}
	errands, err := s.tasks.ErrandsOfPC(r.Context(), owner, pc, session)
	if err != nil {
		return nil, meErrandError(err)
	}
	reads := map[grn.GRN]bool{}
	var out []waitingErrand
	for _, e := range errands {
		may, asked := reads[e.Org]
		if !asked {
			_, err := s.errandCaller(r, e.Org.Identifier, org.ActionTaskRead)
			if err != nil {
				slog.WarnContext(r.Context(), "an errand is left out of its PC's list",
					slog.String("errand", e.ID), slog.String("error", err.Error()))
			}
			may = err == nil
			reads[e.Org] = may
		}
		if may {
			out = append(out, waitingErrand{e.Since, taskErrandToAPI(e)})
		}
	}
	return out, nil
}

// takeTaskErrand begins a run of a task's errand on the caller's PC.
func (s *Server) takeTaskErrand(w http.ResponseWriter, r *http.Request, current signedIn, e task.OwnErrand, body apigen.ErrandTake) {
	c, err := s.taskErrandOwner(r, e)
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	goes, err := s.goesOn(r, c, e)
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	run, err := s.tasks.TakeErrand(r.Context(), current.user.GRN.String(), e,
		task.ErrandTaker{
			PC: body.Pc, Session: current.session.ID, Key: body.Key, Clean: body.Outside != nil && !*body.Outside, Goes: goes,
		})
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	writeJSON(w, http.StatusOK, apigen.ErrandRun{
		Errand: taskErrandToAPI(run.Errand), Run: run.Errand.Runs, Conversation: run.Conversation, Fresh: run.Fresh,
	})
}

// restartTaskErrand has the bot of a stopped errand of a task start
// again, and answers the task.
func (s *Server) restartTaskErrand(w http.ResponseWriter, r *http.Request, e task.OwnErrand, run int) {
	c, err := s.taskErrandOwner(r, e)
	if err == nil {
		err = s.tasks.RestartErrand(r.Context(), c.user.GRN.String(), e, run)
	}
	if err != nil {
		writeError(w, meErrandError(err))
		return
	}
	t, err := s.tasks.Read(r.Context(), c.org, c.user.GRN.String(), e.Task)
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}
