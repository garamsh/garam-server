package api

import (
	"errors"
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
		Id: e.ID, Bot: errandBot(e.Bot, e.BotName, e.BotLook), Owner: v.person(e.Owner), State: apigen.CoworkErrandState(e.State),
	}
	if !v.statuses[e.Org] && (e.State == cowork.ErrandWaiting || e.State == cowork.ErrandWorking) {
		out.State = apigen.CoworkErrandGiven
	}
	if v.who == e.Owner {
		out.Since, out.Run = &e.Since, &e.Runs
	}
	out.Question = v.errandQuestion(e)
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
	if !c.user.InPerson() {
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
	d := document.ErrandDraft{ID: body.Id.String(), Bot: body.Bot, Over: body.Over, Replaces: chatQuery(body.Replaces)}
	err = s.cowork.AssignErrand(r.Context(), c.org, c.user.GRN.String(), id, d)
	if errors.Is(err, document.ErrErrands) {
		var ended bool
		ended, err = s.endUnreadable(r, c.user.GRN)
		switch {
		case err == nil && ended:
			err = s.cowork.AssignErrand(r.Context(), c.org, c.user.GRN.String(), id, d)
		case err == nil:
			err = document.ErrErrands
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, id)
}

// ReleaseTaskFromMyBot takes a task of the caller's back from their
// bot.
func (s *Server) ReleaseTaskFromMyBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkIn(r, orgSlug, s.actor)
	if err != nil {
		writeError(w, err)
		return
	}
	refused := s.mayOn(r, c, id, org.ActionDocumentRead)
	if !c.user.InPerson() {
		if refused == nil {
			refused = cowork.ErrTaskParty
		}
		writeError(w, refused)
		return
	}
	if refused != nil {
		// Whoever gave the errand takes it back though they may read the
		// page no more. Anybody else is told what a reader is.
		if errorx.KindOf(refused) != errorx.KindPermissionDenied && errorx.KindOf(refused) != errorx.KindNotFound {
			writeError(w, refused)
			return
		}
		if err := s.releaseUnread(r, c, id, refused); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.cowork.ReleaseErrand(r.Context(), c.org, c.user.GRN.String(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// releaseUnread ends the caller's live errand on the page id, which
// they may not read, and answers refused where they have none there.
func (s *Server) releaseUnread(r *http.Request, c *caller, id string, refused error) error {
	owner := c.user.GRN.String()
	live, err := s.cowork.LiveErrands(r.Context(), owner)
	if err != nil {
		return err
	}
	for _, e := range live {
		if e.Page == id && e.Org == c.org {
			return s.cowork.EndErrand(r.Context(), owner, e.ID, document.ErrandReleased)
		}
	}
	return refused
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
	e, ofTask, err := s.findErrand(r.Context(), u.GRN.String(), id.String())
	if err != nil {
		writeError(w, err)
		return
	}
	if ofTask != nil {
		s.restartTaskErrand(w, r, *ofTask, body.Run)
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
	if err := s.cowork.RestartErrand(r.Context(), u.GRN.String(), *e, body.Run); err != nil {
		writeError(w, err)
		return
	}
	s.writeTask(w, r, c, http.StatusOK, e.Page)
}
