package postgres

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// TaskTaker is the base's, which keeps the tasks as they are moved, each
// call in the transaction of the move.
type TaskTaker interface {
	StartMove(ctx context.Context, t pgx.Tx, org grn.GRN) error
	Import(ctx context.Context, t pgx.Tx, keys seal.PageKeys, org grn.GRN, in task.Incoming) error
	Unopened(ctx context.Context, t pgx.Tx, org grn.GRN, page string) error
	Moved(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error)
	EndMove(ctx context.Context, t pgx.Tx, org grn.GRN) error
	ShutNotices(ctx context.Context, t pgx.Tx, org grn.GRN) error
	ShutOwnNotices(ctx context.Context, t pgx.Tx) (moved bool, err error)
	EndOwnNotices(ctx context.Context, t pgx.Tx) error
	ImportNotices(ctx context.Context, t pgx.Tx, org grn.GRN, in []task.IncomingNotice) error
}

// MoveRules answers the names of the rules of org that keep its tasks
// from being moved, none where they may be.
type MoveRules func(ctx context.Context, org grn.GRN) ([]string, error)

// RuleKeeper is the base's, of the organizations left unmoved for their
// rules.
type RuleKeeper interface {
	TaskTaker
	MoveChecked(ctx context.Context, org grn.GRN) (bool, error)
	NoteForbidden(ctx context.Context, org grn.GRN, rules []string) error
}

// MoveTasksUnlessForbidden is MoveTasks, but for an organization whose
// rules forbid documents on more than a page: no rule of tasks says that
// for them, so it is left as it is until an operator passes it
// (garam-server ADR-0494). It reports whether it was left.
func (s *Store) MoveTasksUnlessForbidden(ctx context.Context, org grn.GRN, to RuleKeeper,
	may document.MayRead, rules MoveRules,
) (bool, error) {
	checked, err := to.MoveChecked(ctx, org)
	if err != nil {
		return false, err
	}
	if !checked {
		found, err := rules(ctx, org)
		if err != nil {
			return false, err
		}
		if err := to.NoteForbidden(ctx, org, found); err != nil {
			return false, err
		}
		if len(found) > 0 {
			return true, nil
		}
	}
	return false, s.MoveTasks(ctx, org, to, may)
}

// EmptyTaker is the base's, which marks an organization that has nothing
// of before to move.
type EmptyTaker interface {
	RuleKeeper
	TaskMoves
}

// SeatWork reports, in the transaction t, whether a seat of org has tasks
// still to be moved.
type SeatWork func(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error)

// errWaits leaves an organization that holds rows of before as it is.
var errWaits = errors.New("the organization holds tasks of before")

// MoveTasksIfNothing marks org moved where it holds nothing of before,
// and leaves it as it is, on the old way, where it holds anything. One
// whose move has begun is taken to its end. It reports whether org waits,
// for what it holds or for its rules.
func (s *Store) MoveTasksIfNothing(ctx context.Context, org grn.GRN, to EmptyTaker, seats SeatWork,
	may document.MayRead, rules MoveRules,
) (bool, error) {
	var moving, moved bool
	if err := s.plain(ctx, "read whether tasks are moved", func(q *queries) (err error) {
		moving, moved, err = to.TasksMoving(ctx, q.t, org)
		return err
	}); err != nil || moved {
		return false, err
	}
	if moving {
		return false, s.MoveTasks(ctx, org, to, may)
	}
	// Read without a lock first, so that an organization that waits has
	// none of its writes held up and no row of it written.
	old, err := s.reads().OldTaskRows(ctx, org.String())
	if err != nil {
		return false, pgxerr.Classify(err, "read what there is to move", nil, nil)
	}
	if old {
		return true, nil
	}
	checked, err := to.MoveChecked(ctx, org)
	if err != nil {
		return false, err
	}
	if !checked {
		found, err := rules(ctx, org)
		if err != nil {
			return false, err
		}
		if err := to.NoteForbidden(ctx, org, found); err != nil {
			return false, err
		}
		if len(found) > 0 {
			return true, nil
		}
	}
	// A page the index has not looked at may be a task. One that does not
	// open stays listed, and the organization waits.
	if err := s.takeInTasksOf(ctx, org); err != nil {
		return false, err
	}
	// Not under the lock of the organization's pages, as where a move
	// begins. Each statement after the locks reads what has been committed
	// by then.
	err = s.plain(ctx, "mark an organization with no tasks", func(q *queries) error {
		if err := to.StartMove(ctx, q.t, org); err != nil {
			return err
		}
		if err := to.ShutNotices(ctx, q.t, org); err != nil {
			return err
		}
		old, err := q.OldTaskRows(ctx, org.String())
		if err != nil {
			return pgxerr.Classify(err, "read what there is to move", nil, nil)
		}
		unread, err := q.UnreadTasksOfOrg(ctx, org.String())
		if err != nil {
			return pgxerr.Classify(err, "read the pages not looked at", nil, nil)
		}
		left, err := seats(ctx, q.t, org)
		if err != nil {
			return err
		}
		if old || left || len(unread) > 0 {
			return errWaits
		}
		return to.EndMove(ctx, q.t, org)
	})
	if errors.Is(err, errWaits) {
		return true, nil
	}
	return false, err
}

