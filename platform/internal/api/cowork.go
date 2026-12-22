package api

import (
	"context"
	"mime"
	"net/http"
	"slices"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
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
	s.coworkEdits = document.NewBatcher(store)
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

// coworkMaker is who a route that makes a page acts for, a registered
// bot too. What they may do is asked where the page goes (mayUnder), and
// nothing before it: a bot's token for writing names no other action.
func (s *Server) coworkMaker(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	return s.coworkIn(r, orgSlug, s.actor)
}

func (s *Server) coworkIn(r *http.Request, orgSlug apigen.Org, who func(*http.Request) (*user.User, error)) (*caller, error) {
	if s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	u, err := who(r)
	if err != nil {
		return nil, err
	}
	return s.callerIn(r, orgGRN(orgSlug), u)
}

func (s *Server) coworkAs(r *http.Request, orgSlug apigen.Org, action string, who func(*http.Request) (*user.User, error)) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, who)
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
// calls with its own credential. A bot's write is counted.
func (s *Server) coworkBotCallOn(r *http.Request, orgSlug apigen.Org, action, id string) (*caller, error) {
	c, err := s.coworkOn(r, orgSlug, action, id, s.actor)
	if err != nil || action != org.ActionDocumentWrite {
		return c, err
	}
	return c, s.admitBot(r.Context(), c)
}

// admitBot counts a write of a registered bot, and refuses the one past
// what a bot writes in a minute (ADR-0380). A person's is not counted.
func (s *Server) admitBot(ctx context.Context, c *caller) error {
	if !isRegisteredBot(c.user) {
		return nil
	}
	return s.cowork.AdmitBotWrite(ctx, c.org, c.user.GRN.String())
}

func (s *Server) coworkOn(r *http.Request, orgSlug apigen.Org, action, id string, who func(*http.Request) (*user.User, error)) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, who)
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
	return s.mayAsked(r, c, id, action, nil)
}

// mayOnWhole is mayOn of the page id together with what is under it: a
// share of the page alone lets nobody move it, delete it, bring it back
// or put a page under it (ADR-0381 decision 5). Whoever holds the action
// on the page alone is told so, since they read the page as one they may
// edit.
func (s *Server) mayOnWhole(r *http.Request, c *caller, id, action string) error {
	refused := s.mayAsked(r, c, id, action, policydecision.WholePage())
	if errorx.KindOf(refused) != errorx.KindPermissionDenied {
		return refused
	}
	page, err := documentGRN(c.org, id)
	if err != nil {
		return err
	}
	alone, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, page, action)
	switch {
	case err != nil:
		return err
	case alone:
		return document.ErrPageOnly
	}
	return refused
}

