package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The Inbox's lists of tasks (garam ADR-0377 decisions 14 and 16): the
// index names the pages, the policy service says which the reader may
// read, and only those are opened. No list changes anything.

// taskReader is whose Inbox is read. inbox keeps of the tasks that name
// them those the list is of, nil for every one.
type taskReader struct {
	who   *user.User
	org   grn.GRN
	inbox func(cowork.Task) bool
}

// readable answers the pages of named the reader may read.
func (s *Server) readable(r *http.Request, t taskReader, named []document.NamedTask) ([]document.NamedTask, error) {
	return visible(s, r, &caller{user: t.who}, org.ActionDocumentRead, named, func(n document.NamedTask) grn.GRN { return docOf(n.Org, n.Page) })
}

// openTasks opens tasks the reader may read, in the order of named, and
// keeps those the list is of that are done, or that are not.
func (s *Server) openTasks(r *http.Request, t taskReader, named []document.NamedTask, done bool) ([]document.TaskPage, error) {
	byOrg := map[grn.GRN][]string{}
	for _, n := range named {
		byOrg[n.Org] = append(byOrg[n.Org], n.Page)
	}
	found := make(map[string]document.TaskPage, len(named))
	for of, ids := range byOrg {
		pages, err := s.cowork.Tasks(r.Context(), of, t.who.GRN.String(), ids)
		if err != nil {
			return nil, err
		}
		for _, p := range pages {
			found[p.Node.ID] = p
		}
	}
	out := make([]document.TaskPage, 0, len(found))
	for _, n := range named {
		p, ok := found[n.Page]
		if ok && (document.StatusOf(p.Task) == cowork.StatusDone) == done && (t.inbox == nil || t.inbox(p.Task)) {
			out = append(out, p)
		}
	}
	return out, nil
}

// doneIn answers up to max of the reader's done tasks q asks for, the
// latest done first, reading on past those they may not read.
func (s *Server) doneIn(r *http.Request, t taskReader, q document.TaskQuery, max int) ([]document.TaskPage, error) {
	q.Who, q.Org, q.Done, q.Max = t.who.GRN, t.org, true, max
	var out []document.TaskPage
	for {
		named, err := s.cowork.Named(r.Context(), q)
		if err != nil {
			return nil, err
		}
		kept, err := s.readable(r, t, named)
		if err != nil {
			return nil, err
		}
		pages, err := s.openTasks(r, t, kept, true)
		if err != nil {
			return nil, err
		}
		if out = append(out, pages...); len(out) >= max || len(named) < q.Max {
			return out[:min(len(out), max)], nil
		}
		last := named[len(named)-1]
		q.After = document.Cursor{At: last.DoneAt, ID: last.Page}
	}
}

// countDone is how many done tasks of the reader's q asks for, up to
// max. Every task that names a person is in their Inbox, so theirs are
// counted by the index and nothing of them is opened.
func (s *Server) countDone(r *http.Request, t taskReader, q document.TaskQuery, max int) (int, error) {
	if t.inbox != nil {
		pages, err := s.doneIn(r, t, q, max)
		return len(pages), err
	}
	q.Who, q.Org, q.Done, q.Max = t.who.GRN, t.org, true, document.MaxDoneTasks
	n := 0
	for {
		named, err := s.cowork.Named(r.Context(), q)
		if err != nil {
			return 0, err
		}
		kept, err := s.readable(r, t, named)
		if err != nil {
			return 0, err
		}
		if n += len(kept); n >= max || len(named) < q.Max {
			return min(n, max), nil
		}
		last := named[len(named)-1]
		q.After = document.Cursor{At: last.DoneAt, ID: last.Page}
	}
}

// placeCursor and placeOf carry where a page of open tasks ended.
func placeCursor(p document.TaskPlace) listfilter.Cursor {
	return listfilter.Cursor{Key: fmt.Sprintf("%d %s", p.Stage, p.At.UTC().Format(time.RFC3339Nano)), ID: p.Page}
}

func placeOf(c listfilter.Cursor) (document.TaskPlace, error) {
	stage, at, _ := strings.Cut(c.Key, " ")
	n, err := strconv.Atoi(stage)
	if err != nil {
		return document.TaskPlace{}, listfilter.ErrToken
	}
	t, err := listfilter.Cursor{Key: at}.Time()
	return document.TaskPlace{Stage: n, At: t, Page: c.ID}, err
}