func (s *Store) takeInTasksOf(ctx context.Context, org grn.GRN) error {
	unread, err := s.reads().UnreadTasksOfOrg(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the pages not looked at", nil, nil)
	}
	for _, page := range unread {
		if err := s.takeInTask(ctx, org, page); err != nil && !errorx.IsKind(err, errorx.KindDataLoss) {
			return err
		}
	}
	return nil
}

// WaitingTasks reports whether org holds rows of before.
func (s *Store) WaitingTasks(ctx context.Context, org grn.GRN) (bool, error) {
	old, err := s.reads().OldTaskRows(ctx, org.String())
	return old, pgxerr.Classify(err, "read what there is to move", nil, nil)
}

// MoveOwnNoticesIfNone marks the notices of no organization moved where
// there is none.
func (s *Store) MoveOwnNoticesIfNone(ctx context.Context, to TaskTaker) error {
	return s.plain(ctx, "mark the notices of no organization", func(q *queries) error {
		moved, err := to.ShutOwnNotices(ctx, q.t)
		if err != nil || moved {
			return err
		}
		left, err := q.OwnNoticesLeft(ctx)
		if err != nil || left {
			return pgxerr.Classify(err, "read the notices to move", nil, nil)
		}
		return to.EndOwnNotices(ctx, q.t)
	})
}

// HeldTaker is the base's, of the moved tasks nobody may see yet.
type HeldTaker interface {
	HeldTasks(ctx context.Context, t pgx.Tx, org grn.GRN) ([]string, error)
	Reimport(ctx context.Context, t pgx.Tx, keys seal.PageKeys, org grn.GRN, in task.Incoming) error
	DropHeld(ctx context.Context, t pgx.Tx, org grn.GRN, id string) (bool, error)
}

// movedAtOnce is how many pages one transaction of the move copies.
const movedAtOnce = 100

// MoveTasks moves the tasks of org to the base (garam-server ADR-0467
// decisions 17 and 18): each page that is a task gives a task with the
// page's ID, and the pages are not written to. It goes on where it
// stopped and makes nothing twice. A page that does not open gives none
// and is noted. The tasks open with its last transaction.
func (s *Store) MoveTasks(ctx context.Context, org grn.GRN, to TaskTaker, may document.MayRead) error {
	// Each write from here on sees the move. Not under the lock of the
	// organization's pages, which a write that is waited for may want.
	var moved bool
	if err := s.plain(ctx, "start moving tasks", func(q *queries) (err error) {
		if moved, err = to.Moved(ctx, q.t, org); err != nil || moved {
			return err
		}
		return to.StartMove(ctx, q.t, org)
	}); err != nil || moved {
		return err
	}
	// The index of tasks first takes in what it has not looked at.
	if err := s.indexTasksOf(ctx, org, to); err != nil {
		return err
	}
	for after := zeroID; ; {
		var err error
		var more bool
		if after, more, err = s.moveTasksAfter(ctx, org, after, to, may); err != nil || !more {
			if err != nil {
				return err
			}
			break
		}
	}
	return s.moving(ctx, org, "open moved tasks", func(t pgx.Tx, q *queries) error {
		// Another process may have ended it meanwhile, and the notices
		// are copied once.
		if moved, err := to.Moved(ctx, t, org); err != nil || moved {
			return err
		}
		// The last notices are written before the mark, and the next
		// after it, as events.
		if err := to.ShutNotices(ctx, t, org); err != nil {
			return err
		}
		if err := q.moveNotices(ctx, org, to); err != nil {
			return err
		}
		return to.EndMove(ctx, t, org)
	})
}

