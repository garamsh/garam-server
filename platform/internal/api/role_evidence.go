package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// authorizePlace is what putting somebody in a team or a project
// takes, asked of a caller authorize has already admitted (ADR-0473
// decision 4): the evidence of each role that it, the teams above it
// and the projects it holds a grant on hold, by grant or by link. Where
// a permit names one of these and the caller may not already do what it
// gives, the place takes the right to write permits too.
func (s *Server) authorizePlace(r *http.Request, orgGRN grn.GRN, u *user.User, place grn.GRN) error {
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return err
	}
	asker := partiesOf(c.user)
	at, err := s.rolesAt(r.Context(), orgGRN, place, func(of ...grn.GRN) error {
		return s.restsOn(r, of...)
	}, partyGRNs(asker)...)
	if err != nil {
		return err
	}
	if err := s.authorizeRoles(r, orgGRN, u, at.roles...); err != nil {
		return err
	}
	holds, err := s.holdsGiven(r.Context(), asker, orgGRN, at.named)
	if err != nil || holds {
		return err
	}
	err = s.authorizeByRole(r, orgGRN, u, org.ActionPermitWrite)
	if errors.Is(err, errInsufficientRole) {
		return errPermitNamed
	}
	return err
}

// errPermitNamed refuses a place whose permits the caller does not hold
// what they give, which one who may write permits gives.
var errPermitNamed = errorx.NewWithCode(errorx.KindPermissionDenied, "place.permit_named",
	"a permit stands on this place; an owner has to add to it", nil)

var errInsufficientRole = errorx.New(errorx.KindPermissionDenied, "insufficient role")

// asAdministrator are the actions no role gives a person or a bot, which
// are asked as the administrator's role (ADR-0473 decision 4).
var asAdministrator = []string{
	// Nobody holds these as a person or a bot.
	"iam:bot.activate", "iam:bot.host",
	// No role of an organization gives them.
	"iam:bot.pc-host", "iam:bot.watch",
	// A person holds these only by a bot, which none is named for.
	"iam:bot.secret-use", "iam:bot.site-reach", "iam:bot.tool-call", "iam:message.send",
}

// heldPerThing are the actions a role held on an organization does not
// reach on every thing below it: on a page, a task, a channel, a mailbox
// or a bot, what decides may be the thing's own (a share, a
// participation, its owner). A permit that gives one on everything
// inside an entity cannot be told to be held. An action no operation
// asks yet joins with the change that first asks it.
var heldPerThing = []string{
	"iam:bot.chat",
	"iam:chat.post", "iam:chat.read",
	"iam:document.comment", "iam:document.errand", "iam:document.manage",
	"iam:document.read", "iam:document.write",
	"iam:email.send",
	"iam:email.read",
	"iam:task.errand", "iam:task.read", "iam:task.write",
}

// mostAsked bounds the questions one request asks of what permits give;
// above it they cannot be told to be held.
const mostAsked = 1000

// namedAt is what somebody wrote that names what is being given: its
// permits, and whether a guardrail may be on who gives it.
type namedAt struct {
	permits []policyrelay.Named
	guarded bool
}

// partyGRNs are who a question is asked of.
func partyGRNs(q policydecision.Question) []grn.GRN {
	if q.Actor.IsZero() {
		return []grn.GRN{q.Subject}
	}
	return []grn.GRN{q.Subject, q.Actor}
}

// holdsGiven says whether parties may already do, by the policies as
// they are, everything named gives on what it gives it. What is given on
// everything inside an entity is asked by role alone, which reaches all
// below it where a permit of the parties may not. It is false where one
// permit cannot tell what it gives.
func (s *Server) holdsGiven(
	ctx context.Context, parties policydecision.Question, orgGRN grn.GRN, named namedAt,
) (bool, error) {
	type question struct {
		action   string
		resource grn.GRN
		within   bool
	}
	seen := map[question]bool{}
	var asked []policydecision.Question
	for _, p := range named.permits {
		if len(p.Gives) == 0 {
			return false, nil
		}
		for _, given := range p.Gives {
			if given.Within && (named.guarded || slices.Contains(heldPerThing, given.Action)) {
				return false, nil
			}
			one := question{given.Action, given.Resource, given.Within}
			if slices.Contains(asAdministrator, given.Action) {
				one.action, one.resource = org.ActionOrgUpdate, orgGRN
			}
			if seen[one] {
				continue
			}
			seen[one] = true
			q := parties
			q.Action, q.Resource, q.WithoutPermits = one.action, one.resource, one.within
			asked = append(asked, q)
		}
		if len(asked) > mostAsked {
			return false, nil
		}
	}
	may, err := s.answers(ctx, asked)
	if err != nil {
		return false, err
	}
	return !slices.Contains(may, false), nil
}

