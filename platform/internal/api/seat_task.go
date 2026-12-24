package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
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
		out[of[t.Assignee]]++
	}
	return out, err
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
			if err != nil {
				return err
			}
			if err := s.seats.TaskPast(ctx, due, past); errors.Is(err, seat.ErrChanged) {
				return nil
			} else if err != nil {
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

// moveSeatTask moves the task of one page as p has it, planning anew
// where the page changed since, and answers what became of it. An error
// is one that stops every page.
func (s *Server) moveSeatTask(ctx context.Context, due *seat.Tasks, page string, p *seatPlan) (seat.Past, error) {
	past := seat.Past{Page: page}
	var err error
	for try := 0; p != nil; try++ {
		if err = p.err; err == nil {
			past.Giver, err = s.carrySeatTask(ctx, due, p)
		}
		changed := errors.Is(err, document.ErrTaskMoved) || errors.Is(err, document.ErrConflict) || errors.Is(err, document.ErrGrant)
		if !changed || try == grantTries-1 {
			break
		}
		plans, planning := s.planSeatTasks(ctx, due, []string{page})
		if planning != nil {
			return past, planning
		}
		p, err = plans[page], nil
	}
	switch {
	case err == nil || errors.Is(err, document.ErrUnknownNode):
		return past, nil
	case stopsAll(ctx, err):
		return past, err
	}
	slog.WarnContext(ctx, "a task of a seat is left for later", slog.String("seat", due.Seat.String()),
		slog.String("page", page), slog.String("error", err.Error()))
	return seat.Past{Page: page, Again: true}, nil
}

// carrySeatTask makes the move of p, or leaves the task where it is, or
// with nobody where its seat is gone, and answers whom to tell then.
func (s *Server) carrySeatTask(ctx context.Context, due *seat.Tasks, p *seatPlan) (tell grn.GRN, err error) {
	by, n := due.By.String(), p.task.Node
	if !p.refused {
		step := document.TaskStep{Move: cowork.MoveAssign, Over: p.task.Last.ID, To: p.to, Given: p.given}
		if due.To.IsZero() {
			step.Note = seatDeleted
		}
		if err := s.cowork.MoveTask(ctx, due.Organization, by, n.ID, step); !refuses(err) {
			return grn.GRN{}, err
		}
	}
	if due.To.IsZero() {
		nobody := map[string]json.RawMessage{string(cowork.PropertyAssignee): json.RawMessage("null")}
		if _, err := s.cowork.AssignPage(ctx, due.Organization, by, n.ID, n.Version, nobody, document.Given{}); err != nil || p.none {
			return grn.GRN{}, err
		}
	}
	giver, err := grn.Parse(giverOf(p.task.Task, n))
	return giver, errorx.Wrap(err, "stored task", errorx.KindInternal)
}

// refuses says whether err is an answer that the task may not go there,
// rather than that it could not be written now.
func refuses(err error) bool {
	return errors.Is(err, document.ErrTaskOrg) || errors.Is(err, document.ErrTaskUnshared) || errorx.IsKind(err, errorx.KindPermissionDenied)
}

// stopsAll says whether err is of no one page: the server is stopping,
// or the database or the policy service does not answer.
func stopsAll(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errorx.IsKind(err, errorx.KindUnavailable)
}

// giverOf is who gave the task of n first. One from before that was kept
// was given by who made its page.
func giverOf(t cowork.Task, n document.Node) string { return cmp.Or(t.RequestedBy, n.Author) }
