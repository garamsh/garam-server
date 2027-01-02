package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The line of a task made in a page (garam ADR-0521 decisions 10 to 13).

// writtenPage is the ID of the page a task is made in, as it is kept. A
// page the caller may not write is refused as one that is not there.
func (s *Server) writtenPage(r *http.Request, c *caller, sent string) (string, error) {
	page, err := uuid.Parse(sent)
	if err != nil {
		return "", errTaskReference
	}
	id := page.String()
	if _, err := s.linkablePages(r, c, []string{id}); err != nil {
		return "", err
	}
	if requireNamedScope(r, c, org.ActionDocumentWrite) != nil {
		return "", errTaskReference
	}
	may, err := visible(s, r, c, org.ActionDocumentWrite, []string{id},
		func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return "", err
	}
	if len(may) == 0 {
		return "", errTaskReference
	}
	return id, nil
}

// madeInRead are the pages tasks were made in that the caller reads now,
// which alone a task names. What cannot be asked names none.
func (s *Server) madeInRead(r *http.Request, c *caller, tasks []task.State) map[string]bool {
	var ids []string
	for _, t := range tasks {
		if t.MadeIn != "" {
			ids = append(ids, t.MadeIn)
		}
	}
	// An errand is told of no page its task was made in.
	if len(ids) == 0 || c.user.Errand != nil || requireNamedScope(r, c, org.ActionDocumentRead) != nil {
		return nil
	}
	slices.Sort(ids)
	read, err := s.readPages(r, c, slices.Compact(ids))
	if err != nil {
		slog.WarnContext(r.Context(), "where a task was made is not said", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]bool, len(read))
	for _, id := range read {
		out[id] = true
	}
	return out
}

// readPages are those of ids that are pages there and that the caller
// reads.
func (s *Server) readPages(r *http.Request, c *caller, ids []string) ([]string, error) {
	cowork := s.reached[orgservice.Cowork]
	if cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "the service is not configured")
	}
	within, cancel := context.WithTimeout(r.Context(), previewWait)
	defer cancel()
	held, err := cowork.Previews(within, c.org, ids)
	if err != nil {
		return nil, errorx.Wrap(err, "ask the service of a page", errorx.KindUnavailable)
	}
	there := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { _, ok := held[id]; return !ok })
	return visible(s, r, c, org.ActionDocumentRead, there, func(id string) grn.GRN { return docOf(c.org, id) })
}

// ListPageTasks implements apigen.ServerInterface.
func (s *Server) ListPageTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListPageTasksParams) {
	out, err := s.pageTasks(r, orgSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// pageTasks answers the lines of the tasks made in a page to whoever
// reads the page now. It asks no right over tasks: a line is the page's
// reader's.
func (s *Server) pageTasks(r *http.Request, orgSlug apigen.Org, params apigen.ListPageTasksParams) (apigen.PageTaskList, error) {
	out := apigen.PageTaskList{Tasks: []apigen.PageTask{}}
	c, err := s.taskParty(r, orgSlug)
	if err != nil {
		return out, err
	}
	// An errand holds one task and no page's list.
	if c.user.Errand != nil {
		return out, errTaskReference
	}
	// A page's lines are no token's without the scope to read it.
	if err := requireNamedScope(r, c, org.ActionDocumentRead); err != nil {
		return out, err
	}
	if s.tasks == nil {
		return out, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	if err := s.tasks.Open(r.Context(), c.org); err != nil {
		return out, err
	}
	page, err := uuid.Parse(params.Page)
	if err != nil {
		return out, errTaskReference
	}
	if _, err := s.linkablePages(r, c, []string{page.String()}); err != nil {
		return out, err
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, taskPageSize)
	if err != nil {
		return out, err
	}
	after, err := taskAfter(params.PageToken)
	if err != nil {
		return out, err
	}
	read, err := s.tasks.MadeIn(r.Context(), c.org, c.user.GRN.String(), page.String(), after, p.Size+1)
	if err != nil {
		return out, err
	}
	read, out.NextPageToken = cutTasks(read, p.Size, func(t task.State) task.Place {
		return task.Place{At: t.MadeAt, ID: t.ID}
	})
	// A task that does not open has no line to say.
	read = slices.DeleteFunc(read, func(t task.State) bool { return t.Unreadable })
	if read, err = asGiven(s, r, read, taskIsMarked); err != nil {
		return out, err
	}
	var ids []string
	for _, t := range read {
		ids = append(append(ids, t.Head.Assignee), t.Head.Helpers...)
	}
	v, err := s.taskViewing(r, c, ids)
	if err != nil {
		return out, err
	}
	for _, t := range read {
		line := apigen.PageTask{
			Id: t.ID, Title: t.Head.Title, Status: apigen.TaskStatus(t.Head.Status),
			Assignee: v.person(t.Head.Assignee), Due: optional(t.Head.Due), Outside: &t.Outside,
		}
		if len(t.Head.Helpers) > 0 {
			helpers := v.people(t.Head.Helpers)
			line.Helpers = &helpers
		}
		out.Tasks = append(out.Tasks, line)
	}
	return out, nil
}
