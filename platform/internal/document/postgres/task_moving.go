package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TaskMoves is the base's, which says whether the tasks of org are being
// moved to it, and whether they have been. Until the transaction t ends
// no move begins.
type TaskMoves interface {
	TasksMoving(ctx context.Context, t pgx.Tx, org grn.GRN) (moving, moved bool, err error)
}

// WithTaskMoves has a write that would change a task refused with
// [task.ErrMoving] while m says tasks are moved, and once they have been
// has a page's values make no task of it (garam-server ADR-0467
// decision 18), and answers s.
func (s *Store) WithTaskMoves(m TaskMoves) *Store {
	s.taskMoves = m
	return s
}

func (q *queries) holdTaskMove(ctx context.Context, org grn.GRN) error {
	if q.taskMoves == nil {
		return nil
	}
	var err error
	q.tasksMoving, q.tasksMoved, err = q.taskMoves.TasksMoving(ctx, q.t, org)
	return err
}

// oldTaskWrite refuses an old operation on tasks whose transaction finds
// them moved: the request may have been let through before the move
// ended, and what it writes would make no task. A pass of garam's own,
// as the one that carries a seat's tasks, goes on.
func (q *queries) oldTaskWrite(ctx context.Context) error {
	if q.tasksMoved && outside.Writer(ctx) != outside.Kept {
		return document.ErrTasksLeft
	}
	return nil
}

// keepsTask refuses, while tasks are moved, to have the page was become
// now where that changes what a task is or when it is due.
func (q *queries) keepsTask(was, now document.Node) error {
	if !q.tasksMoving {
		return nil
	}
	if changedAsATask(was, now) {
		return task.ErrMoving
	}
	return nil
}

// keepsTasksUnder refuses, while tasks are moved, to take the page pid to
// the trash, out of it or away where a task is it or under it.
func (q *queries) keepsTasksUnder(ctx context.Context, org grn.GRN, pid pgtype.UUID) error {
	if !q.tasksMoving && !q.tasksMoved {
		return nil
	}
	held, err := q.TaskUnder(ctx, db.TaskUnderParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return pgxerr.Classify(err, "read the tasks under a page", nil, nil)
	}
	if !held {
		return nil
	}
	if q.tasksMoved {
		return q.noteTaskPageChange(ctx, org, pid)
	}
	return task.ErrMoving
}

// noteTaskPageChange keeps that the page pid, whose tasks have moved, no
// longer says what its old rows of tasks do.
func (q *queries) noteTaskPageChange(ctx context.Context, org grn.GRN, pid pgtype.UUID) error {
	return pgxerr.Classify(q.NoteTaskPageChange(ctx, db.NoteTaskPageChangeParams{OrgGrn: org.String(), PageID: pid}),
		"note a page that changed since the move", nil, nil)
}

// changedAsATask reports whether a write that made was into now changed
// what the page said of a task.
func changedAsATask(was, now document.Node) bool {
	before, after := document.TaskOf(was), document.TaskOf(now)
	return before != after ||
		after.Is() && was.Built()[cowork.PropertyDue].String() != now.Built()[cowork.PropertyDue].String()
}

// TaskPagesChanged counts the pages of moved organizations that no
// longer say what their old rows of tasks do.
func (s *Store) TaskPagesChanged(ctx context.Context) (int64, error) {
	n, err := s.reads().CountTaskPageChanges(ctx)
	return n, pgxerr.Classify(err, "count the pages changed since the move", nil, nil)
}

// ForgetTaskPageChanges forgets them, once the move is taken back.
func (s *Store) ForgetTaskPageChanges(ctx context.Context) error {
	return pgxerr.Classify(s.reads().ForgetTaskPageChanges(ctx), "forget the pages changed since the move", nil, nil)
}

// ForgetEvents deletes, in t, every event Cowork tells, as the move of
// tasks is taken back.
func (s *Store) ForgetEvents(ctx context.Context, t pgx.Tx) error {
	return pgxerr.Classify(db.New(t).DropEvents(ctx), "forget what there was to tell", nil, nil)
}
