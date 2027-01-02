package api

import (
	"errors"
	"mime"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Sharing, publishing and exporting a Cowork page (ADR-0299). A member
// shares an organization's page with its people and bots, publishes it
// at a public link, comments on it and exports it, with the document
// permissions. A person keeps the copy of a shared personal page here,
// which their PC brings in step, and reads what is shared with them;
// a registered bot reads what is shared with it with its own
// credential. Moving a page to another organization does not exist.

func sharesToAPI(in []document.Share) []apigen.CoworkShare {
	out := make([]apigen.CoworkShare, 0, len(in))
	for _, s := range in {
		share := apigen.CoworkShare{
			Id: s.ID, Recipient: s.Recipient, Name: s.Name, Bot: s.Bot, Role: apigen.CoworkShareRole(s.Role), By: s.By, At: s.At,
		}
		if s.PageOnly {
			share.PageOnly = &s.PageOnly
		}
		out = append(out, share)
	}
	return out
}

func recipientsToAPI(in []document.Recipient) []apigen.CoworkRecipient {
	out := make([]apigen.CoworkRecipient, 0, len(in))
	for _, r := range in {
		out = append(out, apigen.CoworkRecipient{Id: r.ID, Name: r.Name, Bot: r.Bot, Org: r.Org})
	}
	return out
}

func publicationToAPI(p document.Publication) apigen.CoworkPublication {
	return apigen.CoworkPublication{Token: p.Token, By: p.By, At: p.At}
}

func sharingToAPI(s document.Sharing) apigen.CoworkSharing {
	out := apigen.CoworkSharing{Shares: sharesToAPI(s.Shares), Recipients: recipientsToAPI(s.Recipients), ListedOnly: s.ListedOnly}
	if s.ListedAbove != "" {
		out.ListedAbove = &s.ListedAbove
	}
	if s.Publication != nil {
		p := publicationToAPI(*s.Publication)
		out.Publication = &p
	}
	return out
}

func copyToAPI(c document.Copy, withBody bool) apigen.CoworkCopy {
	out := apigen.CoworkCopy{
		Id: c.ID, Source: c.Source, Name: c.Name, Version: c.Version, Editor: c.Editor, Size: c.Size,
		ChangedAt: c.ChangedAt, SyncedAt: c.SyncedAt, Shares: sharesToAPI(c.Shares), Comments: commentsToAPI(c.Comments),
		CommentsState: commentsStateToAPI(c.Said),
	}
	if withBody {
		body := c.Body
		out.Body = &body
	}
	return out
}

// sharedPageToAPI shows a page shared with somebody; role is what they may
// do with it (sharedRoles).
func sharedPageToAPI(p document.SharedPage, role document.ShareRole, withBody bool) apigen.CoworkSharedPage {
	out := apigen.CoworkSharedPage{
		Share: p.Share, Kind: apigen.CoworkSharedPageKind(p.Kind), Owner: p.Owner, OwnerName: p.OwnerName, Name: p.Name,
		Version: p.Version, Role: apigen.CoworkShareRole(role), ChangedAt: p.ChangedAt, SharedAt: p.SharedAt,
		Comments: commentsToAPI(p.Comments), CommentsState: commentsStateToAPI(p.Said),
	}
	if p.Org != "" {
		o, name := p.Org, p.OrgName
		out.Org, out.OrgName = &o, &name
	}
	// A copy is a page of its owner's own, which the reader has no route
	// to by its ID.
	if p.Kind == document.SharedNode {
		node := p.Node
		out.Node = &node
	}
	if withBody {
		body := p.Body
		out.Body = &body
	}
	return out
}

func shareDraftsFromAPI(in []apigen.CoworkShareDraft) []document.ShareDraft {
	out := make([]document.ShareDraft, 0, len(in))
	for _, d := range in {
		draft := document.ShareDraft{Recipient: d.Recipient, Unsaid: d.PageOnly == nil}
		if d.PageOnly != nil {
			draft.PageOnly = *d.PageOnly
		}
		if d.Role != nil {
			draft.Role = document.ShareRole(*d.Role)
		}
		out = append(out, draft)
	}
	return out
}

// writeExport sends a page as the file of format, an attachment that a
// browser saves and never shows in place.
func writeExport(w http.ResponseWriter, name, body string, format apigen.CoworkExportFormat) {
	data, media, file, err := document.Export(name, body, document.ExportFormat(format))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// GetCoworkSharing answers who a page is shared with.
func (s *Server) GetCoworkSharing(
	w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.GetCoworkSharingParams,
) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.cowork.Sharing(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	answer := sharingToAPI(out)
	if params.Managers != nil && *params.Managers {
		managers, partial, err := s.managersOf(r, c, id)
		if err != nil {
			writeError(w, err)
			return
		}
		answer.Managers = &managers
		if partial {
			answer.ManagersPartial = &partial
		}
	}
	writeJSON(w, http.StatusOK, answer)
}

// managersAsked is the most members the policy service is asked about
// when a page's managers are read, all in one batch. Only the sharing read
// asks, and only where the request wants them: no list of pages does.
const managersAsked = 200

// managersOf is who of the members who may manage the page id, by their
// role or by a share, the policy service says does, and whether more are
// left than were asked about.
func (s *Server) managersOf(r *http.Request, c *caller, id string) ([]string, bool, error) {
	// One past the bound tells whether it cut any off.
	candidates, err := s.cowork.ManagerCandidates(r.Context(), c.org, id, managersAsked+1)
	if err != nil {
		return nil, false, err
	}
	out := []string{}
	if len(candidates) == 0 {
		return out, false, nil
	}
	partial := len(candidates) > managersAsked
	candidates = candidates[:min(len(candidates), managersAsked)]
	questions := make([]policydecision.Question, len(candidates))
	for i, who := range candidates {
		questions[i] = policydecision.Question{
			Subject: who, Action: org.ActionDocumentManage, Resource: docOf(c.org, id), Probe: true,
		}
	}
	decisions, err := s.decisions.Evaluations(r.Context(), questions)
	if err != nil {
		return nil, false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
	}
	for i, who := range candidates {
		if decisions[i].Allowed {
			out = append(out, who.String())
		}
	}
	return out, partial, nil
}

// SetCoworkShares sets who a page is shared with.
func (s *Server) SetCoworkShares(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkIn(r, orgSlug, s.currentUser)
	if err != nil {
		writeError(w, err)
		return
	}
	right, err := s.mayScope(r, c, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkShareList
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	out, err := s.cowork.SetShares(ctx, c.org, c.user.GRN.String(), id, shareDraftsFromAPI(body.Shares), body.ListedOnly, right)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sharingToAPI(out))
}

// PublishCoworkNode publishes a page at a public link.
func (s *Server) PublishCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	// Who made the page and manages it for that alone publishes nothing
	// (ADR-0507 decision 24).
	right, err := s.mayScope(r, c, id)
	if err == nil && right.Author {
		err = document.ErrLinkManager
	}
	if err != nil {
		writeError(w, err)
		return
	}
	overOrg, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionDocumentManage)
	if err != nil {
		writeError(w, err)
		return
	}
	pub, err := s.cowork.Publish(r.Context(), c.org, c.user.GRN.String(), id, overOrg)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicationToAPI(pub))
}

