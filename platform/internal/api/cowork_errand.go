package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// statusesSeen answers in which of orgs, those marked, who may see a
// participant's status.
func (s *Server) statusesSeen(r *http.Request, who *user.User, orgs map[grn.GRN]bool) (map[grn.GRN]bool, error) {
	out := map[grn.GRN]bool{}
	for o, asked := range orgs {
		if !asked {
			continue
		}
		seen, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), &caller{org: o, user: who}, o, org.ActionPresenceRead)
		if err != nil {
			return nil, err
		}
		out[o] = seen
	}
	return out, nil
}

// errand is a task's live errand as the reader may know it: whether the
// bot waits or works is a status, and since when is its owner's alone.
func (v taskViewer) errand(e document.Errand) *apigen.CoworkErrand {
	out := &apigen.CoworkErrand{
		Id: e.ID, Bot: coworkPerson(e.Bot, e.BotName), Owner: v.person(e.Owner), State: apigen.CoworkErrandState(e.State),
	}
	if !v.statuses[e.Org] && (e.State == cowork.ErrandWaiting || e.State == cowork.ErrandWorking) {
		out.State = apigen.CoworkErrandGiven
	}
	if v.who == e.Owner {
		out.Since, out.Run = &e.Since, &e.Runs
	}
	return out
}

// errandOwner is who a route on the task of the page id acts for where
// only its assignee may: a person who may read the page, and no bot
// whatever its token was asked for.
func (s *Server) errandOwner(r *http.Request, orgSlug apigen.Org, id string) (*caller, error) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		return nil, err
	}
	if c.user.GRN.ServiceType != user.ServiceType {
		return nil, cowork.ErrTaskParty
	}
	return c, nil
}

// mayGiveErrand refuses unless the caller may write the page id and no
// policy forbids them an errand there. The bot writes the page for
// them, and the pick itself begins the task.
func (s *Server) mayGiveErrand(r *http.Request, c *caller, id string) error {
	if err := s.mayOn(r, c, id, org.ActionDocumentWrite); err != nil {
		return err
	}
	return s.mayErrand(r, c, id)
}

// mayErrand refuses where a policy forbids the caller an errand on the
// page id, which they may read.
func (s *Server) mayErrand(r *http.Request, c *caller, id string) error {
	page, err := documentGRN(c.org, id)
	if err != nil {
		return err
	}
	may, err := s.allows(r, c, page, org.ActionDocumentErrand)
	if err == nil && !may {
		err = document.ErrErrandForbidden
	}
	return err
}

// AssignTaskToMyBot has a personal bot of the caller's do a task that
// is theirs.
func (s *Server) AssignTaskToMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.errandOwner(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkErrandDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayGiveErrand(r, c, id); err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.AssignErrand(r.Context(), c.org, c.user.GRN.String(), id, document.ErrandDraft{
		ID: body.Id.String(), Bot: body.Bot, Over: body.Over, Replaces: chatQuery(body.Replaces),
	}); err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// ReleaseTaskFromMyBot takes a task of the caller's back from their
// bot.
func (s *Server) ReleaseTaskFromMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.errandOwner(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.ReleaseErrand(r.Context(), c.org, c.user.GRN.String(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RestartMyErrand has the bot of a stopped errand of the caller's start
// again.
func (s *Server) RestartMyErrand(w http.ResponseWriter, r *http.Request, id apigen.ErrandId) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ErrandRestart
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	e, err := s.cowork.Errand(r.Context(), u.GRN.String(), id.String())
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.errandOwner(r, e.Org.Identifier, e.Page)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayGiveErrand(r, c, e.Page); err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.RestartErrand(r.Context(), u.GRN.String(), e, body.Run); err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, e.Page)
}
