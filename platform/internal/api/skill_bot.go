package api

import (
	"context"
	"math"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The routes by which a bot reads the skills it is given, and the owner
// of a seat's bot accepts them (ADR-0429 decisions 6 and 8). What is
// given is the store's one rule (skill.Store.Offers).

// maxAccepted is the most skills one acceptance names: as many as are
// ever on.
const maxAccepted = skill.MaxOn

var (
	errSkillBot      = errorx.New(errorx.KindPermissionDenied, "only a bot of the organization reads the skills it is given")
	errSkillOwner    = errorx.New(errorx.KindPermissionDenied, "only the owner of the bot in the seat accepts its skills")
	errSkillAccepted = errorx.New(errorx.KindInvalidArgument, "an acceptance names 1 to 50 skills, each with its version")
)

// skillBot is a bot of the organization that calls for its own skills.
// No action is asked: what it is given is decided from who calls.
func (s *Server) skillBot(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.skills == nil {
		return nil, errorx.New(errorx.KindUnavailable, "skills are not configured")
	}
	u, err := s.actor(r)
	if err != nil {
		return nil, err
	}
	c, err := s.reachingCaller(r, orgSlug, u, org.ActionBotRead)
	if err != nil {
		return nil, err
	}
	// A bot declared on a cluster and a registered one share the type.
	if c.user.GRN.ServiceType != registration.ServiceType {
		return nil, errSkillBot
	}
	return c, nil
}

// ListBotSkills lists the skills the calling bot is given.
func (s *Server) ListBotSkills(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	out, err := s.botSkills(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) botSkills(r *http.Request, orgSlug apigen.Org) (apigen.BotSkillList, error) {
	var none apigen.BotSkillList
	c, err := s.skillBot(r, orgSlug)
	if err != nil {
		return none, err
	}
	offers, err := s.skills.Offers(r.Context(), c.org, c.user.GRN)
	if err != nil {
		return none, err
	}
	names, err := s.skillTeamNames(r, c, offers)
	if err != nil {
		return none, err
	}
	out := apigen.BotSkillList{Items: []apigen.BotSkill{}}
	for _, o := range offers {
		if o.Given == 0 {
			continue
		}
		v, err := s.skills.SkillVersion(r.Context(), c.org, o.ID, o.Given)
		if leftOut(err) {
			continue
		}
		if err != nil {
			return none, err
		}
		places := skillPlacesOf(o, names)
		out.Items = append(out.Items, apigen.BotSkill{Id: o.ID, Name: v.Name, Summary: v.Summary, Places: &places})
	}
	return out, nil
}

// skillTeamNames answers the names, by GRN, of the teams the offers
// come through that the calling bot may read. A token that does not
// carry iam:group.read reads none.
func (s *Server) skillTeamNames(r *http.Request, c *caller, offers []skill.Offer) (map[string]string, error) {
	through := map[string]bool{}
	for _, o := range offers {
		for _, team := range o.Through {
			through[team] = true
		}
	}
	if len(through) == 0 || requireScope(c.user, org.ActionGroupRead) != nil {
		return nil, nil
	}
	groups, err := s.orgs.ListGroups(r.Context(), c.org, listfilter.Filter{})
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	var asked []grn.GRN
	for _, g := range groups {
		if through[g.GRN.String()] {
			asked = append(asked, g.GRN)
			names[g.GRN.String()] = g.Name
		}
	}
	readable, err := readableSet(s, r, c, org.ActionGroupRead, slices.Clone(asked))
	if err != nil {
		return nil, err
	}
	for _, g := range asked {
		if !readable[g] {
			delete(names, g.String())
		}
	}
	return names, nil
}

// skillPlacesOf says every place o comes from (garam ADR-0523 decision
// 5): a team with no name is one the bot may not read.
func skillPlacesOf(o skill.Offer, names map[string]string) []apigen.BotSkillPlace {
	if o.ToAll {
		return []apigen.BotSkillPlace{{Kind: apigen.BotSkillPlaceOrganization}}
	}
	out := []apigen.BotSkillPlace{}
	if o.Named {
		out = append(out, apigen.BotSkillPlace{Kind: apigen.BotSkillPlaceBot})
	}
	for _, team := range o.Through {
		place := apigen.BotSkillPlace{Kind: apigen.BotSkillPlaceTeam}
		if name, ok := names[team]; ok {
			place.Name = &name
		}
		out = append(out, place)
	}
	return out
}

// GetBotSkill answers the text of a skill the calling bot is given; one
// it is not given is not found, as one that does not exist.
func (s *Server) GetBotSkill(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.SkillID) {
	out, err := s.botSkill(r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) botSkill(r *http.Request, orgSlug apigen.Org, id string) (apigen.BotSkillText, error) {
	var none apigen.BotSkillText
	c, err := s.skillBot(r, orgSlug)
	if err != nil {
		return none, err
	}
	offers, err := s.skills.Offers(r.Context(), c.org, c.user.GRN)
	if err != nil {
		return none, err
	}
	for _, o := range offers {
		if o.ID != id || o.Given == 0 {
			continue
		}
		v, err := s.skills.SkillVersion(r.Context(), c.org, o.ID, o.Given)
		if err != nil {
			return none, err
		}
		return apigen.BotSkillText{Id: o.ID, Name: v.Name, Body: v.Body, Version: v.Number}, nil
	}
	return none, skill.ErrUnknown
}

// leftOut says whether a version that was to be listed is left out of
// the list: deleted since it was offered, or one that does not open,
// which keeps no other skill back.
func leftOut(err error) bool {
	return errorx.IsKind(err, errorx.KindNotFound) || errorx.IsKind(err, errorx.KindDataLoss)
}

// skillsWaiting counts the skills that wait for the owner of bot, those
// the list of them leaves out not counted. One whose key is unavailable
// for now is counted, so that it keeps no list of seats back.
func (s *Server) skillsWaiting(ctx context.Context, of, bot grn.GRN) (int, error) {
	offers, err := s.skills.Offers(ctx, of, bot)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range offers {
		if !o.Waits() {
			continue
		}
		_, err := s.skills.SkillVersion(ctx, of, o.ID, o.InUse)
		if leftOut(err) {
			continue
		}
		if err != nil && !errorx.IsKind(err, errorx.KindUnavailable) {
			return 0, err
		}
		n++
	}
	return n, nil
}

// ownedSeat is the seat slug names whose bot the signed-in caller owns.
func (s *Server) ownedSeat(r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) (*caller, seat.Bot, error) {
	var none seat.Bot
	c, err := s.seatCall(r, s.reader, orgSlug)
	if err != nil {
		return nil, none, err
	}
	if s.skills == nil {
		return nil, none, errorx.New(errorx.KindUnavailable, "skills are not configured")
	}
	found, err := s.seats.Get(r.Context(), c.org, contact.SeatGRN(c.org, slug))
	if err != nil {
		return nil, none, err
	}
	if found.Bot == nil || found.Bot.Owner.GRN != c.user.GRN {
		return nil, none, errSkillOwner
	}
	m, err := s.orgs.GetMember(r.Context(), c.org, c.user.GRN)
	if err != nil {
		return nil, none, err
	}
	if m.SuspendedAt != nil {
		return nil, none, seat.ErrMemberSuspended
	}
	return c, *found.Bot, nil
}

// ListSeatSkills lists the skills that wait for the owner of the seat's
// bot.
func (s *Server) ListSeatSkills(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	out, err := s.seatSkills(r, orgSlug, slug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) seatSkills(r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) (apigen.SeatSkillList, error) {
	var none apigen.SeatSkillList
	c, bot, err := s.ownedSeat(r, orgSlug, slug)
	if err != nil {
		return none, err
	}
	offers, err := s.skills.Offers(r.Context(), c.org, bot.GRN)
	if err != nil {
		return none, err
	}
	out := apigen.SeatSkillList{Items: []apigen.SeatSkill{}}
	for _, o := range offers {
		if !o.Waits() {
			continue
		}
		v, err := s.skills.SkillVersion(r.Context(), c.org, o.ID, o.InUse)
		if leftOut(err) {
			continue
		}
		if err != nil {
			return none, err
		}
		item := apigen.SeatSkill{
			Skill: o.ID, Version: v.Number, Name: v.Name, Body: v.Body, AppliedBy: v.By, AppliedAt: v.At,
		}
		if o.Given != 0 {
			had, err := s.skills.SkillVersion(r.Context(), c.org, o.ID, o.Given)
			switch {
			case leftOut(err):
			case err != nil:
				return none, err
			default:
				item.Accepted = &apigen.SeatSkillAccepted{Version: had.Number, Name: had.Name, Body: had.Body}
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// AcceptSeatSkills accepts versions for the bot in the seat.
func (s *Server) AcceptSeatSkills(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	if err := s.acceptSkills(r, orgSlug, slug); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) acceptSkills(r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) error {
	c, bot, err := s.ownedSeat(r, orgSlug, slug)
	if err != nil {
		return err
	}
	var body apigen.SeatSkillAcceptance
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Items) == 0 || len(body.Items) > maxAccepted {
		return errSkillAccepted
	}
	accepted := make([]skill.Accepted, len(body.Items))
	for i, item := range body.Items {
		if item.Version < 1 || item.Version > math.MaxInt32 {
			return errSkillAccepted
		}
		accepted[i] = skill.Accepted{ID: item.Skill, Version: item.Version}
	}
	return s.skills.AcceptSkills(r.Context(), c.org, bot.GRN, c.user.GRN, accepted)
}
