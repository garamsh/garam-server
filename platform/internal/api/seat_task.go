package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// seatTasksAtOnce is how many of a seat's tasks are read at once to be
// moved.
const seatTasksAtOnce = 50

// seatTasksStuck is how long no page of a seat is passed before that is
// somebody's to look at.
const seatTasksStuck = 24 * time.Hour

// seatDeleted is why a task went back.
const seatDeleted = "The seat this task was given to was deleted."

// seatTasks counts, for each seat, the open tasks given to it or to a
// bot that is or was in it.
func (s *Server) seatTasks(ctx context.Context, orgGRN grn.GRN, kept map[grn.GRN]seat.Kept) (map[grn.GRN]int, error) {
	out := map[grn.GRN]int{}
	if s.cowork == nil {
		return out, nil
	}
	of := map[string]grn.GRN{}
	who := []string{}
	for address, k := range kept {
		for _, g := range append([]string{address.String()}, k.Bots...) {
			of[g], who = address, append(who, g)
		}
	}
	tasks, err := s.cowork.GivenTo(ctx, orgGRN, who, "", 0)
	for _, t := range tasks {
		if !t.Sealed {
			out[of[t.Assignee]]++
		}
	}
	return out, err
}

// ListBotSeatTasks lists the open tasks given to a seat or to a bot that
// is or was in it, those the caller may read. The answer tells nothing
// of the others: the token names the last task it holds, and there is
// one only where another they may read follows.
func (s *Server) ListBotSeatTasks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, params apigen.ListBotSeatTasksParams) {
	out, err := s.listSeatTasks(r, orgSlug, slug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listSeatTasks(r *http.Request, orgSlug apigen.Org, slug apigen.SeatSlug, params apigen.ListBotSeatTasksParams) (apigen.BotSeatTaskList, error) {
	var out apigen.BotSeatTaskList
	c, err := s.seatCallAs(r, s.reader, orgSlug, org.ActionBotRead)
	if err != nil {
		return out, err
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.TasksPerPage)
	if err != nil {
		return out, err
	}
	after := document.TaskPlace{Page: p.After.ID}
	if !p.After.IsZero() {
		if after.At, err = p.After.Time(); err != nil {
			return out, err
		}
	}
	address := contact.SeatGRN(c.org, slug)
	if _, err := s.seats.Get(r.Context(), c.org, address); err != nil {
		return out, err
	}
	kept, err := s.seats.Kept(r.Context(), c.org, []grn.GRN{address})
	if err != nil {
		return out, err
	}
	tasks, err := s.openTasksOf(r, taskReader{who: c.user, org: c.org}, append([]string{address.String()}, kept[address].Bots...), after, p.Size+1)
	if err != nil {
		return out, err
	}
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t movedTask) listfilter.Cursor {
		return listfilter.At(t.moved, t.Node.ID)
	})
	pages := make([]document.TaskPage, len(tasks))
	for i, t := range tasks {
		pages[i] = t.TaskPage
	}
	out.Tasks, err = s.tasksToAPI(r, c.user, pages)
	return out, err
}

// movedTask is a task and when it last moved, which is its place in the
// list of a seat.
type movedTask struct {
	document.TaskPage
	moved time.Time
}

// openTasksOf answers up to max of the open tasks given to one of given
// that the reader may read, the latest move first, after the one at
// after. No page is opened before it is known that they may read it, so
// that the time it takes does not tell of the others.
func (s *Server) openTasksOf(r *http.Request, t taskReader, given []string, after document.TaskPlace, max int) ([]movedTask, error) {
	if s.cowork == nil {
		return nil, nil
	}
	named, err := s.cowork.Naming(r.Context(), t.org, given)
	if err != nil {
		return nil, err
	}
	if named, err = s.readable(r, t, named); err != nil {
		return nil, err
	}
	if after.Page != "" {
		named = slices.DeleteFunc(named, func(n document.NamedTask) bool {
			return document.TaskPlace{At: n.MovedAt, Page: n.Page}.Compare(after) <= 0
		})
	}
	moved := make(map[string]time.Time, len(named))
	for _, n := range named {
		moved[n.Page] = n.MovedAt
	}
	var out []movedTask
	for len(named) > 0 && len(out) < max {
		n := min(len(named), max-len(out))
		tasks, err := s.openable(r, t, named[:n])
		if err != nil {
			return nil, err
		}
		for _, p := range tasks {
			// A task names more than whom it is given to.
			if slices.Contains(given, p.Task.Assignee) {
				out = append(out, movedTask{TaskPage: p, moved: moved[p.Node.ID]})
			}
		}
		named = named[n:]
	}
	return out, nil
}

