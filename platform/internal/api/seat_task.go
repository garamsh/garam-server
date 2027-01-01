package api

// The tasks of a seat go to whoever is in it (ADR-0467 decision 11).

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// seatTasksAtOnce is how many of a seat's tasks are moved at once.
const seatTasksAtOnce = 50

// seatTasksStuck is how long no task of a seat is passed before that is
// somebody's to look at.
const seatTasksStuck = 24 * time.Hour

// seatDeleted is why a task went back.
const seatDeleted = "The seat this task was given to was deleted."

// hasTasks reports whether of keeps tasks. The seats of one that does not
// have none.
func (s *Server) hasTasks(ctx context.Context, of grn.GRN) (bool, error) {
	if s.tasks == nil {
		return false, nil
	}
	err := s.tasks.Open(ctx, of)
	if errors.Is(err, task.ErrNotFound) || errors.Is(err, task.ErrMoving) {
		return false, nil
	}
	return err == nil, err
}

// seatTasks counts, for each seat, the open tasks given to it or to a
// bot that is or was in it.
func (s *Server) seatTasks(ctx context.Context, orgGRN grn.GRN, kept map[grn.GRN]seat.Kept) (map[grn.GRN]int, error) {
	out := map[grn.GRN]int{}
	has, err := s.hasTasks(ctx, orgGRN)
	if err != nil || !has {
		return out, err
	}
	of := map[string]grn.GRN{}
	who := []string{}
	for address, k := range kept {
		for _, g := range append([]string{address.String()}, k.Bots...) {
			of[g], who = address, append(who, g)
		}
	}
	seated, err := s.tasks.Seated(ctx, orgGRN, who)
	for _, t := range seated {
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
	out := apigen.BotSeatTaskList{Tasks: []apigen.CoworkTask{}}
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
	given := append([]string{address.String()}, kept[address].Bots...)
	has, err := s.hasTasks(r.Context(), c.org)
	if err != nil || !has {
		return out, err
	}
	may, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionTaskRead)
	if err != nil || !may {
		return out, err
	}
	tasks, err := s.seatedFor(r.Context(), c, given, after, p.Size+1)
	if err != nil {
		return out, err
	}
	tasks, out.NextPageToken = listfilter.Cut(tasks, p, func(t task.State) listfilter.Cursor {
		return listfilter.At(t.MovedAt, t.ID)
	})
	viewed, err := s.tasksAsAPI(r, c, tasks)
	if err != nil {
		return out, err
	}
	for _, t := range viewed {
		as, err := asPageTask(t)
		if err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, as)
	}
	return out, nil
}

// seatedFor answers the first n tasks after the place after that the
// caller is in and are assigned to one of given. It opens them n at a
// time, and none of another's.
func (s *Server) seatedFor(
	ctx context.Context, c *caller, given []string, after document.TaskPlace, n int,
) ([]task.State, error) {
	var out []task.State
	var from *task.Place
	if after.Page != "" {
		from = &task.Place{At: after.At, ID: after.Page}
	}
	for {
		seated, err := s.tasks.SeatedFor(ctx, c.org, c.user.GRN.String(), given, from, n)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(seated))
		for i, t := range seated {
			ids[i] = t.ID
		}
		tasks, err := s.tasks.Those(ctx, c.org, c.user.GRN.String(), ids)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			if slices.Contains(given, t.Head.Assignee) && len(out) < n {
				out = append(out, t)
			}
		}
		if len(out) == n || len(seated) < n {
			return out, nil
		}
		last := seated[len(seated)-1]
		from = &task.Place{At: last.MovedAt, ID: last.ID}
	}
}

