package api

import (
	"context"
	"maps"
	"net/http"
	"slices"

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
	nodes, partial, err := s.readableRecent(r, c, size)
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
	out.Partial = &partial
	setParentTitles(out.Pages, titles)
	writeJSON(w, http.StatusOK, out)
}

// readableRecent answers the latest pages the caller may read, at most
// size, and whether it stopped at recentRounds with fewer: an older one
// they may read can then be there.
func (s *Server) readableRecent(r *http.Request, c *caller, size int) ([]document.Node, bool, error) {
	visible := s.visible(r, c)
	drawers, err := s.cowork.Drawers(r.Context(), c.org)
	if err != nil {
		return nil, false, err
	}
	var kept []document.Node
	var after document.Cursor
	for range recentRounds {
		batch, err := s.cowork.Recent(r.Context(), c.org, drawers, after, size)
		if err != nil {
			return nil, false, err
		}
		full := len(batch) == size
		if len(batch) > 0 {
			last := batch[len(batch)-1]
			after = document.Cursor{At: last.ChangedAt, ID: last.ID}
		}
		shown, err := visible(r.Context(), batch)
		if err != nil {
			return nil, false, err
		}
		kept = append(kept, shown...)
		if !full || len(kept) >= size {
			return kept[:min(len(kept), size)], false, nil
		}
	}
	return kept, true, nil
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
	titles, err := s.cowork.PageTitles(ctx, c.org, idsOfPages(readable))
	if err != nil {
		return nil, err
	}
	// The marks are asked for after the titles, so that no title is of a
	// later write than its mark.
	shown, err := s.named(r.WithContext(ctx), c, slices.Collect(maps.Keys(titles)))
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(titles, func(id, _ string) bool { return !slices.Contains(shown, id) })
	return titles, nil
}