// openable is openTasks of the open ones, without a page that does not
// open.
func (s *Server) openable(r *http.Request, t taskReader, named []document.NamedTask) ([]document.TaskPage, error) {
	tasks, err := s.openTasks(r, t, named, false)
	if !errorx.IsKind(err, errorx.KindDataLoss) {
		return tasks, err
	}
	if len(named) == 1 {
		slog.ErrorContext(r.Context(), "a task of a seat is not listed", slog.String("node", named[0].Page), slog.String("error", err.Error()))
		return nil, nil
	}
	half := len(named) / 2
	first, err := s.openable(r, t, named[:half])
	if err != nil {
		return nil, err
	}
	rest, err := s.openable(r, t, named[half:])
	return append(first, rest...), err
}

// MoveSeatTasks gives, every every until ctx ends, the open tasks of a
// seat to the bot that came to it, and those of a deleted seat back to
// who gave them (ADR-0393 decisions 8 and 9). Each is a move of the
// administrator who confirmed the bot or deleted the seat.
func (s *Server) MoveSeatTasks(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.moveSeatTasks(ctx)
		}
	}
}

func (s *Server) moveSeatTasks(ctx context.Context) {
	if s.cowork == nil {
		return
	}
	for ctx.Err() == nil {
		due, err := s.seats.TakeTasks(ctx)
		if err != nil {
			slog.WarnContext(ctx, "the tasks of seats were not read", slog.String("error", err.Error()))
			return
		}
		if due == nil {
			return
		}
		if err := s.moveTasksOf(ctx, due); err != nil && ctx.Err() == nil {
			// What stops every page, such as a policy service that is
			// restarting, passes by itself. One that goes on does not.
			level := slog.LevelInfo
			if time.Since(due.PassedAt) > seatTasksStuck {
				level = slog.LevelWarn
			}
			slog.Log(ctx, level, "the tasks of a seat are not all moved yet", slog.Time("since", due.PassedAt),
				slog.String("seat", due.Seat.String()), slog.String("error", err.Error()))
		}
	}
}

// moveTasksOf moves what is due of one seat, pages at a time. What an
// answer that nothing can be asked or written now stops is due again. A
// page that fails by itself is left for later, and the rest go on.
func (s *Server) moveTasksOf(ctx context.Context, due *seat.Tasks) error {
	if !due.To.IsZero() {
		// Whether the bot reaches a page is asked once the policy service
		// has it and the roles it was given.
		if err := s.awaitMarks(ctx, due.Organization.String(), botMarks(due.To)...); err != nil {
			return err
		}
		if err := s.tellRolesOf(ctx, due.To); err != nil {
			return err
		}
	}
	for {
		pages, last, err := s.nextSeatTasks(ctx, due)
		if err != nil {
			return err
		}
		plans, err := s.planSeatTasks(ctx, due, pages)
		if err != nil {
			return err
		}
		for _, page := range pages {
			past, err := s.moveSeatTask(ctx, due, page, plans[page])
			if err == nil {
				err = s.seats.TaskPast(ctx, due, past)
			}
			if errors.Is(err, seat.ErrChanged) {
				return nil
			}
			if err != nil {
				return err
			}
		}
		if last {
			return s.seats.TasksMoved(ctx, due)
		}
	}
}