// asPageTask is t in the words of this list, whose fields a task shares
// but for its ID and its due date.
func asPageTask(t apigen.Task) (apigen.CoworkTask, error) {
	var out apigen.CoworkTask
	due := t.Due
	t.Due = nil
	raw, err := json.Marshal(t)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return out, errorx.Wrap(err, "answer a task", errorx.KindInternal)
	}
	out.Page = t.Id
	// A move with nobody's ID is garam's, and this list's form requires who.
	if t.Last.Id != "" && t.Last.By == nil {
		out.Last.By.Name = "garam"
	}
	if due != nil {
		out.Due = &apigen.CoworkDateValue{Start: *due}
	}
	return out, nil
}

// MoveSeatTasks gives, every every until ctx ends, the open tasks of a
// seat to the bot that came to it, and those of a deleted seat back to
// who asked for them (ADR-0393 decisions 8 and 9). Each is a move of the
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
			// What stops every task, such as a database that is restarting,
			// passes by itself. One that goes on does not.
			level := slog.LevelInfo
			if time.Since(due.PassedAt) > seatTasksStuck {
				level = slog.LevelWarn
			}
			slog.Log(ctx, level, "the tasks of a seat are not all moved yet", slog.Time("since", due.PassedAt),
				slog.String("seat", due.Seat.String()), slog.String("error", err.Error()))
		}
	}
}

// moveTasksOf moves what is due of one seat, some tasks at a time. What
// an answer that nothing can be written now stops is due again. A task
// that fails by itself is left for later, and the rest go on.
func (s *Server) moveTasksOf(ctx context.Context, due *seat.Tasks) error {
	has, err := s.hasTasks(ctx, due.Organization)
	if err != nil {
		return err
	}
	if !has {
		return s.seats.TasksMoved(ctx, due)
	}
	for {
		ids, last, err := s.nextSeatTasks(ctx, due)
		if err != nil {
			return err
		}
		for _, id := range ids {
			past, err := s.moveSeatTask(ctx, due, id)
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

// nextSeatTasks answers the tasks that are next, and whether they are the
// last.
func (s *Server) nextSeatTasks(ctx context.Context, due *seat.Tasks) (ids []string, last bool, err error) {
	if due.Walked {
		n := min(len(due.Again), seatTasksAtOnce)
		ids, due.Again = due.Again[:n], due.Again[n:]
		return ids, len(due.Again) == 0, nil
	}
	seated, err := s.tasks.Seated(ctx, due.Organization, due.Of)
	for _, t := range seated {
		if t.ID > due.After && len(ids) < seatTasksAtOnce {
			ids = append(ids, t.ID)
		}
	}
	return ids, len(ids) < seatTasksAtOnce, err
}

// moveSeatTask moves one task and answers what became of it. An error is
// one that stops every task.
func (s *Server) moveSeatTask(ctx context.Context, due *seat.Tasks, id string) (seat.Past, error) {
	r := task.Reseat{From: due.Of}
	if !due.By.IsZero() {
		r.By = due.By.String()
	}
	if due.To.IsZero() {
		r.Note = seatDeleted
	} else {
		r.To = due.To.String()
	}
	past := seat.Past{Page: id}
	log := slog.With(slog.String("seat", due.Seat.String()), slog.String("task", id))
	// It is garam that moves the task, and no words of anybody are written.
	stayed, err := s.tasks.Reseat(outside.Passing(ctx), due.Organization, id, r)
	switch {
	case err != nil && (ctx.Err() != nil || errorx.IsKind(err, errorx.KindUnavailable)):
		return past, err
	case err != nil:
		log.WarnContext(ctx, "a task of a seat could not be moved", slog.Bool("last", due.Last),
			slog.String("error", err.Error()))
		if !due.Last {
			past.Again = true
			return past, nil
		}
		// Who answers for one that cannot be read at all is not known.
		if stayed, err = s.tasks.Answering(ctx, due.Organization, id); err != nil {
			stayed = due.Organization.String()
		}
	case stayed != "":
		log.WarnContext(ctx, "a task of a seat stays with it")
	}
	if stayed != "" {
		if past.Giver, err = grn.Parse(stayed); err != nil {
			return past, errorx.Wrap(err, "stored task", errorx.KindInternal)
		}
	}
	return past, nil
}
