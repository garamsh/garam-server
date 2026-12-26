package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
)

// templatesPerPage is how many templates one answer holds at most.
const templatesPerPage = 200

// ListCoworkTemplates lists the templates the caller may read, by
// title, without their bodies (garam ADR-0436).
func (s *Server) ListCoworkTemplates(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListCoworkTemplatesParams) {
	c, err := s.coworkIn(r, orgSlug, s.actor)
	if err == nil && c.user.Errand != nil {
		err = identity.ErrInsufficientScope
	}
	if err == nil {
		err = s.authorize(r, c.org, c.user, org.ActionDocumentRead)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, templatesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	all, err := s.cowork.Templates(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	document.SortTemplates(all)
	from := 0
	for from < len(all) && p.After != (listfilter.Cursor{}) &&
		(all[from].Title < p.After.Key || all[from].Title == p.After.Key && all[from].ID <= p.After.ID) {
		from++
	}
	// The token is cut before the pages the caller may not read are left
	// out, so an answer may hold fewer than its size and still carry one.
	nodes, next := listfilter.Cut(all[from:min(len(all), from+p.Size+1)], p, func(n document.Node) listfilter.Cursor {
		return listfilter.Cursor{Key: n.Title, ID: n.ID}
	})
	// The answer holds those of them the caller may read.
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageList(nodes, a, next))
}

// templateDraft reads the two fields of a new page's draft that name
// another page, and refuses what may not come with them: nothing comes
// with templateOf, and with fromTemplate only a place (garam ADR-0436).
func (s *Server) templateDraft(r *http.Request, c *caller, body apigen.CoworkPageDraft) (document.NodeDraft, error) {
	var source string
	var d document.NodeDraft
	switch {
	case body.TemplateOf != nil:
		if isRegisteredBot(c.user) || c.user.Errand != nil {
			return d, identity.ErrInsufficientScope
		}
		if body != (apigen.CoworkPageDraft{TemplateOf: body.TemplateOf}) {
			return d, cowork.ErrTemplate
		}
		source = *body.TemplateOf
		d.TemplateOf = source
	default:
		if body != (apigen.CoworkPageDraft{FromTemplate: body.FromTemplate, Parent: body.Parent, After: body.After}) {
			return d, cowork.ErrTemplate
		}
		source = *body.FromTemplate
		d.FromTemplate, d.Parent, d.After = source, chatQuery(body.Parent), chatQuery(body.After)
	}
	return d, s.mayOn(r, c, source, org.ActionDocumentRead)
}
