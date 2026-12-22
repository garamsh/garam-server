package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// BotPlaces is what the switch routes read where an organization's
// declared bot is placed through: a live Bot declaration's instance,
// or bot.ErrBotNotFound.
type BotPlaces interface {
	BotPlace(ctx context.Context, bot grn.GRN) (grn.GRN, error)
}

// WithBotRecords serves a person's own bots and every bot's switch
// (ADR-0362 decisions 1 and 9, ADR-0368) from records, reading where an
// organization's declared bots are placed from places.
func (s *Server) WithBotRecords(records botrecord.Store, places BotPlaces) *Server {
	s.botRecords, s.botPlaces = records, places
	return s
}

// errNotAPerson refuses a personal bot route to a caller that is not a
// person: a registered bot holds no bot of its own.
var errNotAPerson = errorx.New(errorx.KindPermissionDenied, "only a person holds personal bots")

// personalCall is what a personal bot route reads before it acts: the
// signed-in person.
func (s *Server) personalCall(r *http.Request) (*user.User, error) {
	if s.botRecords == nil {
		return nil, errorx.New(errorx.KindUnavailable, "bot records are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if u.GRN.Organization != grn.RootOwner || u.GRN.ServiceType != user.ServiceType {
		return nil, errNotAPerson
	}
	return u, nil
}

// personalBotGRN is the personal bot the path names. An identifier no
// GRN can carry names no bot, so it is not found.
func personalBotGRN(slug apigen.PersonalBotSlug) (grn.GRN, error) {
	g := grn.New(grn.RootOwner, botrecord.ServiceType, slug)
	if !botrecord.IsPersonal(g) {
		return grn.GRN{}, botrecord.ErrBotNotFound
	}
	return g, nil
}

func personalBotToAPI(b botrecord.PersonalBot) apigen.PersonalBot {
	return apigen.PersonalBot{Grn: b.GRN.String(), Name: b.Name, CreatedAt: b.CreatedAt,
		SwitchedOffAt: b.SwitchedOffAt}
}

// ListPersonalBots answers the signed-in person's own bots.
func (s *Server) ListPersonalBots(w http.ResponseWriter, r *http.Request) {
	u, err := s.personalCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.botRecords.ListPersonal(r.Context(), u.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	var held map[grn.GRN]presence.Status
	if s.presences != nil && len(bots) > 0 {
		ids := make([]grn.GRN, 0, len(bots))
		for _, b := range bots {
			ids = append(ids, b.GRN)
		}
		if held, err = s.presences.OwnBots(r.Context(), ids, time.Now().UTC()); err != nil {
			writeError(w, err)
			return
		}
	}
	out := apigen.PersonalBotList{Bots: make([]apigen.PersonalBot, 0, len(bots))}
	for _, b := range bots {
		bot := personalBotToAPI(b)
		if s.presences != nil {
			status := apigen.PresenceState(cmp.Or(held[b.GRN], presence.Offline))
			bot.Status = &status
		}
		out.Bots = append(out.Bots, bot)
	}
	writeJSON(w, http.StatusOK, out)
}

// DeclarePersonalBot records a bot the signed-in person owns, under a
// GRN garam draws (ADR-0362 decision 1).
func (s *Server) DeclarePersonalBot(w http.ResponseWriter, r *http.Request) {
	u, err := s.personalCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.PersonalBotDeclaration
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	b, err := botrecord.DeclarePersonal(r.Context(), s.botRecords, u.GRN, req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, personalBotToAPI(b))
}

// DeletePersonalBot deletes one of the signed-in person's bots.
func (s *Server) DeletePersonalBot(w http.ResponseWriter, r *http.Request, slug apigen.PersonalBotSlug) {
	u, err := s.personalCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g, err := personalBotGRN(slug)
	if err == nil {
		err = s.botRecords.DeletePersonal(r.Context(), u.GRN, g)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SwitchOffPersonalBot switches one of the signed-in person's bots off
// (ADR-0362 decision 9).
func (s *Server) SwitchOffPersonalBot(w http.ResponseWriter, r *http.Request, slug apigen.PersonalBotSlug) {
	s.switchPersonalBot(w, r, slug, true)
}

// SwitchOnPersonalBot switches one of the signed-in person's bots on.
func (s *Server) SwitchOnPersonalBot(w http.ResponseWriter, r *http.Request, slug apigen.PersonalBotSlug) {
	s.switchPersonalBot(w, r, slug, false)
}

func (s *Server) switchPersonalBot(w http.ResponseWriter, r *http.Request, slug apigen.PersonalBotSlug, off bool) {
	u, err := s.personalCall(r)
	if err != nil {
		writeError(w, err)
		return
	}
	g, err := personalBotGRN(slug)
	if err != nil {
		writeError(w, err)
		return
	}
	b, err := s.botRecords.SwitchPersonal(r.Context(), u.GRN, g, off)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, personalBotToAPI(b))
}

// orgBotOn reads the organization's bot the path names, declared on a
// cluster by a live declaration or registered with it and not ended,
// and enforces action on it for the signed-in member. Any other
// identifier is botrecord.ErrBotNotFound, read only once the caller is
// a member, so a stranger learns nothing of which bots exist.
func (s *Server) orgBotOn(r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, action string) (grn.GRN, error) {
	if s.botRecords == nil || s.botPlaces == nil || s.registrations == nil {
		return grn.GRN{}, errorx.New(errorx.KindUnavailable, "bot records are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return grn.GRN{}, err
	}
	organization := orgGRN(orgSlug)
	c, err := s.callerIn(r, organization, u)
	if err != nil {
		return grn.GRN{}, err
	}
	g := bot.BotGRN(orgSlug, slug)
	if err := g.Validate(); err != nil {
		return grn.GRN{}, botrecord.ErrBotNotFound
	}
	held, err := s.orgHoldsBot(r.Context(), organization, g)
	if err != nil {
		return grn.GRN{}, err
	}
	if !held {
		return grn.GRN{}, botrecord.ErrBotNotFound
	}
	allowed, err := s.allows(r, c, g, action)
	if err != nil {
		return grn.GRN{}, err
	}
	if !allowed {
		return grn.GRN{}, s.denial(r, c, organization, g, action)
	}
	return g, nil
}

// orgHoldsBot reports whether organization holds g as a bot: a
// registration of it that has not ended, or a live Bot declaration
// placing it on one of the organization's instances.
func (s *Server) orgHoldsBot(ctx context.Context, organization, g grn.GRN) (bool, error) {
	registered, err := s.registrations.Get(ctx, g)
	switch {
	case err == nil:
		return registered.Organization == organization && registered.State != registration.StateEnded, nil
	case !errors.Is(err, registration.ErrBotNotFound):
		return false, err
	}
	place, err := s.botPlaces.BotPlace(ctx, g)
	switch {
	case errors.Is(err, bot.ErrBotNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return place.Organization == g.Organization, nil
}

func botSwitchToAPI(sw botrecord.Switch) apigen.BotSwitch {
	return apigen.BotSwitch{Bot: sw.Bot.String(), SwitchedOffAt: sw.SwitchedOffAt}
}

// GetBotSwitch answers whether an organization's bot is switched off.
func (s *Server) GetBotSwitch(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	g, err := s.orgBotOn(r, orgSlug, slug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	sw, err := s.botRecords.SwitchOf(r.Context(), orgGRN(orgSlug), g)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botSwitchToAPI(sw))
}

// SwitchOffBot switches an organization's bot off (ADR-0362 decision
// 9), for a holder of iam:bot.register on it.
func (s *Server) SwitchOffBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	s.switchOrgBot(w, r, orgSlug, slug, true)
}

// SwitchOnBot switches an organization's bot on again.
func (s *Server) SwitchOnBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug) {
	s.switchOrgBot(w, r, orgSlug, slug, false)
}

func (s *Server) switchOrgBot(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, off bool) {
	g, err := s.orgBotOn(r, orgSlug, slug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	sw, err := s.botRecords.SetSwitch(r.Context(), orgGRN(orgSlug), g, off)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botSwitchToAPI(sw))
}
