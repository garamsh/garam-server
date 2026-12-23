package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// seatTasksAtOnce is how many of a seat's tasks are read at once to be
// moved.
const seatTasksAtOnce = 50

// What is written of a task that was not moved as it should have been.
// The page is named by its ID, as its reader may not read it any more
// (ADR-0379).
const (
	taskStayed = "The task on Cowork page %s stays with this seat. A bot came to the seat, but whoever confirmed it " +
		"may not share that page with it. Share the page with the bot, or give the task to somebody else."
	taskLeft = "The task on Cowork page %s is with nobody now. The seat it was given to was deleted, and whoever " +
		"deleted it may not share that page with you."
	seatDeleted = "The seat this task was given to was deleted."
)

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
		out[of[t.Assignee]]++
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
	c, err := s.seatCallAs(r, orgSlug, org.ActionBotRead)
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
	tasks, err := s.openTasksOf(r, taskReader{who: c.user, org: c.org}, append([]string{address.String()}, kept[address].Bots...))
	if err != nil {
		return out, err
	}
	if !p.After.IsZero() {
		tasks = slices.DeleteFunc(tasks, func(t document.TaskPage) bool { return seatPlace(t).Compare(after) <= 0 })
	}
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t document.TaskPage) listfilter.Cursor {
		return listfilter.At(t.Last.At, t.Node.ID)
	})
	out.Tasks, err = s.tasksToAPI(r, c.user, tasks)
	return out, err
}

// openTasksOf answers the open tasks given to one of given that the
// reader may read, the latest move first.
func (s *Server) openTasksOf(r *http.Request, t taskReader, given []string) ([]document.TaskPage, error) {
	if s.cowork == nil {
		return nil, nil
	}
	found, err := s.cowork.GivenTo(r.Context(), t.org, given, "", 0)
	if err != nil {
		return nil, err
	}
	named := make([]document.NamedTask, len(found))
	for i, g := range found {
		named[i] = document.NamedTask{Org: t.org, Page: g.Page}
	}
	if named, err = s.readable(r, t, named); err != nil {
		return nil, err
	}
	tasks, err := s.openTasks(r, t, named, false)
	if err != nil {
		return nil, err
	}
	// One may have been given to somebody else since it was found.
	tasks = slices.DeleteFunc(tasks, func(p document.TaskPage) bool { return !slices.Contains(given, p.Node.Assignee()) })
	slices.SortFunc(tasks, func(a, b document.TaskPage) int { return seatPlace(a).Compare(seatPlace(b)) })
	return tasks, nil
}

// seatPlace is where a task stands in the list of a seat, which has no
// stages.
func seatPlace(p document.TaskPage) document.TaskPlace {
	return document.TaskPlace{At: p.Last.At, Page: p.Node.ID}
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
			slog.WarnContext(ctx, "the tasks of a seat are not all moved yet",
				slog.String("seat", due.Seat.String()), slog.String("error", err.Error()))
		}
	}
}

// moveTasksOf moves what is due of one seat, a page at a time. What an
// error stops is due again.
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
		tasks, err := s.cowork.GivenTo(ctx, due.Organization, due.Of, due.After, seatTasksAtOnce)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			notice, err := s.moveSeatTask(ctx, due, t.Page)
			if err != nil {
				return err
			}
			if err := s.seats.TaskPast(ctx, due, t.Page, notice); errors.Is(err, seat.ErrChanged) {
				return nil
			} else if err != nil {
				return err
			}
		}
		if len(tasks) < seatTasksAtOnce {
			return s.seats.TasksMoved(ctx, due)
		}
	}
}

// moveSeatTask moves the task of one page, and answers whom to tell
// where it could not go to who it should.
func (s *Server) moveSeatTask(ctx context.Context, due *seat.Tasks, page string) (notice *seat.Notice, err error) {
	move := s.giveSeatTask
	if due.To.IsZero() {
		move = s.returnSeatTask
	}
	for range grantTries {
		// The last move is read before the page, so that the task is still
		// whose the page says where nobody moved it since.
		var moves []document.Moved
		if moves, err = s.cowork.Moves(ctx, due.Organization, page, "", 1); err == nil {
			var n document.Node
			if n, err = s.cowork.Node(ctx, due.Organization, page); err == nil {
				t := document.TaskOf(n)
				if len(moves) == 0 || n.TrashedAt != nil || t.Status == cowork.StatusDone || !slices.Contains(due.Of, t.Assignee) {
					return nil, nil
				}
				notice, err = move(ctx, due, n, moves[0].ID)
			}
		}
		if errors.Is(err, document.ErrUnknownNode) {
			return nil, nil
		}
		if !errors.Is(err, document.ErrTaskMoved) && !errors.Is(err, document.ErrConflict) && !errors.Is(err, document.ErrGrant) {
			break
		}
	}
	return notice, err
}

