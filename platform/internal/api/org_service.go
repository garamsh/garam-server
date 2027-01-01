package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var errServicesUnconfigured = errorx.New(errorx.KindUnavailable, "services are not configured")

// WithServices turns on the switches of the services. Without them
// every service of every organization is on.
func (s *Server) WithServices(store orgservice.Store) *Server {
	s.services = store
	return s
}

// WithService gives the server a service of its organizations by its
// name, as it reaches one (garam-server ADR-0467 decision 3). What a
// server was given no service for answers unavailable.
func (s *Server) WithService(name string, service orgservice.Service) *Server {
	if s.reached == nil {
		s.reached = map[string]orgservice.Service{}
	}
	s.reached[name] = service
	return s
}

// ofCowork reports whether the route of pattern is one of an
// organization's Cowork, by its path. A bot's memory is served while
// Cowork is off (garam ADR-0475 decisions 16 and 18). A route under
// /v1/me names no organization: it asks of the page's, or of each it
// lists.
func ofCowork(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	rest, ok := strings.CutPrefix(path, "/v1/orgs/{org}/")
	if !ok {
		return false
	}
	rest = strings.TrimPrefix(rest, "registered-bots/{bot}/")
	rest, ok = strings.CutPrefix(rest, "cowork/")
	return ok && !strings.HasPrefix(rest, "memory/") && !strings.HasPrefix(rest, "memory-pages/")
}

// pastRoutes are the routes of Cowork on a page's blocks, its past and
// its file, which a page of a bot's memory has too. They go on for such
// a page while Cowork is off (garam ADR-0475 decision 16).
var pastRoutes = map[string]bool{
	"GET /v1/orgs/{org}/cowork/pages/{page}/blocks":                  true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/edits":                  true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/revert":                 true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/take-back":              true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/versions":                true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/versions/{version}":      true,
	"PUT /v1/orgs/{org}/cowork/pages/{page}/versions/{version}/name": true,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/file":                    true,
}

// ofBotMemory reports whether r is a request of one of [pastRoutes] on
// a page of a bot's memory.
func (s *Server) ofBotMemory(r *http.Request, of grn.GRN) (bool, error) {
	if !pastRoutes[r.Pattern] || s.cowork == nil {
		return false, nil
	}
	id := cmp.Or(r.PathValue("page"), r.PathValue("node"))
	_, home, err := s.cowork.MemoryOf(r.Context(), of, id)
	if errors.Is(err, document.ErrUnknownNode) {
		return false, nil
	}
	return home != "", err
}

// requireCowork refuses with [orgservice.ErrOff] while of has Cowork
// off.
func (s *Server) requireCowork(ctx context.Context, of grn.GRN) error {
	if s.services == nil {
		return nil
	}
	on, err := s.services.On(ctx, of, orgservice.Cowork)
	if err == nil && !on {
		err = orgservice.ErrOff
	}
	return err
}

// coworkOff is [Server.requireCowork] for a list over organizations,
// which leaves one that has Cowork off out and answers the rest.
func (s *Server) coworkOff(ctx context.Context, of grn.GRN) (bool, error) {
	err := s.requireCowork(ctx, of)
	if errors.Is(err, orgservice.ErrOff) {
		return true, nil
	}
	return false, err
}

// coworkShut are the organizations of who's that have Cowork off. A bot
// is a member of none, and its route is shut with its organization.
func (s *Server) coworkShut(ctx context.Context, who grn.GRN) ([]string, error) {
	if s.services == nil || who.ServiceType != user.ServiceType {
		return nil, nil
	}
	held, err := s.orgs.ListActiveOrgsByMember(ctx, who)
	if err != nil {
		return nil, err
	}
	var shut []string
	for _, o := range held {
		off, err := s.coworkOff(ctx, o.GRN)
		if err != nil {
			return nil, err
		}
		if off {
			shut = append(shut, o.GRN.String())
		}
	}
	return shut, nil
}

// ListOrgServices implements apigen.ServerInterface.
func (s *Server) ListOrgServices(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.serviceReader(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeServices(w, r, c.org)
}

// serviceReader is a member or a bot of the organization.
func (s *Server) serviceReader(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	u, err := s.actor(r)
	if err != nil {
		return nil, err
	}
	// A delegated token does only what its scope names (ADR-0374).
	if scoped(u) {
		if err := identity.RequireScope(u.Scope, org.ActionOrgRead); err != nil {
			return nil, err
		}
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err == nil && s.services == nil {
		err = errServicesUnconfigured
	}
	return c, err
}

func (s *Server) writeServices(w http.ResponseWriter, r *http.Request, of grn.GRN) {
	changes, err := s.services.Changes(r.Context(), of)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.OrgService{Name: apigen.ServiceCowork, On: true}
	if c, ok := changes[orgservice.Cowork]; ok {
		out.On, out.ChangedAt = c.On, &c.At
		names, err := s.cowork.Names(r.Context(), []string{c.By})
		if err != nil {
			writeError(w, err)
			return
		}
		by := taskViewing{names: names}.person(c.By)
		out.ChangedBy = &by
	}
	writeJSON(w, http.StatusOK, apigen.OrgServiceList{Services: []apigen.OrgService{out}})
}

// SetOrgService implements apigen.ServerInterface.
func (s *Server) SetOrgService(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	// One of managing: its write is held to what was asked about who
	// makes it (garam ADR-0473).
	u, err := s.manager(r)
	if err != nil {
		writeError(w, err)
		return
	}
	of := orgGRN(orgSlug)
	if err := s.authorize(r, of, u, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	if s.services == nil || s.tasks == nil {
		writeError(w, errServicesUnconfigured)
		return
	}
	var body apigen.OrgServiceChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Name != apigen.ServiceCowork {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "there is no such service"))
		return
	}
	// The old task routes of Cowork serve an organization until its
	// tasks are moved (garam-server ADR-0467 decision 14).
	// Any other failure to read that is an error, and says nothing of
	// the tasks.
	switch err := s.tasks.Open(r.Context(), of); {
	case errors.Is(err, task.ErrNotFound), errors.Is(err, task.ErrMoving):
		writeError(w, orgservice.ErrTasksNotMoved)
		return
	case err != nil:
		writeError(w, err)
		return
	}
	if err := s.services.Set(r.Context(), of, orgservice.Cowork, body.On, u.GRN.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writeServices(w, r, of)
}
