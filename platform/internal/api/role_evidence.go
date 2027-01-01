package api

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// authorizeRoles is what giving each of roles takes, asked of a caller
// authorize has already admitted (ADR-0473 decision 4): the evidence
// of that role, which roleHeldBy names.
func (s *Server) authorizeRoles(r *http.Request, orgGRN grn.GRN, u *user.User, roles ...string) error {
	for _, role := range roles {
		if err := s.authorizeByRole(r, orgGRN, u, roleHeldBy[org.Role(role)]); err != nil {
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