// moving is a transaction of the move, which holds the organization.
func (s *Store) moving(ctx context.Context, org grn.GRN, what string, fn func(t pgx.Tx, q *queries) error) error {
	return s.plain(ctx, what, func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
		return fn(q.t, q)
	})
}

func (s *Store) indexTasksOf(ctx context.Context, org grn.GRN, to TaskTaker) error {
	unread, err := s.reads().UnreadTasksOfOrg(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the pages not looked at", nil, nil)
	}
	for _, page := range unread {
		err := s.takeInTask(ctx, org, page)
		if errorx.IsKind(err, errorx.KindDataLoss) {
			err = s.unopened(ctx, org, uuidString(page), to, err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) unopened(ctx context.Context, org grn.GRN, page string, to TaskTaker, cause error) error {
	slog.ErrorContext(ctx, "a sealed page gives no task",
		slog.String("node", page), slog.String("error", cause.Error()))
	return s.moving(ctx, org, "note a page that does not open", func(t pgx.Tx, _ *queries) error {
		return to.Unopened(ctx, t, org, page)
	})
}

// moveTasksAfter moves the next pages past after, and reports whether
// there may be more.
func (s *Store) moveTasksAfter(
	ctx context.Context, org grn.GRN, after pgtype.UUID, to TaskTaker, may document.MayRead,
) (pgtype.UUID, bool, error) {
	rows, err := s.reads().MovingTasks(ctx, db.MovingTasksParams{OrgGrn: org.String(), AfterID: after, Max: movedAtOnce})
	if err != nil {
		return after, false, pgxerr.Classify(err, "read the tasks to move", nil, nil)
	}
	answers, err := s.askWhoReads(ctx, org, rows, may)
	if err != nil {
		return after, false, err
	}
	var shut []string
	var why error
	err = s.moving(ctx, org, "move tasks", func(t pgx.Tx, q *queries) error {
		shut = nil
		for _, r := range rows {
			in, ok, err := q.incoming(ctx, org, r)
			if errorx.IsKind(err, errorx.KindDataLoss) {
				shut, why = append(shut, uuidString(r.NodeID)), err
				continue
			}
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if err := q.settle(ctx, r, &in, answers[r.NodeID]); err != nil {
				return err
			}
			if err := to.Import(ctx, t, q.keys.Pages(seal.Tasks), org, in); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return after, false, err
	}
	for _, page := range shut {
		if err := s.unopened(ctx, org, page, to, why); err != nil {
			return after, false, err
		}
	}
	if len(rows) == 0 {
		return after, false, nil
	}
	return rows[len(rows)-1].NodeID, len(rows) == movedAtOnce, nil
}

// taskReaders is the policy service's answer of one page's task.
type taskReaders struct {
	may      map[string]bool
	managers []string
}

// askWhoReads asks who may read the pages of rows, outside the
// transaction that writes, which holds the organization.
func (s *Store) askWhoReads(
	ctx context.Context, org grn.GRN, rows []db.MovingTasksRow, may document.MayRead,
) (map[pgtype.UUID]taskReaders, error) {
	answers := map[pgtype.UUID]taskReaders{}
	for _, r := range rows {
		var names []string
		err := s.plain(ctx, "read a task to move", func(q *queries) error {
			in, ok, err := q.incoming(ctx, org, r)
			if ok {
				names = in.Names()
			}
			return err
		})
		if errorx.IsKind(err, errorx.KindDataLoss) {
			continue // the write notes it
		}
		if err != nil {
			return nil, err
		}
		var a taskReaders
		if a.may, a.managers, err = may(ctx, org, uuidString(r.NodeID), names); err != nil {
			return nil, err
		}
		answers[r.NodeID] = a
	}
	return answers, nil
}

// settle makes in the task as it is kept: held where its page is in the
// trash, and else without who may not read it, with its rows of the
// Inbox.
func (q *queries) settle(ctx context.Context, r db.MovingTasksRow, in *task.Incoming, a taskReaders) error {
	in.Settle(time.Now())
	if r.TrashedAt.Valid {
		in.Held = true
	} else {
		in.Keep(func(who string) bool { return a.may[who] }, a.managers, time.Now())
	}
	came, later, err := q.rowsToMove(ctx, r.NodeID, *in)
	if err != nil {
		return err
	}
	in.Turns(came, later)
	return nil
}

// incoming reads the task of the page r as the base takes it, without
// who is left out and the rows of the Inbox. It is not ok for a page
// that gives no task: one gone, a template and a bot's memory.
func (q *queries) incoming(ctx context.Context, org grn.GRN, r db.MovingTasksRow) (task.Incoming, bool, error) {
	id := uuidString(r.NodeID)
	n, err := lock(ctx, q, org, id, "")
	if errors.Is(err, document.ErrUnknownNode) {
		return task.Incoming{}, false, nil
	}
	if err != nil {
		return task.Incoming{}, false, err
	}
	of := document.TaskOf(n)
	if !of.Is() || n.IsTemplate() {
		return task.Incoming{}, false, nil
	}
	if memory, err := underMemory(ctx, q, org, r.NodeID); err != nil || memory {
		return task.Incoming{}, false, err
	}
	text := document.WithoutQuestions(n.Body)
	if rules.CheckText(text) != nil {
		text = ""
	}
	in := task.Incoming{
		ID: id, MadeAt: n.CreatedAt, MovedAt: r.MovedAt.Time, Text: text,
		Head: task.Head{
			Title: cut(n.Title, rules.MaxTitleRunes), Due: n.Built()[cowork.PropertyDue].String(),
			Origin: n.Built()[cowork.PropertyOrigin].String(),
			Task: rules.Task{
				Status: rules.Status(of.Status), Assignee: of.Assignee, Accountable: of.Accountable, Next: of.Next,
				RequestedBy: of.RequestedBy,
			},
		},
		Links: []task.Link{{Service: orgservice.Cowork, Target: grn.New(org.Identifier, "document", id).String()}},
	}
	if r.DoneAt.Valid {
		in.DoneAt = &r.DoneAt.Time
	}
	if r.Outside.Valid {
		in.Outside = &r.Outside.Bool
	}
	if in.Moves, err = q.movesToMove(ctx, org, r.NodeID); err != nil {
		return task.Incoming{}, false, err
	}
	// One given before moves were kept was given by whoever made the
	// page, under the page's own ID.
	if len(in.Moves) == 0 {
		in.Moves = []task.Moved{moveOf(firstMove(n, of))}
	}
	asked, err := q.questionsOf(ctx, org, []pgtype.UUID{r.NodeID})
	if err != nil {
		return task.Incoming{}, false, err
	}
	for _, a := range asked[id] {
		out := task.Asked{ID: a.ID, By: a.By, At: a.At, Question: rules.Question{Text: a.Question.Text}, WithdrawnAt: a.WithdrawnAt}
		for _, b := range a.Question.Buttons {
			out.Question.Buttons = append(out.Question.Buttons, rules.Button{Label: b.Label, Kind: rules.ButtonKind(b.Kind), Note: b.Note})
		}
		if a.Answer != nil {
			out.Answer = &task.Answered{Button: a.Answer.Button, Words: a.Answer.Words, By: a.Answer.By, At: a.Answer.At}
		}
		in.Questions = append(in.Questions, out)
	}
	if in.Errands, in.Events, err = q.errandsToMove(ctx, org, r.NodeID); err != nil {
		return task.Incoming{}, false, err
	}
	if in.ErrandQuestions, err = q.errandQuestionsToMove(ctx, org, r.NodeID); err != nil {
		return task.Incoming{}, false, err
	}
	return in, true, nil
}

// errandQuestionsToMove answers what the owners of the errands of a
// page's task were asked, the first first.
func (q *queries) errandQuestionsToMove(
	ctx context.Context, org grn.GRN, pid pgtype.UUID,
) ([]task.IncomingErrandQuestion, error) {
	rows, err := q.MovingErrandQuestions(ctx, pid)
	if err != nil {
		return nil, pgxerr.Classify(err, "read what a task's errands asked", nil, nil)
	}
	out := make([]task.IncomingErrandQuestion, 0, len(rows))
	for _, r := range rows {
		asked, err := q.openErrandQuestion(ctx, org, db.GetErrandQuestionRow(r))
		if err != nil {
			return nil, err
		}
		in := task.IncomingErrandQuestion{Owner: r.OwnerGrn, Errand: uuidString(r.ErrandID), ErrandQuestion: task.ErrandQuestion{
			ID: asked.ID, Kind: task.ErrandAsk(asked.Kind), Asks: rules.Question{Text: asked.Asks.Text}, Skill: asked.Skill, Length: asked.Length,
			HandedBack: (*task.ErrandHandBack)(asked.HandedBack), Many: asked.Many,
			Conversation: asked.Conversation, At: asked.At,
		}}
		for _, b := range asked.Asks.Buttons {
			in.Asks.Buttons = append(in.Asks.Buttons, rules.Button{Label: b.Label, Kind: rules.ButtonKind(b.Kind), Note: b.Note})
		}
		for _, p := range asked.Pages {
			in.Pages = append(in.Pages, task.ErrandPage(p))
		}
		if a := asked.Answer; a != nil {
			in.Answer = &task.ErrandAnswer{Press: string(a.Press), Button: a.Button, Words: a.Words, At: a.At}
		}
		out = append(out, in)
	}
	return out, nil
}

// errandsToMove answers the errands the task of a page had and what
// happened to them, the first first.
func (q *queries) errandsToMove(
	ctx context.Context, org grn.GRN, pid pgtype.UUID,
) ([]task.IncomingErrand, []task.IncomingErrandEvent, error) {
	rows, err := q.MovingErrands(ctx, db.MovingErrandsParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "read a task's errands", nil, nil)
	}
	errands := make([]task.IncomingErrand, 0, len(rows))
	for _, r := range rows {
		errands = append(errands, task.IncomingErrand{
			ID: uuidString(r.ID), Owner: r.OwnerGrn, Bot: r.BotGrn, BotName: r.BotName, BotLook: r.BotLook, State: r.State,
			Since: r.Since.Time, MadeAt: r.MadeAt.Time, Heard: r.HeardAt.Time, GoneAt: r.GoneAt.Time, LeftAt: r.LeftAt.Time,
			Runs: int(r.Runs), Conversation: int(r.Conversation.Int32), OverWhy: r.OverWhy.String,
			StoppedWhy: r.StoppedWhy.String, Session: uuidString(r.SessionID), RunKey: r.RunKey.String,
			Fresh: r.Fresh, StartOver: r.StartOver,
		})
	}
	happened, err := q.MovingErrandEvents(ctx, db.MovingErrandEventsParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "read what happened to a task's errands", nil, nil)
	}
	events := make([]task.IncomingErrandEvent, 0, len(happened))
	for _, r := range happened {
		e := task.IncomingErrandEvent{
			Errand: uuidString(r.ErrandID), Owner: r.OwnerGrn, Bot: r.BotGrn, State: r.State, Why: r.Why.String,
			Session: uuidString(r.SessionID), At: r.At.Time, LetPage: uuidString(r.LetPage), LetReaders: r.LetReaders,
		}
		if r.Run.Valid {
			e.Run = &r.Run.Int32
		}
		if r.LetOpens.Valid {
			e.LetOpens = &r.LetOpens.Bool
		}
		events = append(events, e)
	}
	return errands, events, nil
}

// movesToMove answers every move of the task of a page, the first first.
func (q *queries) movesToMove(ctx context.Context, org grn.GRN, pid pgtype.UUID) ([]task.Moved, error) {
	rows, err := q.ListTaskMoves(ctx, db.ListTaskMovesParams{NodeID: pid, AfterID: zeroID, Max: math.MaxInt32})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's moves", nil, nil)
	}
	out := make([]task.Moved, 0, len(rows))
	for _, r := range slices.Backward(rows) {
		var s moveSaid
		if err := q.openSaid(ctx, org, pid, colMoveSaid, r.ID, r.KeyVersion, r.Said, &s); err != nil {
			return nil, err
		}
		out = append(out, task.Moved{
			ID: uuidString(r.ID), Kind: task.MoveKind(s.Move), By: r.ByGrn, For: r.ForGrn, At: r.At.Time,
			Status: rules.Status(s.Status), To: s.To, Note: s.Note, Question: s.Question,
		})
	}
	return out, nil
}

// rowsToMove answers the rows of the Inbox the notices of a task give,
// each of the latest move of its writer up to its time, and until when
// each reader put the task off.
func (q *queries) rowsToMove(ctx context.Context, pid pgtype.UUID, in task.Incoming) ([]task.IncomingRow, map[string]time.Time, error) {
	notices, err := q.MovingNotices(ctx, pid)
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "read a task's notices", nil, nil)
	}
	var out []task.IncomingRow
	for _, n := range notices {
		if slices.Contains(in.Left, n.WhoGrn) {
			continue
		}
		for _, m := range slices.Backward(in.Moves) {
			if m.By != n.ByGrn || m.At.After(n.At.Time) {
				continue
			}
			row := task.IncomingRow{Owner: n.WhoGrn, Move: m.ID, At: n.At.Time}
			if n.ReadAt.Valid {
				row.ReadAt = &n.ReadAt.Time
			}
			// Two notices of one move are one row, the later standing.
			out = slices.DeleteFunc(out, func(r task.IncomingRow) bool { return r.Owner == row.Owner && r.Move == row.Move })
			out = append(out, row)
			break
		}
	}
	laters, err := q.MovingLaters(ctx, pid)
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "read who put a task off", nil, nil)
	}
	later := make(map[string]time.Time, len(laters))
	for _, l := range laters {
		later[l.UserGrn] = l.Until.Time
	}
	return out, later, nil
}

