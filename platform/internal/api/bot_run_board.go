package api

import (
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var (
	errStopOthers   = errorx.New(errorx.KindPermissionDenied,
		"a run is stopped by who asked for it or who may configure the bot")
)

// runPage is the most runs a page holds.
const runPage = 100

// runsAsked is a person's question about the runs of one bot, and what
// they may do with the bot.
type runsAsked struct {
	c      *caller
	bot    grn.GRN
	viewer botrun.Viewer
	chats  bool
}

func (s *Server) runsAskedBy(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (runsAsked, error) {
	// A session alone is taken, and a session is a person's.
	u, err := s.currentUser(r)
	if err != nil {
		return runsAsked{}, err
	}
	out := runsAsked{bot: botGRN(orgSlug, botSlug), viewer: botrun.Viewer{Who: u.GRN}}
	if out.c, err = s.callerIn(r, orgGRN(orgSlug), u); err != nil {
		return runsAsked{}, err
	}
	if s.runs == nil {
		return runsAsked{}, errNoBotRuns
	}
	// What the caller may do decides what they are answered, and is no
	// refusal of theirs to record.
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	if out.chats, err = s.allows(probe, out.c, out.bot, org.ActionBotChat); err != nil {
		return runsAsked{}, err
	}
	out.viewer.Configures, err = s.allows(probe, out.c, out.bot, org.ActionBotConfigure)
	return out, err
}

// readsRuns refuses who may neither chat with the bot nor configure it.
func (s *Server) readsRuns(r *http.Request, a runsAsked) error {
	if a.chats || a.viewer.Configures {
		return nil
	}
	return s.denial(r, a.c, a.c.org, a.bot, org.ActionBotChat)
}

// ListBotRuns answers the bot's runs of the last 90 days, the latest
// first. Requires iam:bot.chat or iam:bot.configure on the bot.
func (s *Server) ListBotRuns(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotRunsParams,
) {
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err == nil {
		err = s.readsRuns(r, a)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, runPage)
	if err != nil {
		writeError(w, err)
		return
	}
	q := botrun.ShownQuery{Org: a.c.org, Bot: a.bot, Viewer: a.viewer, Most: page.Size + 1}
	if params.State != nil {
		q.State = string(*params.State)
	}
	if !page.After.IsZero() {
		if q.BeforeAt, err = page.After.Time(); err == nil && uuid.Validate(page.After.ID) != nil {
			err = listfilter.ErrToken
		}
		if err != nil {
			writeError(w, err)
			return
		}
		q.BeforeID = page.After.ID
	}
	found, err := s.runs.Shown(r.Context(), q)
	if err != nil {
		writeError(w, err)
		return
	}
	found, next := listfilter.Cut(found, page, func(run botrun.Shown) listfilter.Cursor {
		return listfilter.At(run.BegunAt, run.ID)
	})
	runs, err := s.runsAsAPI(r, a, found)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.BotRunList{Runs: runs, NextPageToken: next})
}

// GetBotRun answers one run as ListBotRuns would list it, and no other.
func (s *Server) GetBotRun(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotRunID,
) {
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err == nil {
		err = s.readsRuns(r, a)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.runs.Shown(r.Context(), botrun.ShownQuery{
		Org: a.c.org, Bot: a.bot, Viewer: a.viewer, ID: id.String(), Most: 1,
	})
	if err == nil && len(found) == 0 {
		err = botrun.ErrNotFound
	}
	if err != nil {
		writeError(w, err)
		return
	}
	runs, err := s.runsAsAPI(r, a, found)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, runs[0])
}

// StopBotRun tells one run to stop. Is who asked for it, or requires
// iam:bot.configure on the bot: iam:bot.chat is not asked, so that one
// who lost it stops what they asked for.
func (s *Server) StopBotRun(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotRunID,
) {
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	run, err := s.runs.ForStop(r.Context(), a.c.org, a.bot, id.String(), a.viewer.Who)
	if err == nil && !run.Asked {
		listed := a.viewer.Whole(botrun.Shown{Kind: run.Kind}) || !run.Over && (a.chats || a.viewer.Configures)
		switch {
		case !listed:
			err = botrun.ErrNotFound
		case !a.viewer.Configures:
			err = errStopOthers
		}
	}
	if err == nil && !run.Over {
		err = s.runs.Stop(r.Context(), id.String())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runsAsAPI answers the runs as a is told them.
func (s *Server) runsAsAPI(r *http.Request, a runsAsked, found []botrun.Shown) ([]apigen.BotRun, error) {
	var people, tasks []string
	for _, run := range found {
		if !a.viewer.Whole(run) {
			continue
		}
		people = append(people, run.Askers...)
		if run.Task != "" {
			tasks = append(tasks, run.Task)
		}
	}
	var names taskViewing
	if len(people) > 0 {
		var err error
		if names, err = s.taskViewing(r, a.c, people); err != nil {
			return nil, err
		}
	}
	readable, err := s.readableTasks(r, a.c, tasks)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.BotRun, len(found))
	content := map[string][]**[]apigen.ContentSource{}
	for i, run := range found {
		id, err := uuid.Parse(run.ID)
		if err != nil {
			return nil, errorx.Wrap(err, "a run's ID", errorx.KindInternal)
		}
		open := run.State == botrun.Running
		out[i] = apigen.BotRun{
			Id: id, Bot: a.bot.String(), Kind: apigen.BotRunKind(run.Kind), State: apigen.BotRunState(run.State),
			StartedAt: run.BegunAt, MayStop: open && (run.Asked || a.viewer.Configures),
		}
		if !open {
			out[i].EndedAt = &run.EndedAt
		}
		// What was read for the run is told to who asked alone.
		if run.Asked {
			content[run.ID] = append(content[run.ID], &out[i].ContentFrom)
		}
		if !a.viewer.Whole(run) {
			continue
		}
		out[i].Outside = &run.Outside
		if len(run.Askers) > 0 {
			askers := names.people(run.Askers)
			out[i].Askers = &askers
		}
		if readable[run.Task] {
			on := grn.New(a.c.org.Identifier, "task", run.Task).String()
			out[i].On = &on
		}
	}
	return out, s.fillContentFrom(r.Context(), a.c.org, content)
}

// readableTasks answers which of the tasks c is in and may read.
func (s *Server) readableTasks(r *http.Request, c *caller, ids []string) (map[string]bool, error) {
	if len(ids) == 0 || s.tasks == nil {
		return nil, nil
	}
	allowed, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil || !allowed {
		return nil, err
	}
	read, err := s.tasks.Those(r.Context(), c.org, c.user.GRN.String(), ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(read))
	for _, t := range read {
		out[t.ID] = true
	}
	return out, nil
}
