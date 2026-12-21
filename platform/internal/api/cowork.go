package api

import (
	"mime"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// WithCowork gives the server the store of the organizations' Cowork
// nodes (ADR-0287). A server without it answers those routes
// unavailable.
func (s *Server) WithCowork(store document.NodeStore) *Server {
	s.cowork = store
	return s
}

// coworkCall is what a Cowork route reads before it acts: the signed-in
// member of the organization, who holds action in it. Cowork is the
// organization's documents, so the document permissions decide it.
func (s *Server) coworkCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	return s.coworkAs(r, orgSlug, action, s.currentUser)
}

// coworkBotCall is coworkCall for a route a registered bot also calls
// with its own credential, as itself (ADR-0295).
func (s *Server) coworkBotCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	return s.coworkAs(r, orgSlug, action, s.actor)
}

func (s *Server) coworkAs(r *http.Request, orgSlug apigen.Org, action string, who func(*http.Request) (*user.User, error)) (*caller, error) {
	if s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	u, err := who(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

// manages says whether the caller holds iam:document.manage. It is a
// question whose denial is no attempt, so it is asked as a probe.
func (s *Server) manages(r *http.Request, c *caller) (bool, error) {
	return s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionDocumentManage)
}

// PurgeCoworkNode deletes for good a node in the trash.
func (s *Server) PurgeCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	manager, err := s.manages(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.PurgeNode(r.Context(), c.org, c.user.GRN.String(), id, manager); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetCoworkFile downloads a file node's file. Whatever type it claims,
// it is served as opaque bytes and never rendered.
func (s *Server) GetCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	n, data, err := s.cowork.File(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": n.Title}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// GetCoworkUsage answers how much the organization's Cowork holds.
func (s *Server) GetCoworkUsage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	used, err := s.cowork.Usage(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkUsage{Bytes: used, Limit: document.SpaceLimitBytes})
}

// PinCoworkNode pins a node.
func (s *Server) PinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	s.pinCoworkNode(w, r, orgSlug, id, true)
}

// UnpinCoworkNode unpins a node.
func (s *Server) UnpinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	s.pinCoworkNode(w, r, orgSlug, id, false)
}

func (s *Server) pinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, on bool) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.Pin(r.Context(), c.org, id, on); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
