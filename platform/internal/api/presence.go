package api

import (
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithPresence gives the server the store of the organizations'
// presence and work items (ADR-0278). A server without it answers those
// routes unavailable.
func (s *Server) WithPresence(store presence.Store) *Server {
	s.presences = store
	return s
}

// presenceCall is what a presence or work route reads before it acts:
// the signed-in member of the organization, who holds action in it.
func (s *Server) presenceCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.presences == nil {
		return nil, errorx.New(errorx.KindUnavailable, "presence is not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

func workItemToAPI(i presence.Item) apigen.WorkItem {
	out := apigen.WorkItem{
		Id: i.ID, Assignee: i.Assignee, GivenBy: i.GivenBy, Title: i.Title,
		State: apigen.WorkState(i.State), CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if i.Context != "" {
		out.Context = &i.Context
	}
	return out
}

// ListPresence lists who of the organization is online.
func (s *Server) ListPresence(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListPresenceParams) {
	c, err := s.presenceCall(r, orgSlug, org.ActionPresenceRead)
	if err != nil {
		writeError(w, err)
		return
	}
	working := false
	if params.States != nil {
		for _, state := range *params.States {
			if state != apigen.PresenceStateWorking {
				writeError(w, errorx.New(errorx.KindInvalidArgument, "states names working alone"))
				return
			}
			working = true
		}
	}
	entries, err := s.presences.Entries(r.Context(), c.org, time.Now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	shown, err := s.sightOf(c).view(r, entries, working)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.PresenceList{Entries: shown})
}

// ReportPresence keeps the caller's status, or that of a registered bot
// the caller runs, which the policy service decides (ADR-0351).
func (s *Server) ReportPresence(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.presenceCall(r, orgSlug, org.ActionPresenceReport)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.PresenceReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	status, err := presence.ParseStatus(string(body.Status))
	if err != nil {
		writeError(w, err)
		return
	}
	current, err := s.currentSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	word := presence.PersonWord(c.org, c.user.GRN, current.session.ID, status)
	if body.Who != nil && *body.Who != c.user.GRN.String() {
		hosts, err := s.hostsBot(r, c, *body.Who)
		if err != nil {
			writeError(w, err)
			return
		}
		if !hosts {
			writeError(w, presence.ErrParticipant)
			return
		}
		bot, err := grn.Parse(*body.Who)
		if err != nil {
			writeError(w, presence.ErrParticipant)
			return
		}
		word = presence.BotWord(c.org, bot, presence.Doing{Status: status})
	}
	if err := s.presences.Report(r.Context(), word, time.Now().UTC()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReportRegisteredBotPresence keeps a registered bot's own status, as
// the bot's credential reports it (ADR-0279). A registration that is not
// active is not found, so a credential that outlived it reports nothing.
func (s *Server) ReportRegisteredBotPresence(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.presences == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "presence is not configured"))
		return
	}
	var body apigen.BotPresenceReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	status, err := presence.ParseStatus(string(body.Status))
	if err != nil {
		writeError(w, err)
		return
	}
	o := orgGRN(orgSlug)
	if ok, err := s.presences.ActiveBot(r.Context(), o, held.String()); err != nil {
		writeError(w, err)
		return
	} else if !ok {
		writeError(w, registration.ErrBotNotFound)
		return
	}
	if err := s.presences.Report(r.Context(), presence.BotWord(o, held, presence.Doing{Status: status}), time.Now().UTC()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListWorkItems lists what a member or bot has been given.
func (s *Server) ListWorkItems(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListWorkItemsParams) {
	c, err := s.presenceCall(r, orgSlug, org.ActionWorkRead)
	if err != nil {
		writeError(w, err)
		return
	}
	ok, err := s.presences.Participant(r.Context(), c.org, params.Assignee)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ok {
		writeError(w, presence.ErrParticipant)
		return
	}
	items, err := s.presences.Items(r.Context(), c.org, params.Assignee)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.WorkItemList{Items: make([]apigen.WorkItem, 0, len(items))}
	for _, i := range items {
		out.Items = append(out.Items, workItemToAPI(i))
	}
	writeJSON(w, http.StatusOK, out)
}

// GiveWork gives a work item to a member or a bot.
func (s *Server) GiveWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.presenceCall(r, orgSlug, org.ActionWorkGive)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.WorkDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	title, err := presence.Line(body.Title, presence.MaxTitle, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var ctx string
	if body.Context != nil {
		if ctx, err = presence.Line(*body.Context, presence.MaxContext, false); err != nil {
			writeError(w, err)
			return
		}
	}
	ok, err := s.presences.Participant(r.Context(), c.org, body.Assignee)
	if err != nil {
		writeError(w, err)
		return
	}
	if !ok {
		writeError(w, presence.ErrParticipant)
		return
	}
	item, err := s.presences.Give(r.Context(), c.org, c.user.GRN.String(), presence.Draft{Assignee: body.Assignee, Title: title, Context: ctx})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, workItemToAPI(item))
}

// ChangeWorkItem moves a work item to another state.
func (s *Server) ChangeWorkItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, itemID string) {
	c, err := s.presenceCall(r, orgSlug, org.ActionWorkUpdate)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.WorkChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	state, err := presence.ParseState(string(body.State))
	if err != nil {
		writeError(w, err)
		return
	}
	item, err := s.presences.Item(r.Context(), c.org, itemID)
	if err != nil {
		writeError(w, err)
		return
	}
	me := c.user.GRN.String()
	if item.Assignee != me && item.GivenBy != me {
		hosts, err := s.hostsBot(r, c, item.Assignee)
		if err != nil {
			writeError(w, err)
			return
		}
		if !hosts {
			writeError(w, presence.ErrNoItem)
			return
		}
	}
	item, err = s.presences.Change(r.Context(), c.org, itemID, state)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, workItemToAPI(item))
}

// hostsBot answers whether who is an active registered bot of the
// caller's organization that the policy service lets the caller run,
// iam:bot.pc-host on it: whoever runs a bot on their PC reports its
// presence and moves its work. The bot's owner holds that through the
// owner role on it, and no ownership is compared here (ADR-0351).
func (s *Server) hostsBot(r *http.Request, c *caller, who string) (bool, error) {
	active, err := s.presences.ActiveBot(r.Context(), c.org, who)
	if err != nil || !active {
		return false, err
	}
	bot, err := grn.Parse(who)
	if err != nil {
		return false, nil
	}
	return s.allows(r, c, bot, org.ActionBotPcHost)
}
