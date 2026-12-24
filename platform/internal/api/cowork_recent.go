package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
)

const (
	recentPages    = 20
	maxRecentPages = 50
	// recentRounds bounds the batches a list of the latest pages reads,
	// and so the pages it asks the policy service about, however many
	// pages there are and however few the caller may read (ADR-0416).
	recentRounds = 3
)

// listRecentPages answers the pages that changed last that the caller may
// read, each with the title of the page above where they may read that
// one too.
func (s *Server) listRecentPages(w http.ResponseWriter, r *http.Request, c *caller, params apigen.ListCoworkPagesParams) {
	size := recentPages
	if params.PageSize != nil {
		size = min(max(int(*params.PageSize), 1), maxRecentPages)
	}
	if chatQuery(params.Parent) != "" || params.Trashed != nil && *params.Trashed || chatQuery(params.PageToken) != "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "recent takes no parent, trashed or pageToken"))
		return
	}
	nodes, err := s.readableRecent(r, c, size)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	titles, err := s.parentTitles(r.Context(), r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	out := pageList(nodes, a, nil)
	// A page whose access was withdrawn while it was read is not in out,
	// so its row is found by its id.
	for i := range out.Pages {
		if parent := out.Pages[i].Parent; parent != nil {
			if title, ok := titles[*parent]; ok {
				out.Pages[i].ParentTitle = &title
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) readableRecent(r *http.Request, c *caller, size int) ([]document.Node, error) {
	visible := s.visible(r, c)
	var kept []document.Node
	var after document.Cursor
	for round := 0; round < recentRounds && len(kept) < size; round++ {
		batch, err := s.cowork.Recent(r.Context(), c.org, after, size)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		last := batch[len(batch)-1]
		after = document.Cursor{At: last.ChangedAt, ID: last.ID}
		full := len(batch) == size
		batch = slices.DeleteFunc(batch, func(n document.Node) bool {
			sheet := n.SheetOf()
			return cowork.IsDrawer(n.Kind, n.Parent, &sheet)
		})
		batch, err = s.withoutAttachments(r.Context(), c, batch)
		if err != nil {
			return nil, err
		}
		shown, err := visible(r.Context(), batch)
		if err != nil {
			return nil, err
		}
		kept = append(kept, shown...)
		if !full {
			break
		}
	}
	return kept[:min(len(kept), size)], nil
}

// withoutAttachments drops the files under a page that is no drawer. The
// store has left out those under anything but a page at the top, so the
// mark of the page above decides, which only its sheet says.
func (s *Server) withoutAttachments(ctx context.Context, c *caller, nodes []document.Node) ([]document.Node, error) {
	var above []string
	for _, n := range nodes {
		if n.Kind == cowork.PageKindFile && n.Parent != "" && !slices.Contains(above, n.Parent) {
			above = append(above, n.Parent)
		}
	}
	if len(above) == 0 {
		return nodes, nil
	}
	sheets, err := s.cowork.ParentSheets(ctx, c.org, above)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(nodes, func(n document.Node) bool {
		return n.Kind == cowork.PageKindFile && n.Parent != "" &&
			!cowork.IsDrawer(cowork.PageKindPage, "", sheets[n.Parent])
	}), nil
}

// parentTitles answers the titles of the pages above nodes that the
// caller may read, asked of the policy service in one batch.
func (s *Server) parentTitles(ctx context.Context, r *http.Request, c *caller, nodes []document.Node) (map[string]string, error) {
	var parents []document.Node
	seen := map[string]bool{}
	for _, n := range nodes {
		if n.Parent != "" && !seen[n.Parent] {
			seen[n.Parent] = true
			parents = append(parents, document.Node{ID: n.Parent})
		}
	}
	if len(parents) == 0 {
		return nil, nil
	}
	readable, err := visible(s, r.WithContext(ctx), c, org.ActionDocumentRead, parents, func(n document.Node) grn.GRN {
		return docOf(c.org, n.ID)
	})
	if err != nil {
		return nil, err
	}
	return s.cowork.PageTitles(ctx, c.org, idsOfPages(readable))
}
