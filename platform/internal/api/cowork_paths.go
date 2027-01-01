package api

import (
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// unreadTitle stands in a path for a page above that the caller may
// not read. It keeps the page's place, so the path says how deep a page
// lies and nothing of what is above it.
const unreadTitle = "…"

// paths answers, for each of the pages ids, the titles from the top
// down to it. A page above one is named only to a caller who may read
// it (ADR-0373), and all of them are asked of the policy service in one
// batch; where the service does not answer, none above is named, and for
// a run of a bot as [Server.named] says. The
// page itself is named: the request was already answered for it. A page
// whose trail cannot be read is left out.
func (s *Server) paths(r *http.Request, c *caller, ids []string) map[string][]string {
	trails := make(map[string][]document.Crumb, len(ids))
	var above []string
	seen := map[string]bool{}
	for _, id := range ids {
		trail, err := s.cowork.Trail(r.Context(), c.org, id)
		if err != nil || len(trail) == 0 {
			continue
		}
		trails[id] = trail
		for _, crumb := range trail[:len(trail)-1] {
			if !seen[crumb.ID] {
				seen[crumb.ID] = true
				above = append(above, crumb.ID)
			}
		}
	}
	readable := map[string]bool{}
	if kept, err := visible(s, r, c, org.ActionDocumentRead, above, func(id string) grn.GRN { return docOf(c.org, id) }); err == nil {
		if kept, err = s.named(r, c, kept); err != nil {
			kept = nil
		}
		for _, id := range kept {
			readable[id] = true
		}
	}
	out := make(map[string][]string, len(trails))
	for id, trail := range trails {
		titles := make([]string, len(trail))
		for i, crumb := range trail {
			titles[i] = unreadTitle
			if i == len(trail)-1 || readable[crumb.ID] {
				titles[i] = crumb.Title
			}
		}
		out[id] = titles
	}
	return out
}
