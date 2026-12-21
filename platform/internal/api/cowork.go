package api

import (
	"mime"
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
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

// serviceTypeDocument is the GRN type of a Cowork page as the policy
// service holds it: the entity Iam::Document, a child of the page above
// it, or of its organization at the top (ADR-0373).
const serviceTypeDocument = "document"

// documentGRN names the entity of the page id of org. An ID that is no
// page's is a page that is not there.
func docOf(orgGRN grn.GRN, id string) grn.GRN {
	return grn.New(orgGRN.Identifier, serviceTypeDocument, id)
}

func documentGRN(orgGRN grn.GRN, id string) (grn.GRN, error) {
	if _, err := uuid.Parse(id); err != nil {
		return grn.GRN{}, document.ErrUnknownNode
	}
	return grn.New(orgGRN.Identifier, serviceTypeDocument, id), nil
}

// coworkCallOn is coworkCall for a route on the page id: the action is
// decided on the page, which holds what the pages above it and its own
// shares give the caller, and not on the organization.
func (s *Server) coworkCallOn(r *http.Request, orgSlug apigen.Org, action, id string) (*caller, error) {
	return s.coworkOn(r, orgSlug, action, id, s.currentUser)
}

// coworkBotCallOn is coworkCallOn for a route a registered bot also
// calls with its own credential.
func (s *Server) coworkBotCallOn(r *http.Request, orgSlug apigen.Org, action, id string) (*caller, error) {
	return s.coworkOn(r, orgSlug, action, id, s.actor)
}

func (s *Server) coworkOn(r *http.Request, orgSlug apigen.Org, action, id string, who func(*http.Request) (*user.User, error)) (*caller, error) {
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
	return c, s.mayOn(r, c, id, action)
}

// mayOn refuses unless the caller holds action on the page id. A page
// that is not there is not found where the caller may act on every page
// of the organization, and refused otherwise, as every resource's is
// (denial), so the answer does not tell a caller a page they may not
// read exists.
func (s *Server) mayOn(r *http.Request, c *caller, id, action string) error {
	target, err := documentGRN(c.org, id)
	if err != nil {
		return err
	}
	allowed, err := s.allows(r, c, target, action)
	if err != nil {
		return err
	}
	if !allowed {
		return s.denial(r, c, c.org, target, action)
	}
	return nil
}

// mayUnder refuses unless the caller holds action where a page goes: on
// the page parent, or on the organization for a page at the top.
func (s *Server) mayUnder(r *http.Request, c *caller, parent, action string) error {
	if parent == "" {
		return s.authorize(r, c.org, c.user, action)
	}
	return s.mayOn(r, c, parent, action)
}

// mayAsBot refuses unless the registered bot held holds action on the
// page id: its credential is the whole of its authority (ADR-0294), and
// a page it was not given is no page of its own.
func (s *Server) mayAsBot(r *http.Request, org, held grn.GRN, id, action string) error {
	c := &caller{org: org, user: &user.User{GRN: held}}
	return s.mayOn(r, c, id, action)
}

// manages says whether the caller holds iam:document.manage. It is a
// question whose denial is no attempt, so it is asked as a probe.
func (s *Server) manages(r *http.Request, c *caller, id string) (bool, error) {
	target, err := documentGRN(c.org, id)
	if err != nil {
		return false, err
	}
	return s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, target, org.ActionDocumentManage)
}

// PurgeCoworkNode deletes for good a node in the trash.
func (s *Server) PurgeCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	manager, err := s.manages(r, c, id)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	if err := s.cowork.PurgeNode(ctx, c.org, c.user.GRN.String(), id, manager); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetCoworkFile downloads a file node's file. Whatever type it claims,
// it is served as opaque bytes and never rendered.
func (s *Server) GetCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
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
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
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
