package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The lists of the base's tasks (garam ADR-0475 decision 14). None says
// anything of a task whoever it is read for is not in, and none changes
// anything.

// taskIDsAtOnce is the most tasks one request reads by their IDs.
const taskIDsAtOnce = 100

var errTaskListBy = errorx.New(errorx.KindInvalidArgument, "give either id or link, not both")

// errTasksNotMoved leaves an organization whose tasks are not moved yet
// out of a list of them all.
var errTasksNotMoved = errorx.New(errorx.KindUnavailable, "this organization's tasks are not moved yet")

// taskPlaceCursor and taskPlaceOf carry where a page of tasks ended.
func taskPlaceCursor(p task.Place) listfilter.Cursor {
	return placeCursor(document.TaskPlace{Stage: p.Stage, At: p.At, Page: p.ID})
}

func taskPlaceOf(c listfilter.Cursor) (task.Place, error) {
	p, err := placeOf(c)
	if err != nil {
		return task.Place{}, err
	}
	if _, err := uuid.Parse(p.Page); err != nil {
		return task.Place{}, listfilter.ErrToken
	}
	return task.Place{Stage: p.Stage, At: p.At, ID: p.Page}, nil
}

// taskAfter reads the token of a list of one organization.
func taskAfter(token *apigen.PageToken) (*task.Place, error) {
	p, err := listfilter.ParsePage(nil, token, taskPageSize)
	if err != nil || p.After.IsZero() {
		return nil, err
	}
	at, err := taskPlaceOf(p.After)
	return &at, err
}

// cutTasks cuts read, which holds one more than size where more follow,
// to a page and its token. place is where each stands in its list.
func cutTasks(read []task.State, size int, place func(task.State) task.Place) ([]task.State, *string) {
	return listfilter.Cut(read, listfilter.Page{Size: size}, func(t task.State) listfilter.Cursor { return taskPlaceCursor(place(t)) })
}

