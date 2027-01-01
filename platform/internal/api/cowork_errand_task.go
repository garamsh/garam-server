package api

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam/lib/grn"
)

// What a run of a task's errand reads of documents (garam ADR-0475
// decision 18): the pages its task links and those under them, each only
// where everybody in the task may read it.

// keptUnder is what the reads of the caller's run are kept under.
func keptUnder(c *caller) document.TaskReading {
	on := c.user.Errand
	return document.TaskReading{Org: on.Org, Task: on.Task, Bot: on.Bot.String(), Conversation: on.Conversation}
}

// taskReading is the caller's run with what its task links and who is
// in it, as they are now, and who is in it by name.
func (s *Server) taskReading(r *http.Request, c *caller) (document.TaskReading, []string, error) {
	out := keptUnder(c)
	t, err := s.tasks.Read(r.Context(), out.Org, c.user.GRN.String(), out.Task)
	if err != nil {
		return out, nil, err
	}
	for _, l := range t.Links {
		g, err := grn.Parse(l.Target)
		if l.Service == orgservice.Cowork && err == nil && g.ServiceType == serviceTypeDocument {
			out.Linked = append(out.Linked, g.Identifier)
		}
	}
	out.Readers = document.TaskReaders(t.People, out.Bot)
	return out, t.People, nil
}

// mayReadOnTask answers which of the pages ids the caller's run of a
// task's errand may read. It keeps none as read (keepOnTask).
func (s *Server) mayReadOnTask(r *http.Request, c *caller, ids []string) (map[string]bool, error) {
	reading, people, err := s.taskReading(r, c)
	if err != nil {
		return nil, err
	}
	return s.cowork.MayReadForTask(r.Context(), reading, ids, func(ids []string) (map[string]bool, error) {
		asked, err := s.coveredFor(r, reading.Org, "", people, ids)
		return asked.Lets, err
	})
}

// keepOnTask keeps pages as read by the conversation of the caller's
// run, before they are answered. A page with outside words marks the
// run, whatever its PC said: the server's own knowledge wins.
func (s *Server) keepOnTask(r *http.Request, c *caller, ids []string) error {
	marked, err := s.cowork.KeepTaskReads(r.Context(), keptUnder(c), ids)
	if err != nil || !marked {
		return err
	}
	return s.tasks.MarkErrand(r.Context(), c.user.GRN.String(), c.user.Errand.ID)
}

// previewedToErrand is those of the pages ids a preview may show the
// caller: all of them but under an errand, whose run is shown what it
// may read by itself, and has then read it.
func (s *Server) previewedToErrand(r *http.Request, c *caller, ids []string) ([]string, error) {
	if c.user.Errand == nil || len(ids) == 0 {
		return ids, nil
	}
	reads, err := s.readOnErrand(r, c, ids)
	if err != nil {
		return nil, err
	}
	shown := make([]document.Node, 0, len(reads))
	for _, id := range slices.Sorted(maps.Keys(reads)) {
		shown = append(shown, document.Node{ID: id})
	}
	shown, err = visible(s, r, c, org.ActionDocumentErrand, shown, func(n document.Node) grn.GRN { return docOf(c.org, n.ID) })
	return idsOfPages(shown), err
}

// errandPreviews answers what the links of a task lead to, as its
// errand's run is shown it: its pages alone, since it reaches no other
// task (decision 18).
func (s *Server) errandPreviews(r *http.Request, c *caller, links []string) ([]apigen.LinkPreview, error) {
	a := asked{previews: make([]apigen.LinkPreview, len(links)), pages: map[string][]int{}}
	for i, link := range links {
		a.previews[i] = apigen.LinkPreview{Link: link, State: apigen.LinkPreviewHidden}
		if strings.HasPrefix(link, "https://") {
			a.previews[i].State = apigen.LinkPreviewUnavailable
			continue
		}
		g, err := grn.Parse(link)
		if err == nil && g.Organization == c.org.Identifier && g.Service == "iam" && g.Ancestors == "" &&
			g.ServiceType == serviceTypeDocument {
			namedID(a.pages, g.Identifier, i)
		}
	}
	if err := s.previewPages(r, c, a); err != nil {
		return nil, err
	}
	return a.previews, nil
}
