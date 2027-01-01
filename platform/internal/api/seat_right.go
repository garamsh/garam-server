package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// roleHeldBy is the action the policy service takes, on the organization,
// for the proof that who links a role holds it (evidence_of in its
// policy_write.rs).
var roleHeldBy = map[org.Role]string{
	org.RoleOwner: org.ActionOrgDelete, org.RoleAdmin: org.ActionOrgUpdate, org.RoleMember: org.ActionOrgRead,
}

// ListBotSeatRights answers what the next bot of a seat may be given.
// What the policy service holds of the bot that left last is read the
// first time somebody asks.
func (s *Server) ListBotSeatRights(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCallAs(r, s.reader, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	address := contact.SeatGRN(c.org, slug)
	rights, left, err := s.seats.Rights(r.Context(), c.org, address)
	if err == nil && !left.IsZero() {
		if err = s.readLeft(r.Context(), c.org, address, left); err == nil {
			rights, _, err = s.seats.Rights(r.Context(), c.org, address)
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	rights = slices.DeleteFunc(rights, func(right seat.Right) bool { return right.Gone })
	views, err := s.rightViews(r, c, rights)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.BotSeatRightList{Rights: views})
}

// readLeft puts on a seat's list the roles somebody linked to the bot
// that left it by hand, and the other policies that name it, to be
// written again.
func (s *Server) readLeft(ctx context.Context, orgGRN, address, bot grn.GRN) error {
	if s.policyRelay == nil {
		return errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	naming, _, err := s.policyRelay.Naming(ctx, orgGRN, bot)
	if err != nil {
		return err
	}
	had := make([]seat.Right, 0, len(naming))
	for _, p := range naming {
		// The bot's own links are written for it wherever it is, so
		// there is nothing to write again.
		if p.Policy.ManagedBy == policyrelay.ManagedByBots {
			continue
		}
		if l := p.Body.Link; l != nil && l.Principal == bot {
			role := seat.Right{Kind: seat.RightRole, Resource: l.Resource.String(), Role: string(l.Role)}
			if role.Check(orgGRN) == nil {
				had = append(had, role)
				continue
			}
		}
		had = append(had, seat.Right{Kind: seat.RightPolicy, Resource: p.Policy.Name})
	}
	return s.seats.ReadLeft(ctx, orgGRN, address, bot, had)
}

// AddBotSeatRight puts an entry on a seat's list. What the caller may not
// read is not found, as what is not there.
func (s *Server) AddBotSeatRight(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotSeatRightDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	right := seat.Right{Kind: seat.RightKind(body.Kind), Resource: body.Resource}
	if body.Role != nil {
		right.Role = *body.Role
	}
	if err := right.Check(c.org); err != nil {
		writeError(w, err)
		return
	}
	readable, err := s.seesRights(r.Context(), c, []seat.Right{right})
	if err == nil && !readable[0] {
		err = seat.ErrRightUnknown
	}
	if err != nil {
		writeError(w, err)
		return
	}
	added, err := s.seats.AddRight(r.Context(), c.org, contact.SeatGRN(c.org, slug), right)
	if err != nil {
		writeError(w, err)
		return
	}
	views, err := s.rightViews(r, c, []seat.Right{added})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, views[0])
}

// RemoveBotSeatRight takes an entry off a seat's list.
func (s *Server) RemoveBotSeatRight(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, right apigen.SeatRightID) {
	c, err := s.seatCallAs(r, s.manager, orgSlug, org.ActionBotRegister)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.seats.RemoveRight(r.Context(), c.org, contact.SeatGRN(c.org, slug), right); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// mayConfirm refuses unless every entry named is on the seat's list and
// is one the caller may give themself.
func (s *Server) mayConfirm(r *http.Request, c *caller, address grn.GRN, ids []string) error {
	if len(ids) > seat.MaxConfirmed {
		return errorx.New(errorx.KindInvalidArgument, "a request confirms at most 500 entries")
	}
	if len(ids) == 0 {
		return nil
	}
	list, _, err := s.seats.Rights(r.Context(), c.org, address)
	if err != nil {
		return err
	}
	named := make([]seat.Right, len(ids))
	for i, id := range ids {
		at := slices.IndexFunc(list, func(right seat.Right) bool { return right.ID == id && !right.Gone })
		if at < 0 {
			return seat.ErrChanged
		}
		if named[i] = list[at]; named[i].Kind == seat.RightPolicy {
			return seat.ErrPolicyRight
		}
	}
	if err := s.restsOnRights(r, named); err != nil {
		return err
	}
	may, err := s.givable(r.Context(), c.org, c.user.GRN, named)
	if err != nil {
		return err
	}
	var refused []string
	for i, right := range named {
		if !may[i] {
			refused = append(refused, right.ID)
		}
	}
	if len(refused) > 0 {
		return seat.ErrRightsRefused(refused)
	}
	return nil
}

// restsOnRights says that what is asked next rests on what rights are of
// and on others.
func (s *Server) restsOnRights(r *http.Request, rights []seat.Right, others ...grn.GRN) error {
	if err := s.restsOn(r, append(givenOn(rights), others...)...); err != nil {
		return err
	}
	var pages []string
	for _, right := range rights {
		if right.Kind == seat.RightPage {
			pages = append(pages, right.Resource)
		}
	}
	return s.restsOnPages(r, pages...)
}

// givenOn are the teams and the projects rights are of.
func givenOn(rights []seat.Right) []grn.GRN {
	var out []grn.GRN
	for _, right := range rights {
		of, err := grn.Parse(right.Resource)
		if err == nil && (of.ServiceType == org.ServiceTypeGroup || of.ServiceType == org.ServiceTypeProject) {
			out = append(out, of)
		}
	}
	return out
}

// givable answers, for each of rights, whether giver may give it now, by
// the question the route that gives one alone asks. A policy is never
// given.
func (s *Server) givable(ctx context.Context, orgGRN, giver grn.GRN, rights []seat.Right) ([]bool, error) {
	out := make([]bool, len(rights))
	var asked []policydecision.Question
	var of []int
	ask := func(i int, action string, on grn.GRN) {
		asked, of = append(asked, policydecision.Question{Subject: giver, Action: action, Resource: on}), append(of, i)
	}
	// A role's evidence is asked with the permits left out.
	askRoles := func(i int, roles ...string) {
		for _, role := range roles {
			ask(i, evidenceOf(role), orgGRN)
			asked[len(asked)-1].WithoutPermits = true
		}
	}
	// What the rights are of is already rested on.
	askPlace := func(i int, place grn.GRN) error {
		at, err := s.rolesAt(ctx, orgGRN, place, func(...grn.GRN) error { return nil }, giver)
		if err != nil {
			return err
		}
		askRoles(i, at.roles...)
		holds, err := s.holdsGiven(ctx, policydecision.Question{Subject: giver}, orgGRN, at.named)
		if err != nil {
			return err
		}
		if !holds {
			ask(i, org.ActionPermitWrite, orgGRN)
		}
		return nil
	}
	for i, right := range rights {
		if right.Gone {
			continue
		}
		out[i] = true
		switch right.Kind {
		case seat.RightTeam:
			team, err := grn.Parse(right.Resource)
			if err != nil {
				return nil, errorx.Wrap(err, "parse team", errorx.KindInternal)
			}
			ask(i, org.ActionGroupMemberAdd, team)
			// A member holds what the team was granted (ADR-0363 item 4).
			grants, err := s.orgs.ListGroupGrants(ctx, team)
			if err != nil {
				return nil, err
			}
			if len(grants) > 0 {
				ask(i, org.ActionGroupGrant, orgGRN)
			}
			if err := askPlace(i, team); err != nil {
				return nil, err
			}
		case seat.RightProject:
			project, err := grn.Parse(right.Resource)
			if err != nil {
				return nil, errorx.Wrap(err, "parse project", errorx.KindInternal)
			}
			ask(i, org.ActionProjectMemberAdd, project)
			if err := askPlace(i, project); err != nil {
				return nil, err
			}
		case seat.RightRole:
			ask(i, org.ActionPolicyLink, orgGRN)
			askRoles(i, right.Role)
		case seat.RightPage:
			ask(i, org.ActionDocumentManage, docOf(orgGRN, right.Resource))
		case seat.RightAppConnection:
			ask(i, org.ActionConnectionManage, orgGRN)
		case seat.RightPolicy:
			out[i] = false
		}
	}
	may, err := s.answers(ctx, asked)
	if err != nil {
		return nil, err
	}
	for q, i := range of {
		out[i] = out[i] && may[q]
	}
	return out, nil
}

// seesRights answers, for each of rights, whether c may read what it is of.
// The organization, an app connection and a policy are named to every
// administrator.
func (s *Server) seesRights(ctx context.Context, c *caller, rights []seat.Right) ([]bool, error) {
	out := make([]bool, len(rights))
	var asked []policydecision.Question
	var of []int
	for i, right := range rights {
		q := partiesOf(c.user)
		q.Resource, _ = grn.Parse(right.Resource)
		switch {
		case right.Kind == seat.RightPage:
			q.Action, q.Resource = org.ActionDocumentRead, docOf(c.org, right.Resource)
		case q.Resource.ServiceType == org.ServiceTypeGroup:
			q.Action = org.ActionGroupRead
		case q.Resource.ServiceType == org.ServiceTypeProject:
			q.Action = org.ActionProjectRead
		default:
			out[i] = true
			continue
		}
		asked, of = append(asked, q), append(of, i)
	}
	may, err := s.answers(ctx, asked)
	for q := range may {
		out[of[q]] = may[q]
	}
	return out, err
}

// rightViews renders rights for c, who is told what each is called where
// they may read it.
func (s *Server) rightViews(r *http.Request, c *caller, rights []seat.Right) ([]apigen.BotSeatRight, error) {
	may, err := s.givable(r.Context(), c.org, c.user.GRN, rights)
	if err != nil {
		return nil, err
	}
	readable, err := s.seesRights(r.Context(), c, rights)
	if err != nil {
		return nil, err
	}
	var pages []string
	for i, right := range rights {
		if right.Kind == seat.RightPage && readable[i] {
			pages = append(pages, right.Resource)
		}
	}
	titles := map[string]string{}
	if len(pages) > 0 && s.cowork != nil {
		if titles, err = s.cowork.PageTitles(r.Context(), c.org, pages); err != nil {
			return nil, err
		}
	}
	out := make([]apigen.BotSeatRight, len(rights))
	for i, right := range rights {
		out[i] = apigen.BotSeatRight{
			Id: right.ID, Kind: apigen.BotSeatRightKind(right.Kind), Resource: right.Resource, Role: given(right.Role), Givable: may[i],
		}
		if readable[i] {
			out[i].Name = given(right.Name + titles[right.Resource])
		}
	}
	return out, nil
}

// TellSeatRoles tells the policy service, every every until ctx ends, of
// the roles an acceptance gave and its own request did not tell.
func (s *Server) TellSeatRoles(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.tellSeatRoles(ctx)
		}
	}
}

func (s *Server) tellSeatRoles(ctx context.Context) {
	due, err := s.seats.RolesDue(ctx, grn.GRN{})
	if err != nil {
		slog.WarnContext(ctx, "the roles of bots in seats were not read", slog.String("error", err.Error()))
		return
	}
	for _, role := range due {
		// A role is linked to a bot the policy service has.
		err := s.awaitMarks(ctx, role.Organization.String(), botMarks(role.Bot)...)
		if err == nil {
			err = s.tellRole(ctx, role)
		}
		if err != nil {
			slog.WarnContext(ctx, "a role of a bot in a seat was not told",
				slog.String("bot", role.Bot.String()), slog.String("error", err.Error()))
		}
	}
}

// tellRolesOf tells the policy service of the roles a bot was given with
// its seat. Where it does not answer they are stored and told later.
func (s *Server) tellRolesOf(ctx context.Context, bot grn.GRN) error {
	due, err := s.seats.RolesDue(ctx, bot)
	if err != nil {
		return err
	}
	for _, role := range due {
		if err := s.tellRole(ctx, role); err != nil {
			slog.WarnContext(ctx, "a role of a bot in a seat was not told",
				slog.String("bot", bot.String()), slog.String("error", err.Error()))
			return namesStored(policyfeed.ErrNotApplied, role.Organization.String())
		}
	}
	return nil
}

// tellRole links one role as the policy of who confirmed it, so that it
// is listed and taken away as any role somebody linked. One the policy
// service refuses them is left out, and one of a bot that left while it
// was told is taken again.
func (s *Server) tellRole(ctx context.Context, role seat.Role) error {
	if s.policyRelay == nil {
		return errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	scope := policyrelay.ScopeTeamOrProject
	if role.Resource == role.Organization {
		scope = policyrelay.ScopeOrganization
	}
	// A role told while a request is served is part of its change; one
	// told later by the sweep names none.
	change, err := s.standingChange(ctx, role.Organization)
	if err != nil {
		return err
	}
	write := policyrelay.Write{Writer: role.By, Org: role.Organization, ID: role.Policy, Change: change}
	err = s.policyRelay.Create(ctx, write, string(role.Role)+" for "+role.Bot.Identifier, policyrelay.Body{
		Kind: policyrelay.KindRoleLink,
		Link: &policyrelay.RoleLink{Role: policyrelay.Role(role.Role), Scope: scope, Principal: role.Bot, Resource: role.Resource},
	})
	if err == nil || errorx.IsKind(err, errorx.KindAlreadyExists) {
		err = s.policyRelay.Activate(ctx, write)
	}
	if errors.Is(err, orgfence.ErrBusy) {
		// Who confirmed it is being changed, and whether they may still give
		// it is asked later.
		return err
	}
	given := err == nil
	switch errorx.KindOf(err) {
	case errorx.KindPermissionDenied, errorx.KindInvalidArgument, errorx.KindNotFound, errorx.KindFailedPrecondition:
		err = nil
	}
	if err != nil {
		return err
	}
	return s.seats.RoleTold(ctx, role, given, func(ctx context.Context) error { return s.takeRole(ctx, role) })
}

// takeRole deletes the policy a role of a bot in a seat is. One of a bot
// that left is not tried again where the policy service does not answer.
// It does no harm there: a registration that ended is never active again,
// so nobody acts as that bot, and its other role links stay as well.
func (s *Server) takeRole(ctx context.Context, role seat.Role) error {
	_, err := s.policyRelay.Purge(ctx, policyrelay.Purge{
		Actor: role.By, Org: role.Organization, Entities: []grn.GRN{role.Bot}, Within: role.Policy,
	})
	return err
}