func (s *Server) mayAsked(r *http.Request, c *caller, id, action string, context map[string]string) error {
	target, err := documentGRN(c.org, id)
	if err != nil {
		return err
	}
	if !c.user.OnBehalfOf.IsZero() {
		// A bot's delegated token is held to what it was asked for
		// (ADR-0374 decision 2).
		if err := identity.RequireScope(c.user.Scope, action); err != nil {
			return err
		}
	}
	d, err := s.asksIn(r, c, target, action, context)
	if err != nil {
		return err
	}
	if !d.Allowed {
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
	return s.mayOnWhole(r, c, parent, action)
}

// mayAsBot refuses unless the registered bot held holds action on the
// page id: its credential is the whole of its authority (ADR-0294), and
// a page it was not given is no page of its own. held is the party the
// route resolved, so a delegated token is asked as the bot for its
// owner and never as the bot alone (ADR-0374 decision 4).
func (s *Server) mayAsBot(r *http.Request, org grn.GRN, held *user.User, id, action string) error {
	c := &caller{org: org, user: held}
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
	checked, err := s.mayDeleteUnder(r, c, id, org.ActionDocumentManage)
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
	if err := s.cowork.PurgeNode(ctx, c.org, c.user.GRN.String(), id, manager, checked); err != nil {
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

// sameSet says whether a and b hold the same IDs.
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// mayMove refuses unless the caller may write the page id and where it
// goes: parent, the empty ID for the top. A move that changes which
// restricted pages are above the page opens it to those the old ones
// shut out, or shuts out those the new ones do, which is the page's
// to decide: it asks for document.manage on the page and not for
// document.write (ADR-0373). So does one that would give the caller more
// on the page than they hold. It answers the restrictions it asked
// about, which the move holds to in its own transaction.
func (s *Server) mayMove(r *http.Request, c *caller, id string, m document.NodeMove) (document.NodeMove, error) {
	if err := s.mayOnWhole(r, c, id, org.ActionDocumentWrite); err != nil {
		return m, err
	}
	if err := s.mayUnder(r, c, m.Parent, org.ActionDocumentWrite); err != nil {
		return m, err
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		return m, err
	}
	if m.Left, m.Joined, err = s.mayReach(r, c, id, n.Parent, m.Parent); err != nil {
		return m, err
	}
	if m.Parent == n.Parent {
		return m, nil
	}
	return m, s.mayGain(r, c, n, m.Parent)
}

// mayGain refuses a move of n under to that would raise the caller's own
// role on it or on a page under it (ADR-0373). Every share, default and
// role that reaches the page with what is under it is a permit on it, so
// whoever moves it, who writes it so, can gain only manage, from the page
// it goes under. A page shared only to those listed, and what is under
// it, gives what its list does wherever it stands, and at the top nothing
// is given that is not given everywhere.
func (s *Server) mayGain(r *http.Request, c *caller, n document.Node, to string) error {
	if to == "" {
		return nil
	}
	gains, err := s.manages(r, c, to)
	if err != nil || !gains {
		return err
	}
	listed, err := s.cowork.ListedAbove(r.Context(), c.org, n.ID)
	if err != nil || slices.Contains(listed, n.ID) {
		return err
	}
	held, err := s.manages(r, c, n.ID)
	if err == nil && !held {
		err = document.ErrMoveGains
	}
	return err
}

// mayReach asks for document.manage on the page id where the restricted
// pages above its place from differ from those above to, and answers
// both.
func (s *Server) mayReach(r *http.Request, c *caller, id, from, to string) (was, now []string, err error) {
	if was, err = s.cowork.ListedAbove(r.Context(), c.org, from); err != nil {
		return nil, nil, err
	}
	if now, err = s.cowork.ListedAbove(r.Context(), c.org, to); err != nil {
		return nil, nil, err
	}
	if sameSet(was, now) {
		return was, now, nil
	}
	return was, now, s.mayOn(r, c, id, org.ActionDocumentManage)
}

// mayRestore refuses unless the caller may write the page id, and, where
// its parent is in the trash too, so that it comes back at the top, may
// make a page at the top and, if the restricted pages above it were
// others, manage it. It answers what it asked about, which the restore
// holds to in its own transaction.
func (s *Server) mayRestore(r *http.Request, c *caller, id string) (document.NodeRestore, error) {
	var asked document.NodeRestore
	if err := s.mayOnWhole(r, c, id, org.ActionDocumentWrite); err != nil {
		return asked, err
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil || n.Parent == "" {
		return asked, err
	}
	p, err := s.cowork.Node(r.Context(), c.org, n.Parent)
	if err != nil {
		return asked, err
	}
	if p.TrashedAt == nil {
		return asked, nil
	}
	if err := s.mayUnder(r, c, "", org.ActionDocumentWrite); err != nil {
		return asked, err
	}
	asked.ToTop = true
	asked.Left, _, err = s.mayReach(r, c, id, n.Parent, "")
	return asked, err
}

// mayDeleteUnder refuses unless the caller may write the page id with
// what is under it, and holds action on every page there shared only to
// those listed: a subtree that goes to the trash or is purged takes them
// with it, and a page the caller may not write, or for a purge manage,
// or has by a share of it alone, is not theirs to delete. Who purges a
// page they wrote needs no more on it than to write it; the purge itself
// holds to that. The answer names no title. It answers the set it asked
// about, which the delete holds to in its own transaction, and refuses
// where that is another.
func (s *Server) mayDeleteUnder(r *http.Request, c *caller, id, action string) ([]string, error) {
	if err := s.mayOnWhole(r, c, id, org.ActionDocumentWrite); err != nil {
		return nil, err
	}
	listed, err := s.cowork.ListedUnder(r.Context(), c.org, id)
	if err != nil || len(listed) == 0 {
		return nil, err
	}
	kept, err := visibleIn(s, r, c, action, policydecision.WholePage(), listed, func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return nil, err
	}
	if len(kept) != len(listed) {
		return nil, errorx.New(errorx.KindPermissionDenied, "it is, or holds, a page you may not delete")
	}
	return listed, nil
}

// reads says whether the policy service lets who read the page, a
// question whose denial is no attempt.
func (s *Server) reads(ctx context.Context, who, page grn.GRN) (bool, error) {
	d, err := s.decisions.Evaluate(ctx, policydecision.Question{
		Subject: who, Action: org.ActionDocumentRead, Resource: page, Probe: true,
	})
	if err != nil {
		return false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	return d.Allowed, nil
}