// UnpublishCoworkNode takes a page off its public link.
func (s *Server) UnpublishCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentManage, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.Unpublish(r.Context(), c.org, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ExportCoworkNode sends a page as a file.
func (s *Server) ExportCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.ExportCoworkNodeParams) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := document.Shareable(n.Kind, n.TrashedAt != nil, false); err != nil {
		writeError(w, err)
		return
	}
	text, err := s.asText(r.Context(), c.org, n.ID, n.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeExport(w, n.Title, text, params.Format)
}

// GetPublishedCoworkPage answers a published page to whoever holds its
// link.
func (s *Server) GetPublishedCoworkPage(w http.ResponseWriter, r *http.Request, token string) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	p, err := s.cowork.Published(r.Context(), token)
	if err != nil {
		writeError(w, err)
		return
	}
	// A public link of an organization with Cowork off leads nowhere.
	if err := s.requireCowork(r.Context(), p.Org); err != nil {
		if errors.Is(err, orgservice.ErrOff) {
			err = document.ErrUnpublished
		}
		writeError(w, err)
		return
	}
	rendered, err := document.RenderPage(document.WithoutQuestions(p.Body))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.CoworkPublishedPage{Name: p.Name, OrgName: p.OrgName, Html: rendered, ChangedAt: p.ChangedAt})
}