// nextSeatTasks answers the pages that are next, and whether they are
// the last.
func (s *Server) nextSeatTasks(ctx context.Context, due *seat.Tasks) (pages []string, last bool, err error) {
	if due.Walked {
		n := min(len(due.Again), seatTasksAtOnce)
		pages, due.Again = due.Again[:n], due.Again[n:]
		return pages, len(due.Again) == 0, nil
	}
	tasks, err := s.cowork.GivenTo(ctx, due.Organization, due.Of, due.After, seatTasksAtOnce)
	for _, t := range tasks {
		pages = append(pages, t.Page)
	}
	return pages, len(tasks) < seatTasksAtOnce, err
}

// seatPlan is what was asked of the task of one page before it is moved.
type seatPlan struct {
	task document.TaskPage
	// to is who it goes to, and none says that they are not here.
	to   string
	none bool
	// given is with whom the page is shared for it, and refused says that
	// it may not be.
	given   document.Given
	refused bool
	// left is who gave a task that is with nobody since a process that
	// stopped took it from the deleted seat.
	left grn.GRN
	// err is why this page could not be planned.
	err error
}

// planSeatTasks asks, for the pages together, what moveSeatTask needs to
// know of each. A page that is no open task of due's has no plan. One
// that cannot be read keeps nothing of the others back.
func (s *Server) planSeatTasks(ctx context.Context, due *seat.Tasks, pages []string) (map[string]*seatPlan, error) {
	plans, err := s.askOfSeatTasks(ctx, due, pages)
	if err == nil || stopsAll(ctx, err) {
		return plans, err
	}
	if len(pages) == 1 {
		return map[string]*seatPlan{pages[0]: {err: err}}, nil
	}
	plans = map[string]*seatPlan{}
	for _, page := range pages {
		one, err := s.planSeatTasks(ctx, due, []string{page})
		if err != nil {
			return nil, err
		}
		maps.Copy(plans, one)
	}
	return plans, nil
}

func (s *Server) askOfSeatTasks(ctx context.Context, due *seat.Tasks, pages []string) (map[string]*seatPlan, error) {
	plans := map[string]*seatPlan{}
	if len(pages) == 0 {
		return plans, nil
	}
	tasks, err := s.cowork.Tasks(ctx, due.Organization, due.Seat.String(), pages)
	if err != nil {
		return nil, err
	}
	// Who the pages reach is read before anybody is asked about, and the
	// store holds to it.
	reaches, err := s.cowork.Reaches(ctx, due.Organization, pages)
	if err != nil {
		return nil, err
	}
	type answer struct {
		plan  *seatPlan
		who   []grn.GRN
		first int
	}
	var asked []policydecision.Question
	var answers []answer
	parties := map[string]document.Party{}
	for _, t := range tasks {
		if t.Task.Status == cowork.StatusDone || !slices.Contains(due.Of, t.Task.Assignee) {
			continue
		}
		p := &seatPlan{task: t, to: due.To.String()}
		if due.To.IsZero() {
			p.to = giverOf(t.Task, t.Node)
		}
		plans[t.Node.ID] = p
		party, known := parties[p.to]
		if !known {
			if party, _, err = s.cowork.Party(ctx, due.Organization, p.to); err != nil {
				return nil, err
			}
			parties[p.to] = party
		}
		if p.none = party.ID.IsZero(); p.none || due.By.IsZero() {
			p.refused = true
			continue
		}
		p.given.Reach = reaches[t.Node.ID]
		a := answer{plan: p, who: []grn.GRN{party.ID}, first: len(asked)}
		if !party.Owner.IsZero() {
			a.who = append(a.who, party.Owner)
		}
		// Whoever moves it is asked for as any caller is: that they may
		// write the page, and share it.
		doc := docOf(due.Organization, t.Node.ID)
		asked = append(asked, questionsOn(&caller{user: &user.User{GRN: due.By}}, doc, []string{org.ActionDocumentWrite, org.ActionDocumentManage})...)
		for _, who := range a.who {
			asked = append(asked, policydecision.Question{Subject: who, Action: org.ActionDocumentWrite, Resource: doc})
		}
		answers = append(answers, a)
	}
	for _, page := range pages {
		giver := due.Leaving[page]
		if giver.IsZero() || plans[page] != nil {
			continue
		}
		n, err := s.cowork.Node(ctx, due.Organization, page)
		if errors.Is(err, document.ErrUnknownNode) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n.TrashedAt == nil && n.Assignee() == "" {
			plans[page] = &seatPlan{left: giver}
		}
	}
	if len(asked) == 0 {
		return plans, nil
	}
	for i := range asked {
		asked[i].Probe = true
	}
	decisions, err := s.together(ctx, asked)
	if err != nil {
		return nil, err
	}
	for _, a := range answers {
		writes, manages := decisions[a.first].Allowed, decisions[a.first+1].Allowed
		for i, who := range a.who {
			if !decisions[a.first+2+i].Allowed {
				a.plan.given.Shares = append(a.plan.given.Shares,
					document.ShareDraft{Recipient: who.String(), Role: document.RoleEdit, PageOnly: true})
			}
		}
		// Whoever deletes a seat may give its tasks back, so whether they
		// write the page is not asked of them.
		a.plan.refused = len(a.plan.given.Shares) > 0 && !manages || !due.To.IsZero() && !writes
	}
	return plans, nil
}