// placeHeld is what whoever has a place comes to hold.
type placeHeld struct {
	roles []string
	named namedAt
}

// rolesAt are the roles whoever has a place in the team or the project
// comes to hold, and those authorizePlace counts with them, each named
// once; and the permits that give by membership of what those are read
// off, with whether a guardrail may be on one of parties. rests is told
// of what a role is read off before it is.
func (s *Server) rolesAt(
	ctx context.Context, orgGRN, place grn.GRN, rests func(...grn.GRN) error, parties ...grn.GRN,
) (placeHeld, error) {
	var roles []string
	holders := []grn.GRN{place}
	var projects []grn.GRN
	if place.ServiceType == org.ServiceTypeProject {
		projects, holders = holders, nil
	} else {
		above, err := s.orgs.GroupsAbove(ctx, place)
		if err != nil {
			return placeHeld{}, err
		}
		for _, ref := range above[place] {
			holders = append(holders, ref.GRN)
		}
	}
	if err := rests(holders...); err != nil {
		return placeHeld{}, err
	}
	for _, g := range holders {
		team, err := s.orgs.GetGroup(ctx, g)
		if err != nil {
			return placeHeld{}, err
		}
		roles = append(roles, team.Roles...)
	}
	if len(holders) > 0 {
		grants, err := s.orgs.ListGroupGrants(ctx, holders...)
		if err != nil {
			return placeHeld{}, err
		}
		for _, g := range grants {
			roles = append(roles, string(g.Role))
			if g.Resource.ServiceType == org.ServiceTypeProject {
				projects = append(projects, g.Resource)
			}
		}
	}
	if err := rests(projects...); err != nil {
		return placeHeld{}, err
	}
	for _, p := range projects {
		project, err := s.orgs.GetProject(ctx, p)
		if err != nil {
			return placeHeld{}, err
		}
		roles = append(roles, project.Roles...)
	}
	if s.policyRelay == nil {
		return placeHeld{}, errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	var at namedAt
	for _, named := range append(holders, projects...) {
		naming, guarded, err := s.policyRelay.Naming(ctx, orgGRN, named, parties...)
		if err != nil {
			return placeHeld{}, err
		}
		at.guarded = at.guarded || guarded
		for _, p := range naming {
			if p.Body.Kind == policyrelay.KindPermit && !p.ResourceOnly {
				at.permits = append(at.permits, p)
			}
			if l := p.Body.Link; l != nil && l.Principal == named {
				roles = append(roles, string(l.Role))
			}
		}
	}
	slices.Sort(roles)
	return placeHeld{roles: slices.Compact(roles), named: at}, nil
}

// evidenceOf is the action only a holder of role, or of one above it,
// is allowed. A worker's role, which is no member's, takes the
// administrator's.
func evidenceOf(role string) string {
	if action, ok := roleHeldBy[org.Role(role)]; ok {
		return action
	}
	return roleHeldBy[org.RoleAdmin]
}

// authorizeRoles is what giving each of roles takes, asked of a caller
// authorize has already admitted (ADR-0473 decision 4): the evidence
// of that role, which roleHeldBy names.
func (s *Server) authorizeRoles(r *http.Request, orgGRN grn.GRN, u *user.User, roles ...string) error {
	for _, role := range roles {
		if err := s.authorizeByRole(r, orgGRN, u, evidenceOf(role)); err != nil {
			return err
		}
	}
	return nil
}

// authorizeOverMember is what granting or touching a role above member
// takes: the evidence of the administrator's role, so a permit of an
// invitation or member action reaches members alone.
func (s *Server) authorizeOverMember(r *http.Request, orgGRN grn.GRN, u *user.User) error {
	return s.authorizeByRole(r, orgGRN, u, roleHeldBy[org.RoleAdmin])
}

// authorizeByRole asks action of the organization with its permits left
// out, so only a role answers it.
func (s *Server) authorizeByRole(r *http.Request, orgGRN grn.GRN, u *user.User, action string) error {
	c, err := s.callerIn(r, orgGRN, u)
	if err != nil {
		return err
	}
	if !u.OnBehalfOf.IsZero() {
		if err := identity.RequireScope(u.Scope, action); err != nil {
			return err
		}
	}
	q := partiesOf(c.user)
	q.Action, q.Resource, q.WithoutPermits = action, orgGRN, true
	q.Probe = policydecision.IsProbe(r.Context())
	allowed, err := s.decides(r, q)
	if err != nil {
		return err
	}
	if !allowed {
		return errInsufficientRole
	}
	return nil
}