// me is the signed-in person a personal route acts for, by GRN.
func (s *Server) me(r *http.Request) (string, error) {
	if s.cowork == nil {
		return "", errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return "", err
	}
	return u.GRN.String(), nil
}

// ListCoworkCopies answers the caller's shared personal pages.
func (s *Server) ListCoworkCopies(w http.ResponseWriter, r *http.Request) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	copies, used, err := s.cowork.Copies(r.Context(), me)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkCopyList{Copies: make([]apigen.CoworkCopy, 0, len(copies)), Bytes: used, Limit: document.PersonalLimitBytes}
	for _, c := range copies {
		out.Copies = append(out.Copies, copyToAPI(c, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCoworkCopy answers one shared personal page.
func (s *Server) GetCoworkCopy(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.cowork.Copy(r.Context(), me, source)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, copyToAPI(c, true))
}

// PutCoworkCopy keeps the copy of a shared personal page or brings it
// in step.
func (s *Server) PutCoworkCopy(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkCopyWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	c, err := s.cowork.PutCopy(r.Context(), me, source, document.CopyWrite{Name: body.Name, Body: body.Body, Version: body.Version})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, copyToAPI(c, true))
}

// DeleteCoworkCopy stops sharing a personal page.
func (s *Server) DeleteCoworkCopy(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource, params apigen.DeleteCoworkCopyParams) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.DeleteCopy(r.Context(), me, source, params.CommentsRevision); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetCoworkCopyShares sets who a shared personal page is shared with.
func (s *Server) SetCoworkCopyShares(w http.ResponseWriter, r *http.Request, source apigen.CoworkCopySource) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkShareList
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	c, err := s.cowork.SetCopyShares(r.Context(), me, source, shareDraftsFromAPI(body.Shares))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, copyToAPI(c, true))
}

// ListCoworkRecipients answers who the caller may share a personal page
// with.
func (s *Server) ListCoworkRecipients(w http.ResponseWriter, r *http.Request) {
	me, err := s.me(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.cowork.Recipients(r.Context(), me)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkRecipientList{Recipients: recipientsToAPI(out)})
}

