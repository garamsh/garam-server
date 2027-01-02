package api

import (
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// waitPage is how many waits are listed at once where none is asked for.
const waitPage = botwait.MaxPerBot

var (
	errNoWaits    = errorx.New(errorx.KindUnavailable, "the waits of bots are not configured")
	errWaitsOfBot = errorx.New(errorx.KindPermissionDenied, "only a bot on a cluster reads and makes its waits")
)

// WithWaits gives the server the waits of clusters' bots (garam
// ADR-0481 decision 14).
func (s *Server) WithWaits(store botwait.Store) *Server {
	s.waits = store
	return s
}

// waitsAsked is a question of a cluster's bot about its own waits, in a
// run of it.
type waitsAsked struct {
	org, bot grn.GRN
	run      string
}

// waitsBy admits the bot itself, at a run of it. That it is a cluster's
// is the store's to read: no other has a wait.
func (s *Server) waitsBy(r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) (waitsAsked, error) {
	if !delegatedPresented(r) {
		if _, err := s.currentUser(r); err != nil {
			return waitsAsked{}, err
		}
		return waitsAsked{}, errWaitsOfBot
	}
	u, err := s.delegated(r)
	if err != nil {
		return waitsAsked{}, err
	}
	if u.Errand != nil {
		return waitsAsked{}, identity.ErrInsufficientScope
	}
	if err := identity.RequireScope(u.Scope, message.ActionSend); err != nil {
		return waitsAsked{}, err
	}
	out := waitsAsked{org: orgGRN(orgSlug), bot: botGRN(orgSlug, botSlug)}
	if _, err := s.callerIn(r, out.org, u); err != nil {
		return waitsAsked{}, err
	}
	if out.bot != u.GRN {
		return waitsAsked{}, botwait.ErrNotFound
	}
	at := forRun(r)
	if at == nil {
		return waitsAsked{}, botrun.ErrNone
	}
	if s.waits == nil {
		return waitsAsked{}, errNoWaits
	}
	out.run = at.run.ID
	return out, nil
}

// ListBotWaits lists the waits not yet due of the conversation that a
// cluster's bot is in, the soonest first. What a run with outside words
// in it noted bears their mark.
func (s *Server) ListBotWaits(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, params apigen.ListBotWaitsParams,
) {
	a, err := s.waitsBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, waitPage)
	if err != nil {
		writeError(w, err)
		return
	}
	found, err := s.waits.List(r.Context(), a.org, a.bot, a.run, page.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	found, next := listfilter.Cut(found, page, func(one botwait.Wait) listfilter.Cursor { return listfilter.At(one.At, one.ID) })
	found, err = asGiven(s, r, found, func(one botwait.Wait) bool { return one.Outside })
	if err != nil {
		writeError(w, err)
		return
	}
	waits := make([]apigen.BotWait, 0, len(found))
	for _, one := range found {
		as, err := waitAsAPI(one)
		if err != nil {
			writeError(w, err)
			return
		}
		waits = append(waits, as)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.BotWaitList{Waits: waits, NextPageToken: next})
}

// CreateBotWait has the bot go on at a time with what it is at.
func (s *Server) CreateBotWait(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug) {
	a, err := s.waitsBy(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	// What a wait says to the bot is kept as long as it waits, and words of
	// Slack three days at most (ADR-0478 decision 12).
	if forRun(r).run.Kind == botrun.KindSlack {
		writeError(w, errRunRestricted)
		return
	}
	var body apigen.BotWaitDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	draft := botwait.Draft{ID: body.Id.String(), Org: a.org, Bot: a.bot, Run: a.run, At: body.At}
	if body.Note != nil {
		draft.Note = *body.Note
	}
	made, err := s.waits.Make(r.Context(), draft)
	if err != nil {
		writeError(w, err)
		return
	}
	// The same request again is answered its own words alone: the one
	// there is may be another run's.
	made.Note = draft.Note
	as, err := waitAsAPI(made)
	if err != nil {
		writeError(w, err)
		return
	}
	saysOwn(r)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, as)
}

// DeleteBotWait takes one back that is not yet due.
func (s *Server) DeleteBotWait(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botSlug apigen.BotSlug, id apigen.BotWaitID) {
	a, err := s.waitsBy(r, orgSlug, botSlug)
	if err == nil {
		err = s.waits.Delete(r.Context(), a.org, a.bot, a.run, id.String())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func waitAsAPI(w botwait.Wait) (apigen.BotWait, error) {
	id, err := uuid.Parse(w.ID)
	if err != nil {
		return apigen.BotWait{}, errorx.Wrap(err, "read a wait's ID", errorx.KindInternal)
	}
	return apigen.BotWait{Id: id, At: w.At, CreatedAt: w.CreatedAt, Note: optional(w.Note), Outside: &w.Outside}, nil
}
