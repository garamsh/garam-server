package api

import (
	"net/http"
	"slices"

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
	nodes, next, err := s.readableTemplates(r, c, all, p)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageList(nodes, a, next))
}

// readableTemplates is one page of those of all, in the list's order,
// that the caller may read, and the token of the next. It reads on past
// the ones they may not, so the token names the last page shown and
// never one they were not; it holds that page's ID alone. A token whose
// page is no longer a template is refused, and the caller starts again.
func (s *Server) readableTemplates(r *http.Request, c *caller, all []document.Node, p listfilter.Page) ([]document.Node, *string, error) {
	from := 0
	if p.After != (listfilter.Cursor{}) {
		at := slices.IndexFunc(all, func(n document.Node) bool { return n.ID == p.After.ID })
		if at < 0 {
			return nil, nil, listfilter.ErrToken
		}
		from = at + 1
	}
	var kept []document.Node
	for from < len(all) && len(kept) <= p.Size {
		batch := all[from:min(from+p.Size+1, len(all))]
		from += len(batch)
		shown, err := s.mayList(r, c)(r.Context(), batch)
		if err != nil {
			return nil, nil, err
		}
		kept = append(kept, shown...)
	}
	kept, next := listfilter.Cut(kept, p, func(n document.Node) listfilter.Cursor {
		return listfilter.Cursor{ID: n.ID}
	})
	return kept, next, nil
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