// ListTasks implements apigen.ServerInterface.
func (s *Server) ListTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListTasksParams) {
	c, by, err := s.taskCall(r, orgSlug, org.ActionTaskRead)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.tasksBy(r, c, by.ID, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// tasksBy answers the tasks viewer is in that params name, by their IDs
// or by what they link.
func (s *Server) tasksBy(r *http.Request, c *caller, viewer string, params apigen.ListTasksParams) (apigen.TaskList, error) {
	var out apigen.TaskList
	link := chatQuery(params.Link)
	if (params.Id == nil) == (link == "") {
		return out, errTaskListBy
	}
	var read []task.State
	if params.Id != nil {
		if len(*params.Id) > taskIDsAtOnce {
			return out, errorx.New(errorx.KindInvalidArgument, "at most 100 tasks are read at once")
		}
		var err error
		if read, err = s.tasks.Those(r.Context(), c.org, viewer, *params.Id); err != nil {
			return out, err
		}
	} else {
		target, _, _ := strings.Cut(link, "#")
		if _, err := grn.Parse(target); err != nil {
			return out, errorx.New(errorx.KindInvalidArgument, "link is a GRN, with a locator or without")
		}
		p, err := listfilter.ParsePage(params.PageSize, nil, taskPageSize)
		if err != nil {
			return out, err
		}
		after, err := taskAfter(params.PageToken)
		if err != nil {
			return out, err
		}
		if read, err = s.tasks.Linking(r.Context(), c.org, viewer, target, after, p.Size+1); err != nil {
			return out, err
		}
		// A list by link is in the order of the latest move alone.
		read, out.NextPageToken = cutTasks(read, p.Size, func(t task.State) task.Place {
			return task.Place{At: t.MovedAt, ID: t.ID}
		})
	}
	read, err := asGiven(s, r, read, taskIsMarked)
	if err != nil {
		return out, err
	}
	out.Tasks, err = s.tasksAsAPI(r, c, read)
	return out, err
}

func taskIsMarked(t task.State) bool { return t.Outside }

// ListBotTasks implements apigen.ServerInterface.
func (s *Server) ListBotTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, params apigen.ListBotTasksParams) {
	out, err := s.botTasks(r, orgSlug, slug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) botTasks(r *http.Request, orgSlug apigen.Org, slug apigen.BotSlug, params apigen.ListBotTasksParams) (apigen.TaskList, error) {
	var out apigen.TaskList
	who, err := s.inboxBot(r, orgSlug, slug, org.ActionTaskRead)
	if err != nil {
		return out, err
	}
	// The bot's own request is held to its token by inboxBot. Its
	// owner's session is asked of the policy service as the bot here.
	c := &caller{org: orgGRN(orgSlug), user: who}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil {
		return out, err
	}
	if !may {
		return out, errorx.New(errorx.KindPermissionDenied, "the bot may not read tasks here")
	}
	if s.tasks == nil {
		return out, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	if err := s.tasks.Open(r.Context(), c.org); err != nil {
		return out, err
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, taskPageSize)
	if err != nil {
		return out, err
	}
	l := task.Listing{Who: who.GRN.String(), Done: params.Done != nil && *params.Done, Max: p.Size + 1}
	if l.After, err = taskAfter(params.PageToken); err != nil {
		return out, err
	}
	listed, err := s.tasks.List(r.Context(), c.org, l)
	if err != nil {
		return out, err
	}
	var read []task.State
	read, out.NextPageToken = cutTasks(listed.Tasks, p.Size, func(t task.State) task.Place { return listed.Places[t.ID] })
	counts := taskCounts(listed.Counts)
	out.Counts = &counts
	if read, err = asGiven(s, r, read, taskIsMarked); err != nil {
		return out, err
	}
	out.Tasks, err = s.tasksAsAPI(r, c, read)
	return out, err
}

func taskCounts(c task.Counts) apigen.TaskCounts {
	return apigen.TaskCounts{Yours: c.Yours, Delivered: c.Delivered, Doing: c.Doing, Waiting: c.Waiting, Done: c.Done}
}

// myTask is a task of one organization's part of a list of them all.
type myTask struct {
	place task.Place
	task  apigen.Task
}

type myTaskPart struct {
	tasks  []myTask
	counts task.Counts
}

// ListMyTasks implements apigen.ServerInterface.
func (s *Server) ListMyTasks(w http.ResponseWriter, r *http.Request, params apigen.ListMyTasksParams) {
	out, err := s.myTasks(r, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) myTasks(r *http.Request, params apigen.ListMyTasksParams) (apigen.TaskList, error) {
	var out apigen.TaskList
	who, err := s.inboxPerson(r)
	if err != nil {
		return out, err
	}
	if s.tasks == nil {
		return out, errorx.New(errorx.KindUnavailable, "tasks are not configured")
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, taskPageSize)
	if err != nil {
		return out, err
	}
	l := task.Listing{
		Who: who.GRN.String(), Reader: params.As != nil, Done: params.Done != nil && *params.Done, Max: p.Size + 1,
	}
	if params.As != nil && !params.As.Valid() {
		return out, errorx.New(errorx.KindInvalidArgument, "as is reader")
	}
	if l.Done {
		if params.From != nil {
			l.From = *params.From
		}
		if params.To != nil {
			l.To = *params.To
		}
		if params.From != nil && params.To != nil && l.To.Before(l.From) {
			return out, errorx.New(errorx.KindInvalidArgument, "to is not before from")
		}
	}
	at, err := placesOf(params.PageToken)
	if err != nil {
		return out, err
	}
	// A place that does not read is the token's fault and no
	// organization's.
	for _, c := range at.held {
		if _, err := taskPlaceOf(c); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, who.GRN, params.OnlyOrg, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, params.OnlyOrg != nil, func(r *http.Request, o ownOrg) (myTaskPart, error) {
		from := l
		if c := at.after(o.grn.String()); !c.IsZero() {
			after, err := taskPlaceOf(c)
			if err != nil {
				return myTaskPart{}, err
			}
			from.After = &after
		}
		return s.myTasksIn(r, &caller{org: o.grn, user: who}, from)
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = read.orgs
	var counts task.Counts
	parts := make(map[string][]myTask, len(read.values))
	for of, part := range read.values {
		parts[of] = part.tasks
		counts.Yours += part.counts.Yours
		counts.Delivered += part.counts.Delivered
		counts.Doing += part.counts.Doing
		counts.Waiting += part.counts.Waiting
		counts.Done = min(counts.Done+part.counts.Done, task.MaxDone)
	}
	listed, next := mergeParts(parts, p.Size, at,
		func(a, b myTask) int { return a.place.Compare(b.place) },
		func(t myTask) listfilter.Cursor { return taskPlaceCursor(t.place) })
	out.NextPageToken = next
	total := taskCounts(counts)
	out.Counts = &total
	out.Tasks = make([]apigen.Task, 0, len(listed))
	for _, t := range listed {
		out.Tasks = append(out.Tasks, t.task)
	}
	return out, nil
}

// myTasksIn reads c's part of a list in one organization. One where the
// policy service lets them read no task holds none for them.
func (s *Server) myTasksIn(r *http.Request, c *caller, l task.Listing) (myTaskPart, error) {
	var part myTaskPart
	switch err := s.tasks.Open(r.Context(), c.org); {
	case errorx.IsKind(err, errorx.KindNotFound):
		return part, errTasksNotMoved
	case err != nil:
		return part, err
	}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil || !may {
		return part, err
	}
	listed, err := s.tasks.List(r.Context(), c.org, l)
	if err != nil {
		return part, err
	}
	tasks, err := s.tasksAsAPI(r, c, listed.Tasks)
	if err != nil {
		return part, err
	}
	part.counts = listed.Counts
	for i, t := range listed.Tasks {
		part.tasks = append(part.tasks, myTask{place: listed.Places[t.ID], task: tasks[i]})
	}
	return part, nil
}
