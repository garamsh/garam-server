package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// authorizePlace is what putting somebody in a team or a project
// takes, asked of a caller authorize has already admitted (ADR-0473
// decision 4): the evidence of each role that it, the teams above it
// and the projects it holds a grant on hold, by grant or by link.
func (s *Server) authorizePlace(r *http.Request, orgGRN grn.GRN, u *user.User, place grn.GRN) error {
	roles, err := s.rolesAt(r.Context(), orgGRN, place, func(of ...grn.GRN) error {
		return s.restsOn(r, of...)
	})
	if err != nil {
		return err
	}
	return s.authorizeRoles(r, orgGRN, u, roles...)
}

// rolesAt are the roles whoever has a place in the team or the project
// comes to hold, and those authorizePlace counts with them. Each is
// named once. rests is told of what a role is read off before it is.
func (s *Server) rolesAt(
	ctx context.Context, orgGRN, place grn.GRN, rests func(...grn.GRN) error,
) ([]string, error) {
	var roles []string
	holders := []grn.GRN{place}
	var projects []grn.GRN
	if place.ServiceType == org.ServiceTypeProject {
		projects, holders = holders, nil
	} else {
		above, err := s.orgs.GroupsAbove(ctx, place)
		if err != nil {
			return nil, err
		}
		for _, ref := range above[place] {
			holders = append(holders, ref.GRN)
		}
	}
	if err := rests(holders...); err != nil {
		return nil, err
	}
	for _, g := range holders {
		team, err := s.orgs.GetGroup(ctx, g)
		if err != nil {
			return nil, err
		}
		roles = append(roles, team.Roles...)
	}
	if len(holders) > 0 {
		grants, err := s.orgs.ListGroupGrants(ctx, holders...)
		if err != nil {
			return nil, err
		}
		for _, g := range grants {
			roles = append(roles, string(g.Role))
			if g.Resource.ServiceType == org.ServiceTypeProject {
				projects = append(projects, g.Resource)
			}
		}
	}
	if err := rests(projects...); err != nil {
		return nil, err
	}
	for _, p := range projects {
		project, err := s.orgs.GetProject(ctx, p)
		if err != nil {
			return nil, err
		}
		roles = append(roles, project.Roles...)
	}
	if s.policyRelay == nil {
		return nil, errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	for _, named := range append(holders, projects...) {
		naming, err := s.policyRelay.Naming(ctx, orgGRN, named)
		if err != nil {
			return nil, err
		}
		for _, p := range naming {
			if l := p.Body.Link; l != nil && l.Principal == named {
				roles = append(roles, string(l.Role))
			}
		}
	}
	slices.Sort(roles)
	return slices.Compact(roles), nil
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
	allowed, err := s.decides(r, q)
	if err != nil {
		return err
	}
	if !allowed {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}