func moveOf(m document.Moved) task.Moved {
	return task.Moved{
		ID: m.ID, Kind: task.MoveKind(m.Kind), By: m.By, At: m.At, Status: rules.Status(m.Status), To: m.To, Note: m.Note,
		Question: m.Question,
	}
}

// cut is the first most runes of s.
func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most])
	}
	return s
}

// MoveOwnNotices moves the notices of no organization, those of the
// copies of personal pages, in one piece with its own mark.
func (s *Store) MoveOwnNotices(ctx context.Context, to TaskTaker) error {
	return s.plain(ctx, "move the notices of no organization", func(q *queries) error {
		moved, err := to.ShutOwnNotices(ctx, q.t)
		if err != nil || moved {
			return err
		}
		if err := q.moveNotices(ctx, grn.GRN{}, to); err != nil {
			return err
		}
		return to.EndOwnNotices(ctx, q.t)
	})
}

// moveNotices gives the base the notices of org, zero for none.
func (q *queries) moveNotices(ctx context.Context, org grn.GRN, to TaskTaker) error {
	var rows []db.MovingOrgNoticesRow
	if org.IsZero() {
		own, err := q.MovingOwnNotices(ctx)
		if err != nil {
			return pgxerr.Classify(err, "read the notices to move", nil, nil)
		}
		for _, r := range own {
			rows = append(rows, db.MovingOrgNoticesRow(r))
		}
	} else {
		var err error
		if rows, err = q.MovingOrgNotices(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "read the notices to move", nil, nil)
		}
	}
	in := make([]task.IncomingNotice, 0, len(rows))
	for _, r := range rows {
		n := task.IncomingNotice{
			Number: r.Number, Reader: r.WhoGrn, Kind: r.Kind, Link: eventLink(org, r.OnID), At: r.At.Time,
		}
		if r.CommentID.Valid {
			n.Locator = commentLocator(r.CommentID)
		}
		if r.ReadAt.Valid {
			n.ReadAt = &r.ReadAt.Time
		}
		in = append(in, n)
	}
	return to.ImportNotices(ctx, q.t, org, in)
}