// giveSeatTask gives the task of n to the bot that came, as the person
// who confirmed it would.
func (s *Server) giveSeatTask(ctx context.Context, due *seat.Tasks, n document.Node, last string) (*seat.Notice, error) {
	var err error = document.ErrTaskUnshared
	if !due.By.IsZero() {
		c := &caller{org: due.Organization, user: &user.User{GRN: due.By}}
		asked := questionsOn(c, docOf(c.org, n.ID), []string{org.ActionDocumentWrite})
		asked[0].Probe = true
		may, asking := s.allowsAll(ctx, asked)
		if asking != nil {
			return nil, asking
		}
		if may {
			err = s.assignSeatTask(ctx, c, n.ID, document.TaskStep{Move: cowork.MoveAssign, Over: last, To: due.To.String()})
		}
	}
	if refuses(err) {
		return noticeOf(document.TaskOf(n), n, taskStayed)
	}
	return nil, err
}

// returnSeatTask gives the task of n back to who gave it, or leaves it
// with nobody where they are gone or it may not be shared with them.
// Whoever deletes a seat may give its tasks back, so whether they write
// the page is not asked.
func (s *Server) returnSeatTask(ctx context.Context, due *seat.Tasks, n document.Node, last string) (*seat.Notice, error) {
	giver := giverOf(document.TaskOf(n), n)
	_, here, err := s.cowork.Party(ctx, due.Organization, giver)
	if err != nil {
		return nil, err
	}
	if here {
		c := &caller{org: due.Organization, user: &user.User{GRN: due.By}}
		err := s.assignSeatTask(ctx, c, n.ID, document.TaskStep{Move: cowork.MoveAssign, Over: last, To: giver, Note: seatDeleted})
		if !refuses(err) {
			return nil, err
		}
	}
	nobody := map[string]json.RawMessage{string(cowork.PropertyAssignee): json.RawMessage("null")}
	if _, err := s.cowork.AssignPage(ctx, due.Organization, due.By.String(), n.ID, n.Version, nobody, document.Given{}); err != nil || !here {
		return nil, err
	}
	return noticeOf(document.TaskOf(n), n, taskLeft)
}

// assignSeatTask is the move assign of c, with the page shared as it is
// for any task that is given.
func (s *Server) assignSeatTask(ctx context.Context, c *caller, page string, step document.TaskStep) error {
	given, err := s.givenTo(ctx, c, page, step.To, document.RoleEdit)
	if err != nil {
		return err
	}
	step.Given = given
	return s.cowork.MoveTask(ctx, c.org, c.user.GRN.String(), page, step)
}

// refuses says whether err is an answer that the task may not go there,
// rather than that it could not be asked or written now.
func refuses(err error) bool {
	if err == nil || errors.Is(err, document.ErrConflict) || errors.Is(err, document.ErrTaskMoved) || errors.Is(err, document.ErrUnknownNode) {
		return false
	}
	switch errorx.KindOf(err) {
	case errorx.KindPermissionDenied, errorx.KindInvalidArgument, errorx.KindResourceExhausted, errorx.KindFailedPrecondition, errorx.KindNotFound:
		return true
	}
	return false
}

// giverOf is who gave the task of n first. One from before that was kept
// was given by who made its page.
func giverOf(t cowork.Task, n document.Node) string { return cmp.Or(t.RequestedBy, n.Author) }

func noticeOf(t cowork.Task, n document.Node, says string) (*seat.Notice, error) {
	to, err := grn.Parse(giverOf(t, n))
	if err != nil {
		return nil, errorx.Wrap(err, "stored task", errorx.KindInternal)
	}
	return &seat.Notice{To: to, Body: fmt.Sprintf(says, n.ID)}, nil
}