func countTasks(tasks []document.TaskPage, who string) apigen.CoworkTaskCounts {
	var out apigen.CoworkTaskCounts
	for _, p := range tasks {
		switch p.Task.StageFor(who) {
		case cowork.StageYours:
			if p.Later == nil && p.Task.Calls(who, p.Asks(who)) {
				out.Yours++
			}
		case cowork.StageDelivered:
			out.Delivered++
		case cowork.StageDoing:
			out.Doing++
		case cowork.StageWaiting:
			out.Waiting++
		}
	}
	return out
}

// openList answers a page of the reader's open tasks.
func (s *Server) openList(r *http.Request, t taskReader, p listfilter.Page) (apigen.CoworkTaskList, error) {
	var out apigen.CoworkTaskList
	var after document.TaskPlace
	if !p.After.IsZero() {
		var err error
		if after, err = placeOf(p.After); err != nil {
			return out, err
		}
	}
	named, err := s.cowork.Named(r.Context(), document.TaskQuery{Who: t.who.GRN, Org: t.org})
	if err != nil {
		return out, err
	}
	if named, err = s.readable(r, t, named); err != nil {
		return out, err
	}
	tasks, err := s.openTasks(r, t, named, false)
	if err != nil {
		return out, err
	}
	who := t.who.GRN.String()
	document.OrderTasks(tasks, who)
	out.Counts = countTasks(tasks, who)
	if out.Counts.Done, err = s.countDone(r, t, document.TaskQuery{}, document.MaxDoneTasks); err != nil {
		return out, err
	}
	for !p.After.IsZero() && len(tasks) > 0 && tasks[0].Place(who).Compare(after) <= 0 {
		tasks = tasks[1:]
	}
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t document.TaskPage) listfilter.Cursor { return placeCursor(t.Place(who)) })
	out.Tasks, err = s.tasksToAPI(r, t.who, tasks)
	return out, err
}

// doneList answers a page of the reader's done tasks of a span.
func (s *Server) doneList(r *http.Request, t taskReader, q document.TaskQuery, p listfilter.Page) (apigen.CoworkTaskList, error) {
	var out apigen.CoworkTaskList
	var err error
	if out.Counts.Done, err = s.countDone(r, t, q, document.MaxDoneTasks); err != nil {
		return out, err
	}
	if !p.After.IsZero() {
		q.After.ID = p.After.ID
		if q.After.At, err = p.After.Time(); err != nil {
			return out, err
		}
	}
	tasks, err := s.doneIn(r, t, q, p.Size+1)
	if err != nil {
		return out, err
	}
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t document.TaskPage) listfilter.Cursor {
		var at time.Time
		if t.DoneAt != nil {
			at = *t.DoneAt
		}
		return listfilter.At(at, t.Node.ID)
	})
	out.Tasks, err = s.tasksToAPI(r, t.who, tasks)
	return out, err
}

func (s *Server) writeTasks(w http.ResponseWriter, out apigen.CoworkTaskList, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ListMyCoworkTasks lists the caller's open tasks in every organization.
func (s *Server) ListMyCoworkTasks(w http.ResponseWriter, r *http.Request, params apigen.ListMyCoworkTasksParams) {
	who, err := s.inboxPerson(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.TasksPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.openList(r, taskReader{who: who}, p)
	s.writeTasks(w, out, err)
}

// ListMyDoneCoworkTasks lists the caller's done tasks in every
// organization, the latest done first.
func (s *Server) ListMyDoneCoworkTasks(w http.ResponseWriter, r *http.Request, params apigen.ListMyDoneCoworkTasksParams) {
	who, err := s.inboxPerson(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.TasksPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	var q document.TaskQuery
	if params.From != nil {
		q.From = *params.From
	}
	if params.To != nil {
		q.To = *params.To
	}
	if params.From != nil && params.To != nil && q.To.Before(q.From) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "to is not before from"))
		return
	}
	out, err := s.doneList(r, taskReader{who: who}, q, p)
	s.writeTasks(w, out, err)
}

// ListBotCoworkTasks lists the tasks in a registered bot's Inbox: those
// that name it, but for one it only answers for.
func (s *Server) ListBotCoworkTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, params apigen.ListBotCoworkTasksParams) {
	who, err := s.inboxBot(r, orgSlug, slug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.TasksPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	me := who.GRN.String()
	t := taskReader{who: who, org: orgGRN(orgSlug), inbox: func(t cowork.Task) bool {
		return t.Assignee == me || t.Next == me || t.RequestedBy == me
	}}
	var out apigen.CoworkTaskList
	if params.Done != nil && *params.Done {
		out, err = s.doneList(r, t, document.TaskQuery{}, p)
	} else {
		out, err = s.openList(r, t, p)
	}
	s.writeTasks(w, out, err)
}