// stopped is an error that stops every page of a seat, not the one that
// met it.
type stopped struct{ error }

func (e stopped) Unwrap() error { return e.error }

// moveSeatTask moves the task of one page as p has it, planning anew
// where the page changed since, and answers what became of it. An error
// is one that stops every page.
func (s *Server) moveSeatTask(ctx context.Context, due *seat.Tasks, page string, p *seatPlan) (seat.Past, error) {
	past := seat.Past{Page: page}
	for try := 1; p != nil; try++ {
		var err error
		past.Giver, err = s.carrySeatTask(ctx, due, p)
		if err != nil && stopsAll(ctx, err) {
			return past, err
		}
		switch ends := endOf(err); {
		case ends == taskPassed:
			return past, nil
		case ends == taskAnew && try < grantTries:
			plans, err := s.planSeatTasks(ctx, due, []string{page})
			if err != nil {
				return past, err
			}
			p = plans[page]
			continue
		}
		slog.WarnContext(ctx, "a task of a seat could not be moved", slog.String("seat", due.Seat.String()),
			slog.String("page", page), slog.Bool("last", due.Last), slog.String("error", err.Error()))
		if !due.Last {
			return seat.Past{Page: page, Again: true}, nil
		}
		return s.giveUpSeatTask(ctx, due, page, p)
	}
	return seat.Past{Page: page}, nil
}

// giveUpSeatTask ends a page that failed at every look as one that may
// not go where it was to: its task is with nobody where the seat is gone
// and the page takes that, and who gave it is told, or who made the page
// where the task does not open.
func (s *Server) giveUpSeatTask(ctx context.Context, due *seat.Tasks, page string, p *seatPlan) (seat.Past, error) {
	past := seat.Past{Page: page}
	if p.err == nil && !p.refused {
		p.refused = true
		giver, err := s.carrySeatTask(ctx, due, p)
		if err == nil {
			past.Giver = giver
			return past, nil
		}
		if stopsAll(ctx, err) {
			return past, err
		}
	}
	giver := ""
	if p.err == nil {
		giver = giverOf(p.task.Task, p.task.Node)
	} else {
		authors, err := s.cowork.Authors(ctx, due.Organization, []string{page})
		if err != nil {
			return past, err
		}
		giver = authors[page]
	}
	if giver == "" {
		return past, nil
	}
	var err error
	if past.Giver, err = grn.Parse(giver); err != nil {
		slog.ErrorContext(ctx, "nobody is told of a task of a seat", slog.String("page", page), slog.String("error", err.Error()))
	}
	return past, nil
}

