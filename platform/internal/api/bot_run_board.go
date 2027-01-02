package api

import (
	"context"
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
	errStopOthers = errorx.New(errorx.KindPermissionDenied,
		"a run is stopped by who asked for it or who may configure the bot")
	errRestartOthers = errorx.New(errorx.KindPermissionDenied, "a run is started again by who asked for it")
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
	// A suspended member is answered as one who left, their own runs
	// among what they are refused.
	member, err := s.orgs.GetMember(r.Context(), out.c.org, u.GRN)
	if err != nil {
		return runsAsked{}, err
	}
	if member.SuspendedAt != nil {
		return runsAsked{}, errorx.New(errorx.KindPermissionDenied, "not a member of this org")
	}
	if s.runs == nil {
		return runsAsked{}, errNoBotRuns
	}
	return out, nil
}

// rightsOf asks what the caller may do with the bot. That decides what
// they are answered, and is no refusal of theirs to record.
func (s *Server) rightsOf(r *http.Request, a *runsAsked) error {
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	var err error
	if a.chats, err = s.allows(probe, a.c, a.bot, org.ActionBotChat); err != nil {
		return err
	}
	a.viewer.Configures, err = s.allows(probe, a.c, a.bot, org.ActionBotConfigure)
	return err
}

// readsRuns is runsAskedBy for a read, which is refused to who may
// neither chat with the bot nor configure it.
func (s *Server) readsRuns(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (runsAsked, error) {
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err == nil {
		err = s.rightsOf(r, &a)
	}
	if err != nil || a.chats || a.viewer.Configures {
		return a, err
	}
	// Asked again as no probe, so that the refusal is recorded.
	d, err := s.asks(r, a.c, a.bot, org.ActionBotChat)
	if err == nil && !d.Allowed {
		err = s.denial(r, a.c, a.c.org, a.bot, org.ActionBotChat)
	}
	return a, err
}

// ListBotRuns answers the bot's runs of the last 90 days, the latest
// first. Requires iam:bot.chat or iam:bot.configure on the bot.
func (s *Server) ListBotRuns(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotRunsParams,
) {
	a, err := s.readsRuns(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, runPage)
	if err != nil {
		writeError(w, err)
		return
	}
	q := botrun.ShownQuery{Org: a.c.org, Bot: a.bot, Viewer: a.viewer}
	if params.State != nil {
		q.State = string(*params.State)
	}
	found, next, err := shownRuns(r.Context(), s.runs, q, page)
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
	writeJSON(w, http.StatusOK, apigen.BotRunList{Runs: runs, NextPageToken: next})
}

// shownRuns answers the page of the runs q asks for, and where the next
// begins.
func shownRuns(ctx context.Context, runs ShownRuns, q botrun.ShownQuery, page listfilter.Page) ([]botrun.Shown, *string, error) {
	q.Most = page.Size + 1
	if !page.After.IsZero() {
		at, err := page.After.Time()
		if err != nil || uuid.Validate(page.After.ID) != nil {
			return nil, nil, listfilter.ErrToken
		}
		q.BeforeAt, q.BeforeID = at, page.After.ID
	}
	found, err := runs.Shown(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	found, next := listfilter.Cut(found, page, func(run botrun.Shown) listfilter.Cursor {
		return listfilter.At(run.BegunAt, run.ID)
	})
	return found, next, nil
}

// GetBotRun answers one run as ListBotRuns would list it, and no other.
func (s *Server) GetBotRun(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotRunID,
) {
	a, err := s.readsRuns(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.runs.One(r.Context(), a.c.org, a.bot, id.String(), a.viewer)
	if err != nil {
		writeError(w, err)
		return
	}
	runs, err := s.runsAsAPI(r, a, []botrun.Shown{found})
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, runs[0])
}

// StopBotRun tells one run to stop. Is who asked for it, or requires
// iam:bot.configure on the bot. Who asked is asked nothing of the
// policy service: one who lost iam:bot.chat stops what they asked for,
// and so they do while that service does not answer.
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
		err = s.stopsOthers(r, &a, run)
	}
	// One that is over is told too: the store stops what was split from it.
	if err == nil {
		err = s.runs.Stop(r.Context(), id.String())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RestartBotRun has work that was cut off or set aside wait to start
// again, once. Is who asked for it, and requires iam:bot.chat on the
// bot.
func (s *Server) RestartBotRun(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotRunID,
) {
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	run, err := s.runs.ForStop(r.Context(), a.c.org, a.bot, id.String(), a.viewer.Who)
	if err == nil {
		err = s.restarts(r, &a, run)
	}
	if err == nil {
		err = s.runs.Restart(r.Context(), id.String())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// restarts judges a restart of run: not found where the caller did not
// ask for it and is not listed it, refused where they are listed it or
// may not chat with the bot.
func (s *Server) restarts(r *http.Request, a *runsAsked, run botrun.ToStop) error {
	if !run.Asked {
		if err := s.rightsOf(r, a); err != nil {
			return err
		}
		if !listedToOthers(a, run) {
			return botrun.ErrNotFound
		}
		return errRestartOthers
	}
	d, err := s.asks(r, a.c, a.bot, org.ActionBotChat)
	if err == nil && !d.Allowed {
		err = s.denial(r, a.c, a.c.org, a.bot, org.ActionBotChat)
	}
	return err
}

// listedToOthers reports whether a is listed the run though they did not
// ask for it.
func listedToOthers(a *runsAsked, run botrun.ToStop) bool {
	return a.viewer.Whole(botrun.Shown{Kind: run.Kind}) || !run.Over && (a.chats || a.viewer.Configures)
}

// stopsOthers judges a stop of a run the caller did not ask for: not
// found where they are not listed it, refused where they may not
// configure the bot.
func (s *Server) stopsOthers(r *http.Request, a *runsAsked, run botrun.ToStop) error {
	if err := s.rightsOf(r, a); err != nil {
		return err
	}
	switch {
	case !listedToOthers(a, run):
		return botrun.ErrNotFound
	case a.viewer.Configures:
		return nil
	}
	// Asked again as no probe, so that the refusal is recorded.
	d, err := s.asks(r, a.c, a.bot, org.ActionBotConfigure)
	if err == nil && !d.Allowed {
		err = errStopOthers
	}
	return err
}

// runsAsAPI answers the runs as a is told them.
func (s *Server) runsAsAPI(r *http.Request, a runsAsked, found []botrun.Shown) ([]apigen.BotRun, error) {
	var people, tasks, calls []string
	for _, run := range found {
		if !a.viewer.Whole(run) {
			continue
		}
		people = append(people, run.Askers...)
		if run.Task != "" {
			tasks = append(tasks, run.Task)
		}
		if run.Kind == botrun.KindSlack {
			calls = append(calls, run.ID)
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
	slack, err := s.slackOfRuns(r, a, calls)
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
			MayRestart: run.Restartable && run.Asked && a.chats,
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
		out[i].Outside, out[i].Slack = &run.Outside, slack[run.ID]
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
