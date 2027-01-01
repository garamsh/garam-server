package api

import (
	"cmp"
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

// taskReader is whose Inbox is read, in one organization.
type taskReader struct {
	who *user.User
	org grn.GRN
}

// readable answers the pages of named the reader may read.
func (s *Server) readable(r *http.Request, t taskReader, named []document.NamedTask) ([]document.NamedTask, error) {
	return visible(s, r, &caller{user: t.who}, org.ActionDocumentRead, named, func(n document.NamedTask) grn.GRN { return docOf(n.Org, n.Page) })
}

// openTasks opens tasks the reader may read, in the order of named, and
// keeps those that are done, or that are not.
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
		if ok && (document.StatusOf(p.Task) == cowork.StatusDone) == done {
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
// max. The index holds whose Inbox a task is in and when it was done,
// so they are counted by it and none is opened.
func (s *Server) countDone(r *http.Request, t taskReader, q document.TaskQuery, max int) (int, error) {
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
		switch p.Stage(who) {
		case cowork.StageYours:
			if p.Later == nil && p.Calls(who) {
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

// openAfter answers up to max of the reader's open tasks that stand
// after the place of the cursor, in the order they are listed, and the
// counts of the whole list.
func (s *Server) openAfter(r *http.Request, t taskReader, from listfilter.Cursor, max int) ([]document.TaskPage, apigen.CoworkTaskCounts, error) {
	var counts apigen.CoworkTaskCounts
	var after document.TaskPlace
	if !from.IsZero() {
		var err error
		if after, err = placeOf(from); err != nil {
			return nil, counts, err
		}
	}
	named, err := s.cowork.Named(r.Context(), document.TaskQuery{Who: t.who.GRN, Org: t.org})
	if err != nil {
		return nil, counts, err
	}
	if named, err = s.readable(r, t, named); err != nil {
		return nil, counts, err
	}
	// Neither the open tasks nor the count of the done ones rests on the
	// other.
	var tasks []document.TaskPage
	var done int
	err = sideBySide(r,
		func(r *http.Request) (err error) {
			tasks, err = s.openTasks(r, t, named, false)
			return err
		},
		func(r *http.Request) (err error) {
			done, err = s.countDone(r, t, document.TaskQuery{}, document.MaxDoneTasks)
			return err
		},
	)
	if err != nil {
		return nil, counts, err
	}
	who := t.who.GRN.String()
	document.OrderTasks(tasks, who)
	counts = countTasks(tasks, who)
	counts.Done = done
	for !from.IsZero() && len(tasks) > 0 && tasks[0].Place(who).Compare(after) <= 0 {
		tasks = tasks[1:]
	}
	return tasks[:min(len(tasks), max)], counts, nil
}

// doneAfter is openAfter of the done tasks of a span, the latest done
// first.
func (s *Server) doneAfter(r *http.Request, t taskReader, q document.TaskQuery, from listfilter.Cursor, max int) ([]document.TaskPage, apigen.CoworkTaskCounts, error) {
	var counts apigen.CoworkTaskCounts
	var err error
	if counts.Done, err = s.countDone(r, t, q, document.MaxDoneTasks); err != nil {
		return nil, counts, err
	}
	if !from.IsZero() {
		q.After.ID = from.ID
		if q.After.At, err = from.Time(); err != nil {
			return nil, counts, err
		}
	}
	tasks, err := s.doneIn(r, t, q, max)
	return tasks, counts, err
}

func doneAt(p document.TaskPage) time.Time {
	if p.DoneAt == nil {
		return time.Time{}
	}
	return *p.DoneAt
}

func doneCursor(p document.TaskPage) listfilter.Cursor { return listfilter.At(doneAt(p), p.Node.ID) }

// openList answers a page of the reader's open tasks in one
// organization.
func (s *Server) openList(r *http.Request, t taskReader, p listfilter.Page) (apigen.CoworkTaskList, error) {
	var out apigen.CoworkTaskList
	tasks, counts, err := s.openAfter(r, t, p.After, p.Size+1)
	if err != nil {
		return out, err
	}
	who := t.who.GRN.String()
	out.Counts = counts
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t document.TaskPage) listfilter.Cursor { return placeCursor(t.Place(who)) })
	out.Tasks, err = s.tasksToAPI(r, t.who, tasks)
	return out, err
}

// doneList answers a page of the reader's done tasks of a span in one
// organization.
func (s *Server) doneList(r *http.Request, t taskReader, q document.TaskQuery, p listfilter.Page) (apigen.CoworkTaskList, error) {
	var out apigen.CoworkTaskList
	tasks, counts, err := s.doneAfter(r, t, q, p.After, p.Size+1)
	if err != nil {
		return out, err
	}
	out.Counts = counts
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, doneCursor)
	out.Tasks, err = s.tasksToAPI(r, t.who, tasks)
	return out, err
}

// listedTask is a task of one organization's part of a list of them
// all.
type listedTask struct {
	page document.TaskPage
	task apigen.CoworkTask
}

type taskPart struct {
	tasks  []listedTask
	counts apigen.CoworkTaskCounts
}

// everyTasks answers a page of the caller's tasks of every
// organization, each read by after.
func (s *Server) everyTasks(r *http.Request, who *user.User, only *string, size int, token *string,
	after func(*http.Request, taskReader, listfilter.Cursor) ([]document.TaskPage, apigen.CoworkTaskCounts, error),
	check func(listfilter.Cursor) error, before func(a, b document.TaskPage) int, cursor func(document.TaskPage) listfilter.Cursor,
) (apigen.CoworkTaskList, error) {
	var out apigen.CoworkTaskList
	at, err := placesOf(token)
	if err != nil {
		return out, err
	}
	// A place that does not read is the token's fault and no
	// organization's.
	for _, c := range at.held {
		if err := check(c); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, who.GRN, only, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	left, err := s.orgsLeft(r.Context(), ownGRNs(orgs))
	if err != nil {
		return out, err
	}
	read, err := eachOrg(s, r, orgs, only != nil, func(r *http.Request, o ownOrg) (taskPart, error) {
		var part taskPart
		if off, err := s.coworkOff(r.Context(), o.grn); err != nil || off {
			return part, err
		}
		if left[o.grn] {
			return part, errTasksLeft
		}
		pages, counts, err := after(r, taskReader{who: who, org: o.grn}, at.after(o.grn.String()))
		if err != nil {
			return part, err
		}
		tasks, err := s.tasksToAPI(r, who, pages)
		if err != nil {
			return part, err
		}
		part.counts = counts
		for i, page := range pages {
			part.tasks = append(part.tasks, listedTask{page: page, task: tasks[i]})
		}
		return part, nil
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = read.orgs
	parts := make(map[string][]listedTask, len(read.values))
	for of, part := range read.values {
		parts[of] = part.tasks
		out.Counts.Yours += part.counts.Yours
		out.Counts.Delivered += part.counts.Delivered
		out.Counts.Doing += part.counts.Doing
		out.Counts.Waiting += part.counts.Waiting
		out.Counts.Done = min(out.Counts.Done+part.counts.Done, document.MaxDoneTasks)
	}
	listed, next := mergeParts(parts, size, at,
		func(a, b listedTask) int { return before(a.page, b.page) },
		func(t listedTask) listfilter.Cursor { return cursor(t.page) })
	out.NextPageToken = next
	out.Tasks = make([]apigen.CoworkTask, 0, len(listed))
	for _, t := range listed {
		out.Tasks = append(out.Tasks, t.task)
	}
	return out, nil
}

func (s *Server) writeTasks(w http.ResponseWriter, out apigen.CoworkTaskList, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ListMyCoworkTasks lists the caller's open tasks in every
// organization.
func (s *Server) ListMyCoworkTasks(w http.ResponseWriter, r *http.Request, params apigen.ListMyCoworkTasksParams) {
	who, err := s.inboxPerson(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, document.TasksPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	key := who.GRN.String()
	out, err := s.everyTasks(r, who, params.OnlyOrg, p.Size, params.PageToken,
		func(r *http.Request, t taskReader, from listfilter.Cursor) ([]document.TaskPage, apigen.CoworkTaskCounts, error) {
			return s.openAfter(r, t, from, p.Size+1)
		},
		func(c listfilter.Cursor) error { _, err := placeOf(c); return err },
		func(a, b document.TaskPage) int { return a.Place(key).Compare(b.Place(key)) },
		func(t document.TaskPage) listfilter.Cursor { return placeCursor(t.Place(key)) })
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
	p, err := listfilter.ParsePage(params.PageSize, nil, document.TasksPerPage)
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
	out, err := s.everyTasks(r, who, params.OnlyOrg, p.Size, params.PageToken,
		func(r *http.Request, t taskReader, from listfilter.Cursor) ([]document.TaskPage, apigen.CoworkTaskCounts, error) {
			return s.doneAfter(r, t, q, from, p.Size+1)
		},
		func(c listfilter.Cursor) error { _, err := c.Time(); return err },
		func(a, b document.TaskPage) int {
			return cmp.Or(doneAt(b).Compare(doneAt(a)), cmp.Compare(b.Node.ID, a.Node.ID))
		},
		doneCursor)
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
	t := taskReader{who: who, org: orgGRN(orgSlug)}
	var out apigen.CoworkTaskList
	if params.Done != nil && *params.Done {
		out, err = s.doneList(r, t, document.TaskQuery{}, p)
	} else {
		out, err = s.openList(r, t, p)
	}
	if err == nil {
		out.Tasks, err = asGiven(s, r, out.Tasks, unkept)
	}
	s.writeTasks(w, out, err)
}