// carrySeatTask makes the move of p, or leaves the task where it is, or
// with nobody where its seat is gone, and answers whom to tell then.
func (s *Server) carrySeatTask(ctx context.Context, due *seat.Tasks, p *seatPlan) (tell grn.GRN, err error) {
	// It is garam that moves the task, and no words of anybody are written.
	ctx = outside.Passing(ctx)
	if p.err != nil || !p.left.IsZero() {
		return p.left, p.err
	}
	by, n := due.By.String(), p.task.Node
	if !p.refused && len(p.given.Shares) > 0 {
		// The plan is of up to 50 pages, and the right to share may be gone
		// since.
		doc := docOf(due.Organization, n.ID)
		may, err := s.allowsAll(ctx, questionsOn(&caller{user: &user.User{GRN: due.By}}, doc, []string{org.ActionDocumentManage}))
		if err != nil {
			return grn.GRN{}, err
		}
		p.refused = !may
	}
	if !p.refused {
		step := document.TaskStep{Move: cowork.MoveAssign, Over: p.task.Last.ID, From: due.Of, To: p.to, Given: p.given}
		if due.To.IsZero() {
			step.Note = seatDeleted
		}
		if err := s.cowork.MoveTask(ctx, due.Organization, by, n.ID, step); endOf(err) != taskRefused {
			return grn.GRN{}, err
		}
	}
	giver, err := grn.Parse(giverOf(p.task.Task, n))
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "stored task", errorx.KindInternal)
	}
	if !due.To.IsZero() {
		return giver, nil
	}
	if !p.none {
		if err := s.seats.TaskLeaving(ctx, due, n.ID, giver); err != nil {
			return grn.GRN{}, stopped{err}
		}
	}
	nobody := map[string]json.RawMessage{string(cowork.PropertyAssignee): json.RawMessage("null")}
	if _, err := s.cowork.AssignPage(ctx, due.Organization, by, n.ID, n.Version, nobody, document.Given{}); err != nil || p.none {
		return grn.GRN{}, err
	}
	return giver, nil
}

// taskEnd is what an answer to the move of a seat's task makes of it.
type taskEnd int

const (
	// taskLater is every answer that taskEnds does not name: the page is
	// looked at later, seat.MaxTaskLooks times in all.
	taskLater taskEnd = iota
	// taskPassed is a task that moved, or is there to be moved no more.
	taskPassed
	// taskAnew is a page that changed since it was planned.
	taskAnew
	// taskRefused is a task that may not go there.
	taskRefused
)

// taskEnds are the answers that more than looking later follows from. A
// limit, such as document.ErrFull and document.ErrShares, and a page that
// takes no write yet, such as document.ErrRoom, are for later.
var taskEnds = []struct {
	err  error
	ends taskEnd
}{
	{document.ErrUnknownNode, taskPassed},
	{document.ErrTrashed, taskPassed},
	{document.ErrTaskMoved, taskAnew},
	{document.ErrConflict, taskAnew},
	{document.ErrGrant, taskAnew},
	{document.ErrTaskOrg, taskRefused},
	{document.ErrTaskUnshared, taskRefused},
	{document.ErrRecipient, taskRefused},
	{document.ErrNotShareable, taskRefused},
	{document.ErrOutsideList(nil), taskRefused},
}

func endOf(err error) taskEnd {
	if err == nil {
		return taskPassed
	}
	code, _, _ := errorx.CodeOf(err)
	for _, e := range taskEnds {
		if of, _, _ := errorx.CodeOf(e.err); code == of {
			return e.ends
		}
	}
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		return taskRefused
	}
	return taskLater
}

// stopsAll says whether err is of no one page: the server is stopping,
// the database or the policy service does not answer, or the tasks are
// another process's.
func stopsAll(ctx context.Context, err error) bool {
	var all stopped
	return ctx.Err() != nil || errors.As(err, &all) || errorx.IsKind(err, errorx.KindUnavailable)
}

// giverOf is who gave the task of n first. One from before that was kept
// was given by who made its page.
func giverOf(t cowork.Task, n document.Node) string { return cmp.Or(t.RequestedBy, n.Author) }
