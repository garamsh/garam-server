package api

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// automationPage is the most automations a page holds.
const automationPage = 100

var (
	errNoAutomations = errorx.New(errorx.KindUnavailable, "the automations of bots are not configured")
	errBotTurnsOn    = errorx.New(errorx.KindInvalidArgument, "a bot sends no on: its maker turns an automation on")
	errVersion       = errorx.New(errorx.KindInvalidArgument, "version is the automation's as it was read")
)

// WithAutomations gives the server the automations of clusters' bots
// (garam ADR-0481 decision 13).
func (s *Server) WithAutomations(store automation.Store) *Server {
	s.automations = store
	return s
}

// automationsAsked is a question about the automations of one bot, by a
// person or by the bot at a turn of theirs.
type automationsAsked struct {
	c      *caller
	bot    grn.GRN
	viewer automation.Viewer
	// run is the bot's, empty for a person.
	run string
}

// automationsBy answers who asks. A person is refused where they may
// neither chat with the bot nor configure it, and the bot where it is at
// no turn of one person's own.
func (s *Server) automationsBy(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (automationsAsked, error) {
	if s.automations == nil {
		return automationsAsked{}, errNoAutomations
	}
	if delegatedPresented(r) {
		return s.automationsByBot(r, orgSlug, botSlug)
	}
	a, err := s.readsRuns(r, orgSlug, botSlug)
	if err != nil {
		return automationsAsked{}, err
	}
	if _, err := s.clusterBotOf(r, orgSlug, botSlug); err != nil {
		return automationsAsked{}, err
	}
	return automationsAsked{c: a.c, bot: a.bot, viewer: automation.Viewer{
		Who: a.viewer.Who, Own: a.chats, Configures: a.viewer.Configures,
	}}, nil
}

// automationsByBot admits a cluster's bot to those of the person whose
// turn it is at, which they wrote and no words from outside are in.
func (s *Server) automationsByBot(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (automationsAsked, error) {
	u, err := s.delegated(r)
	if err != nil {
		return automationsAsked{}, err
	}
	if u.Errand != nil {
		return automationsAsked{}, identity.ErrInsufficientScope
	}
	if err := identity.RequireScope(u.Scope, message.ActionSend); err != nil {
		return automationsAsked{}, err
	}
	out := automationsAsked{bot: botGRN(orgSlug, botSlug)}
	if out.c, err = s.callerIn(r, orgGRN(orgSlug), u); err != nil {
		return automationsAsked{}, err
	}
	if out.bot != u.GRN {
		return automationsAsked{}, automation.ErrNotFound
	}
	if _, err := s.clusterBotOf(r, orgSlug, botSlug); err != nil {
		return automationsAsked{}, err
	}
	at := forRun(r)
	if at == nil || at.run.Kind != botrun.KindChat || at.run.Outside || s.runs == nil {
		return automationsAsked{}, automation.ErrMaker
	}
	maker, err := s.ownTurnOf(r, out, at.run.ID)
	if err != nil {
		return automationsAsked{}, err
	}
	out.viewer, out.run = automation.Viewer{Who: maker, Own: true}, at.run.ID
	return out, nil
}

// ownTurnOf is the one person who asked in the run of the bot a answers
// for, while they are a member, not suspended and may chat with it.
func (s *Server) ownTurnOf(r *http.Request, a automationsAsked, run string) (grn.GRN, error) {
	asked, err := s.runs.Askers(r.Context(), run)
	if err != nil {
		return grn.GRN{}, err
	}
	if len(asked) != 1 {
		return grn.GRN{}, automation.ErrMaker
	}
	maker, err := grn.Parse(asked[0])
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "read who asked in a bot run", errorx.KindInternal)
	}
	if maker.ServiceType != user.ServiceType {
		return grn.GRN{}, automation.ErrMaker
	}
	member, err := s.orgs.GetMember(r.Context(), a.c.org, maker)
	if errors.Is(err, org.ErrMemberNotFound) || err == nil && member.SuspendedAt != nil {
		return grn.GRN{}, automation.ErrMaker
	}
	if err != nil {
		return grn.GRN{}, err
	}
	person := &caller{org: a.c.org, user: &user.User{GRN: maker}}
	allowed, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), person, a.bot, org.ActionBotChat)
	if err == nil && !allowed {
		err = automation.ErrMaker
	}
	return maker, err
}

// ListBotAutomations lists the automations of a cluster's bot, the
// latest made first.
func (s *Server) ListBotAutomations(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotAutomationsParams,
) {
	a, err := s.automationsBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, automationPage)
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.automations.List(r.Context(), a.c.org, a.bot, a.viewer, page.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	found, next := listfilter.Cut(found, page, func(one automation.Automation) listfilter.Cursor {
		return listfilter.At(one.CreatedAt, one.ID)
	})
	automations, err := s.automationsAsAPI(r, a, found)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.BotAutomationList{Automations: automations, NextPageToken: next})
}

// GetBotAutomation answers one automation as ListBotAutomations would
// list it, and no other.
func (s *Server) GetBotAutomation(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotAutomationID,
) {
	a, err := s.automationsBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.automations.Find(r.Context(), a.c.org, a.bot, id.String(), a.viewer)
	s.writeAutomation(w, r, a, http.StatusOK, found, err)
}