// sharedWith lists what is shared with recipient. A page of an
// organization is listed where the policy service lets recipient read
// it: a share is no other road to a page than the page's own routes
// (ADR-0373).
func (s *Server) sharedWith(w http.ResponseWriter, r *http.Request, recipient sharee) {
	pages, err := s.cowork.SharedWith(r.Context(), recipient.id())
	if err != nil {
		writeError(w, err)
		return
	}
	pages, err = s.readableShared(r, recipient, pages)
	if err == nil {
		pages, err = asGiven(s, r, pages, unkept)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	roles, err := s.sharedRoles(r, recipient, pages)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkSharedPageList{Pages: make([]apigen.CoworkSharedPage, 0, len(pages))}
	for _, p := range pages {
		if role, reads := roles[p.Share]; reads {
			out.Pages = append(out.Pages, sharedPageToAPI(p, role, false))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// sharee is who a route of what is shared acts as: the party the
// policy service is asked about, which for a bot's delegated token is
// the bot for its owner, and never the bot alone (ADR-0374 decision 4).
type sharee struct{ who *user.User }

func (e sharee) id() string { return e.who.GRN.String() }

// sharee is the signed-in member who calls a route of what is shared
// with them.
func (s *Server) sharee(r *http.Request) (sharee, error) {
	if s.cowork == nil {
		return sharee{}, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return sharee{}, err
	}
	return sharee{u}, nil
}

// readableShared keeps the shared pages recipient may read: a copy, and
// a page of an organization the policy service lets recipient read.
func (s *Server) readableShared(r *http.Request, recipient sharee, pages []document.SharedPage) ([]document.SharedPage, error) {
	who := recipient.who
	byOrg := map[string][]document.SharedPage{}
	for _, p := range pages {
		if p.Kind == document.SharedNode {
			byOrg[p.Org] = append(byOrg[p.Org], p)
		}
	}
	allowed := map[string]bool{}
	for slug, group := range byOrg {
		c := &caller{org: orgGRN(slug), user: who}
		off, err := s.coworkOff(r.Context(), c.org)
		if err != nil {
			return nil, err
		}
		if off {
			continue
		}
		kept, err := visible(s, r, c, org.ActionDocumentRead, group, func(p document.SharedPage) grn.GRN {
			return docOf(c.org, p.Node)
		})
		if err != nil {
			return nil, err
		}
		for _, p := range kept {
			allowed[p.Share] = true
		}
	}
	out := make([]document.SharedPage, 0, len(pages))
	for _, p := range pages {
		if p.Kind != document.SharedNode || allowed[p.Share] {
			out = append(out, p)
		}
	}
	return out, nil
}

// sharedRoles is what recipient may do with each of pages, by its share:
// on a copy the role it was shared with, and on a page of an organization
// what the policy service lets them, which a page above it shared only to
// those listed holds below the role of the share, and another share or a
// role may take above it (ADR-0373). A page recipient may no longer read
// has none.
func (s *Server) sharedRoles(r *http.Request, recipient sharee, pages []document.SharedPage) (map[string]document.ShareRole, error) {
	out := make(map[string]document.ShareRole, len(pages))
	nodes := map[string][]document.Node{}
	for _, p := range pages {
		if p.Kind == document.SharedNode {
			nodes[p.Org] = append(nodes[p.Org], document.Node{ID: p.Node})
			continue
		}
		out[p.Share] = p.Role
	}
	for slug, group := range nodes {
		facts, err := s.accessOf(r, &caller{org: orgGRN(slug), user: recipient.who}, group)
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			if p.Kind != document.SharedNode || p.Org != slug {
				continue
			}
			if held, reads := facts[p.Node]; reads {
				out[p.Share] = document.ShareRole(held.access.Role)
			}
		}
	}
	return out, nil
}

func (s *Server) writeSharedPage(w http.ResponseWriter, r *http.Request, recipient sharee, p document.SharedPage) {
	roles, err := s.sharedRoles(r, recipient, []document.SharedPage{p})
	role, reads := roles[p.Share]
	if err == nil && !reads {
		err = document.ErrUnknownShare
	}
	if err == nil && p.Kind == document.SharedNode {
		p.Body, err = s.asRead(r.Context(), recipient.who, orgGRN(p.Org), p.Node, p.Body)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sharedPageToAPI(p, role, true))
}

// mayOnShared refuses unless the policy service lets recipient take
// action on the organization's page a share names, as it does on the
// page's own routes. A copy is the owner's own and is not asked.
func (s *Server) mayOnShared(r *http.Request, recipient sharee, p document.SharedPage, action string) error {
	if p.Kind != document.SharedNode {
		return nil
	}
	c := &caller{org: orgGRN(p.Org), user: recipient.who}
	if err := s.mayOn(r, c, p.Node, action); err != nil {
		return err
	}
	return s.requireCowork(r.Context(), c.org)
}

func (s *Server) sharedPage(w http.ResponseWriter, r *http.Request, recipient sharee, share string) {
	p, err := s.cowork.SharedPage(r.Context(), recipient.id(), share)
	if err == nil {
		err = s.mayOnShared(r, recipient, p, org.ActionDocumentRead)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSharedPage(w, r, recipient, p)
}

func (s *Server) changeShared(w http.ResponseWriter, r *http.Request, recipient sharee, share string) {
	var body apigen.CoworkSharedChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.cowork.SharedPage(r.Context(), recipient.id(), share)
	if err == nil {
		err = s.mayOnShared(r, recipient, cur, org.ActionDocumentWrite)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.cowork.ChangeShared(r.Context(), recipient.id(), share, *asWritten(recipient.who, &body.Body), body.Version)
	if err != nil {
		writeError(w, err)
		return
	}
	if !tells(recipient.who) {
		writeJSON(w, http.StatusOK, apigen.CoworkSharedPage{
			Share: share, Kind: apigen.CoworkSharedPageKind(document.SharedNode), Version: p.Version, Body: &body.Body,
			Role: apigen.CoworkShareRole(document.RoleEdit), Comments: []apigen.CoworkComment{},
		})
		return
	}
	s.writeSharedPage(w, r, recipient, p)
}

// ListCoworkSharedWithMe answers the pages shared with the caller.
func (s *Server) ListCoworkSharedWithMe(w http.ResponseWriter, r *http.Request) {
	me, err := s.sharee(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.sharedWith(w, r, me)
}

// GetCoworkSharedPage reads a page shared with the caller.
func (s *Server) GetCoworkSharedPage(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID) {
	me, err := s.sharee(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.sharedPage(w, r, me, share)
}

// ChangeCoworkSharedPage writes a page shared with the caller to edit.
func (s *Server) ChangeCoworkSharedPage(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID) {
	me, err := s.sharee(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeShared(w, r, me, share)
}

// ExportCoworkSharedPage sends a page shared with the caller as a file.
func (s *Server) ExportCoworkSharedPage(w http.ResponseWriter, r *http.Request, share apigen.CoworkShareID, params apigen.ExportCoworkSharedPageParams) {
	me, err := s.sharee(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := s.cowork.SharedPage(r.Context(), me.id(), share)
	if err == nil {
		err = s.mayOnShared(r, me, p, org.ActionDocumentRead)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if p.Kind == document.SharedNode {
		if p.Body, err = s.asText(r.Context(), orgGRN(p.Org), p.Node, p.Body); err != nil {
			writeError(w, err)
			return
		}
	}
	writeExport(w, p.Name, p.Body, params.Format)
}

// sharingBot is the registered bot presenting its credential or its
// delegated token, and the owner that token speaks for.
func (s *Server) sharingBot(r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, action string) (sharee, error) {
	if s.cowork == nil {
		return sharee{}, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	who, err := s.botActor(r, orgSlug, bot, action)
	if err != nil {
		return sharee{}, err
	}
	return sharee{who}, nil
}

// ListBotCoworkShared answers the pages shared with the bot.
func (s *Server) ListBotCoworkShared(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	me, err := s.sharingBot(r, orgSlug, bot, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	s.sharedWith(w, r, me)
}

// GetBotCoworkSharedPage reads a page shared with the bot.
func (s *Server) GetBotCoworkSharedPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID) {
	me, err := s.sharingBot(r, orgSlug, bot, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	s.sharedPage(w, r, me, share)
}

// ChangeBotCoworkSharedPage writes a page shared with the bot to edit.
func (s *Server) ChangeBotCoworkSharedPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, share apigen.CoworkShareID) {
	me, err := s.sharingBot(r, orgSlug, bot, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	s.changeShared(w, r, me, share)
}
