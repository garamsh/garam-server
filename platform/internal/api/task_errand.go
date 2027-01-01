package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	rules "github.com/garamsh/garam/lib/task"
)

// The errand of a task (garam ADR-0398, ADR-0475 decision 18). Only the
// assignee gives it and takes it back, signed in themselves.

// errandCaller is the assignee's session on a task route of an
// organization whose tasks are moved. The contract takes a session
// alone, so no bot's credential and no token is read here.
func (s *Server) errandCaller(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, s.currentUser)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	if s.tasks == nil {
		return nil, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	return c, s.tasks.Open(r.Context(), c.org)
}

// GiveTaskToMyBot has a personal bot of the caller's do a task that is
// theirs.
func (s *Server) GiveTaskToMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, err := s.errandCaller(r, orgSlug, org.ActionTaskWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.TaskErrandDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	may, err := s.allows(r, c, c.org, org.ActionTaskErrand)
	if err == nil && !may {
		err = task.ErrErrandForbidden
	}
	if err != nil {
		writeError(w, err)
		return
	}
	d := task.ErrandDraft{ID: body.Id.String(), Bot: body.Bot, Over: body.Over, Replaces: chatQuery(body.Replaces)}
	t, err := s.tasks.GiveErrand(r.Context(), c.org, c.user.GRN.String(), id, d)
	s.writeTaskState(w, r, c, http.StatusOK, taskAny, t, err)
}

// TakeTaskFromMyBot takes a task of the caller's back from their bot. It
// is served where the organization turned errands off.
func (s *Server) TakeTaskFromMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.TaskID) {
	c, err := s.errandCaller(r, orgSlug, org.ActionTaskRead)
	if err == nil {
		err = s.tasks.TakeBackErrand(r.Context(), c.org, c.user.GRN.String(), id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// errandViewing is what the reader may know and do of errands, asked
// once for all the tasks of an answer.
type errandViewing struct {
	// may is what a task the reader is assigned answers, and empty
	// where the reader is no person in their own session.
	may apigen.TaskMayErrand
	// statuses is that the reader may see what a bot is doing.
	statuses bool
}

// errandsViewed asks the policy service what c may know and do of the
// errands of tasks. off is that the organization turned errands off, and
// writes that c may write its tasks.
func (s *Server) errandsViewed(r *http.Request, c *caller, tasks []task.State, off, writes bool) (errandViewing, error) {
	var out errandViewing
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	who := c.user.GRN.String()
	var mine, statuses bool
	for _, t := range tasks {
		mine = mine || c.user.InPerson() && t.Head.Assignee == who
		e := t.ErrandState()
		statuses = statuses || e == rules.ErrandWaiting || e == rules.ErrandWorking
	}
	switch {
	case !mine:
	case off:
		out.may = apigen.TaskMayErrandOff
	case !writes:
		out.may = apigen.TaskMayErrandForbidden
	default:
		may, err := s.allows(probe, c, c.org, org.ActionTaskErrand)
		if err != nil {
			return out, err
		}
		if out.may = apigen.TaskMayErrandForbidden; may {
			out.may = apigen.TaskMayErrandYes
		}
	}
	if statuses {
		seen, err := s.allows(probe, c, c.org, org.ActionPresenceRead)
		if err != nil {
			return out, err
		}
		out.statuses = seen
	}
	return out, nil
}

// errand is a task's live errand as the reader may know it: whether the
// bot waits or works is a status, and since when is its owner's alone.
func (v taskViewing) errand(e task.Errand) *apigen.TaskErrand {
	bot := v.person(e.Bot)
	// The name it had when it was picked, which is kept though the bot
	// is renamed or gone.
	bot.Name = e.BotName
	out := &apigen.TaskErrand{Id: e.ID, Bot: bot, Owner: v.person(e.Owner), State: apigen.TaskErrandState(e.State)}
	if !v.errands.statuses && (e.State == rules.ErrandWaiting || e.State == rules.ErrandWorking) {
		out.State = apigen.TaskErrandGiven
	}
	if v.who == e.Owner {
		out.Since, out.Run = &e.Since, &e.Runs
	}
	return out
}

// mayErrand is whether the reader may have a bot of theirs do a task
// whose assignee is given.
func (v taskViewing) mayErrand(assignee string) apigen.TaskMayErrand {
	if v.errands.may == "" || assignee != v.who {
		return apigen.TaskMayErrandNotAssignee
	}
	return v.errands.may
}