// CreateBotAutomation makes one for who asks, or for the person whose
// turn the bot is at, off until they press its card.
func (s *Server) CreateBotAutomation(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	a, err := s.automationsBy(r, orgSlug, botSlug)
	if err == nil && !a.viewer.Own {
		err = s.denial(r, a.c, a.c.org, a.bot, org.ActionBotChat)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotAutomationDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	// One on new email is made here by nobody yet, and by a bot never.
	switch {
	case body.Email != nil && a.run != "":
		err = automation.ErrMaker
	case body.Email != nil || body.Schedule == nil:
		err = automation.ErrTrigger
	case body.On != nil && a.run != "":
		err = errBotTurnsOn
	}
	if err != nil {
		writeError(w, err)
		return
	}
	made, err := s.automations.Make(r.Context(), automation.Draft{
		ID: body.Id.String(), Org: a.c.org, Bot: a.bot, Maker: a.viewer.Who, Run: a.run, Schedule: scheduleAsked(*body.Schedule),
		Words: automation.Words{Instruction: body.Instruction, Allow: allowAsked(body.Allow)},
		On:    body.On == nil || *body.On,
	})
	s.writeAutomation(w, r, a, http.StatusCreated, made, err)
}

// UpdateBotAutomation changes one. Who may configure the bot and did not
// make it may turn it off alone.
func (s *Server) UpdateBotAutomation(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotAutomationID,
) {
	a, err := s.automationsBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotAutomationChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	switch {
	case body.Email != nil && a.run != "":
		err = automation.ErrMaker
	case body.Email != nil:
		err = automation.ErrTrigger
	case body.On != nil && a.run != "":
		err = errBotTurnsOn
	case body.Version < 1:
		err = errVersion
	}
	if err != nil {
		writeError(w, err)
		return
	}
	change := automation.Change{
		ID: id.String(), Org: a.c.org, Bot: a.bot, By: a.viewer, Run: a.run, Version: body.Version,
		Instruction: body.Instruction, On: body.On,
	}
	if body.Schedule != nil {
		schedule := scheduleAsked(*body.Schedule)
		change.Schedule = &schedule
	}
	if body.Allow != nil {
		allow := allowAsked(*body.Allow)
		change.Allow = &allow
	}
	after, err := s.automations.Change(r.Context(), change)
	s.writeAutomation(w, r, a, http.StatusOK, after, err)
}

// DeleteBotAutomation deletes one. Is its maker, whatever they may still
// do with the bot, or requires iam:bot.configure on it.
func (s *Server) DeleteBotAutomation(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotAutomationID,
) {
	if s.automations == nil {
		writeError(w, errNoAutomations)
		return
	}
	a, err := s.runsAskedBy(r, orgSlug, botSlug)
	if err == nil {
		err = s.rightsOf(r, &a)
	}
	if err == nil {
		err = s.automations.Delete(r.Context(), a.c.org, a.bot, id.String(),
			automation.Viewer{Who: a.viewer.Who, Own: true, Configures: a.viewer.Configures})
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeAutomation(
	w http.ResponseWriter, r *http.Request, a automationsAsked, status int, one automation.Automation, err error,
) {
	var out []apigen.BotAutomation
	if err == nil {
		out, err = s.automationsAsAPI(r, a, []automation.Automation{one})
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, out[0])
}

// automationsAsAPI answers found with the names of their makers.
func (s *Server) automationsAsAPI(r *http.Request, a automationsAsked, found []automation.Automation) ([]apigen.BotAutomation, error) {
	makers := make([]string, len(found))
	for i, one := range found {
		makers[i] = one.Maker.String()
	}
	var names taskViewing
	if len(makers) > 0 {
		var err error
		if names, err = s.taskViewing(r, a.c, makers); err != nil {
			return nil, err
		}
	}
	out := make([]apigen.BotAutomation, len(found))
	for i, one := range found {
		id, err := uuid.Parse(one.ID)
		if err != nil {
			return nil, errorx.Wrap(err, "an automation's ID", errorx.KindInternal)
		}
		out[i] = apigen.BotAutomation{
			Id: id, Maker: names.person(makers[i]), Schedule: scheduleShown(one.Schedule), On: one.On,
			Version: one.Version, CreatedAt: one.CreatedAt,
		}
		if !one.DueAt.IsZero() {
			out[i].DueAt = &one.DueAt
		}
		if !one.RanAt.IsZero() {
			out[i].RanAt = &one.RanAt
		}
		if one.OffFor != "" {
			because := apigen.BotAutomationOffBecause(one.OffFor)
			out[i].OffBecause = &because
		}
		if one.Words != nil {
			out[i].Instruction, out[i].Allow = &one.Words.Instruction, allowShown(one.Words.Allow)
		}
	}
	return out, nil
}

func scheduleAsked(s apigen.BotAutomationSchedule) automation.Schedule {
	out := automation.Schedule{Every: automation.Every(s.Every)}
	if s.Interval != nil {
		out.Interval = *s.Interval
	}
	if s.At != nil {
		out.At = *s.At
	}
	if s.TimeZone != nil {
		out.TimeZone = *s.TimeZone
	}
	if s.Days != nil {
		out.Days = *s.Days
	}
	return out
}

func scheduleShown(s automation.Schedule) *apigen.BotAutomationSchedule {
	out := &apigen.BotAutomationSchedule{Every: apigen.BotAutomationScheduleEvery(s.Every), At: optional(s.At), TimeZone: optional(s.TimeZone)}
	if s.Interval > 0 {
		out.Interval = &s.Interval
	}
	if len(s.Days) > 0 {
		out.Days = &s.Days
	}
	return out
}

func allowAsked(a apigen.BotAutomationAllow) automation.Allow {
	out := automation.Allow{Tools: a.Tools}
	for _, o := range a.Outputs {
		out.Outputs = append(out.Outputs, string(o))
	}
	return out
}

func allowShown(a automation.Allow) *apigen.BotAutomationAllow {
	out := &apigen.BotAutomationAllow{Tools: a.Tools, Outputs: make([]apigen.BotAutomationAllowOutputs, len(a.Outputs))}
	for i, o := range a.Outputs {
		out.Outputs[i] = apigen.BotAutomationAllowOutputs(o)
	}
	return out
}
