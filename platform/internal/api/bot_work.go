package api

import (
	"context"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// What an organization's bots finished and what waits for a person (garam
// ADR-0490; ADR-0475 decision 5). Every member is told that there is such
// work, and who is in a task is told which.

// workKept is how long what a bot finished is counted and listed.
const workKept = 30 * 24 * time.Hour

func workSince() time.Time { return time.Now().Add(-workKept) }

// ListWorkBots implements apigen.ServerInterface.
func (s *Server) ListWorkBots(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListWorkBotsParams) {
	c, _, err := s.taskCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.bots.ListOwn(r.Context(), c.org, "", p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	bots, next := listfilter.Cut(bots, p, func(b bot.Own) listfilter.Cursor { return listfilter.Cursor{ID: b.GRN.String()} })
	bots, err = visible(s, r, c, org.ActionBotRead, bots, botOf)
	if err != nil {
		writeError(w, err)
		return
	}
	ids := botIDs(bots)
	finished, err := s.tasks.Finished(r.Context(), c.org, c.user.GRN.String(), ids, workSince())
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		writeError(w, err)
		return
	}
	judged := s.judged(r.Context(), bots)
	out := apigen.WorkBotList{Bots: make([]apigen.WorkBot, 0, len(bots)), NextPageToken: next}
	for _, b := range bots {
		out.Bots = append(out.Bots, apigen.WorkBot{
			Bot:               v.person(b.GRN.String()),
			ProvisioningState: optional(apigen.BotProvisioningState(b.ProvisioningState)),
			RuntimeState:      optional(apigen.BotRuntimeState(b.RuntimeState)),
			Availability:      judged[b.GRN],
			Finished:          finished[b.GRN.String()],
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// judged is the availability of those of bots that are on a cluster.
func (s *Server) judged(ctx context.Context, bots []bot.Own) map[grn.GRN]*apigen.ChatBotAvailability {
	var placed []grn.GRN
	for _, b := range bots {
		if b.ProvisioningState == "" {
			placed = append(placed, b.GRN)
		}
	}
	return s.availabilityOf(ctx, placed)
}

func botOf(b bot.Own) grn.GRN { return b.GRN }

func botIDs(bots []bot.Own) []string {
	out := make([]string, len(bots))
	for i, b := range bots {
		out[i] = b.GRN.String()
	}
	return out
}

// ListWorkWaiting implements apigen.ServerInterface.
func (s *Server) ListWorkWaiting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListWorkWaitingParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.bots.ListOwn(r.Context(), c.org, "", listfilter.Filter{})
	if err == nil {
		bots, err = visible(s, r, c, org.ActionBotRead, bots, botOf)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeWork(w, r, c, by, task.WorkListing{Bots: botIDs(bots)}, params.PageSize, params.PageToken)
}

// ListBotFinishedTasks implements apigen.ServerInterface.
func (s *Server) ListBotFinishedTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, params apigen.ListBotFinishedTasksParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	shown, err := s.bots.ListOwn(r.Context(), c.org, botGRN(orgSlug, slug).String(), listfilter.Filter{})
	if err == nil {
		shown, err = visible(s, r, c, org.ActionBotRead, shown, botOf)
	}
	if err == nil && len(shown) == 0 {
		err = bot.ErrBotNotFound
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeWork(w, r, c, by, task.WorkListing{Bots: botIDs(shown), DoneSince: workSince()}, params.PageSize, params.PageToken)
}

// writeWork answers a page of l, with each task as c may know it.
func (s *Server) writeWork(w http.ResponseWriter, r *http.Request, c *caller, by task.Actor, l task.WorkListing, size *apigen.PageSize, token *apigen.PageToken) {
	p, err := listfilter.ParsePage(size, nil, taskPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	l.Who, l.Max = by.ID, p.Size
	if token != nil {
		l.After = *token
	}
	if l.Named, err = s.workNamed(r, c, by); err != nil {
		writeError(w, err)
		return
	}
	listed, err := s.tasks.Work(r.Context(), c.org, l)
	if err != nil {
		writeError(w, err)
		return
	}
	work, err := asGiven(s, r, listed.Work, workIsMarked)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.WorkTaskList{Tasks: make([]apigen.WorkTask, 0, len(work)), NextPageToken: optional(listed.Next)}
	var named []task.State
	var bots []string
	for _, one := range work {
		bots = append(bots, one.Bot)
		if one.Task != nil {
			named = append(named, *one.Task)
		}
	}
	tasks, err := s.tasksAsAPI(r, c, named)
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.taskViewing(r, c, bots)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, one := range work {
		row := apigen.WorkTask{Bot: v.person(one.Bot), At: one.At}
		if one.Task != nil {
			said, _ := one.Task.Said()
			row.Task, row.Said, tasks = &tasks[0], optional(said), tasks[1:]
		}
		out.Tasks = append(out.Tasks, row)
	}
	writeJSON(w, http.StatusOK, out)
}

// workIsMarked reports whether a row holds outside words. One that names
// no task holds no words.
func workIsMarked(w task.Worked) bool {
	if w.Task == nil {
		return false
	}
	_, outside := w.Task.Said()
	return outside || w.Task.Outside
}

// workNamed are those who must all be in a task for c to be told what it
// is: a person themselves, and for a bot the bot, its owner and who asked
// it (garam ADR-0490 decision 5). There are none where c may read no task,
// or where who asked a run or a bot of the organization's is not known.
func (s *Server) workNamed(r *http.Request, c *caller, by task.Actor) ([]string, error) {
	if requireScope(c.user, org.ActionTaskRead) != nil {
		return nil, nil
	}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil || !may {
		return nil, err
	}
	if !by.Bot {
		return []string{by.ID}, nil
	}
	var asked []string
	if at := forRun(r); at != nil {
		if asked, err = s.runs.Askers(r.Context(), at.run.ID); len(asked) == 0 {
			return nil, err
		}
	} else if s.cards != nil {
		// Of more than one it says no more than two.
		if asked, err = s.cards.Askers(r.Context(), c.org, c.user.GRN); len(asked) > 1 {
			return nil, err
		}
	}
	if by.Owner != "" {
		asked = append(asked, by.Owner)
	}
	if err != nil || len(asked) == 0 {
		return nil, err
	}
	return append(asked, by.ID), nil
}
