package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TaskMoves is the base's, which says whether the tasks of org are being
// moved to it. Until the transaction t ends the move does not begin.
type TaskMoves interface {
	TasksMoving(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error)
}

// WithTaskMoves has a write that would change a task refused with
// [task.ErrMoving] while m says tasks are moved (garam-server ADR-0467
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
	q.tasksMoving, err = q.taskMoves.TasksMoving(ctx, q.t, org)
	return err
}

// keepsTask refuses, while tasks are moved, to have the page was become
// now where that changes what a task is or when it is due.
func (q *queries) keepsTask(was, now document.Node) error {
	if !q.tasksMoving {
		return nil
	}
	if document.TaskOf(was) != document.TaskOf(now) ||
		document.TaskOf(now).Is() && was.Built()[cowork.PropertyDue].String() != now.Built()[cowork.PropertyDue].String() {
		return task.ErrMoving
	}
	return nil
}

// keepsTasksUnder refuses, while tasks are moved, to take the page pid to
// the trash, out of it or away where a task is it or under it.
func (q *queries) keepsTasksUnder(ctx context.Context, org grn.GRN, pid pgtype.UUID) error {
	if !q.tasksMoving {
		return nil
	}
	held, err := q.TaskUnder(ctx, db.TaskUnderParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return pgxerr.Classify(err, "read the tasks under a page", nil, nil)
	}
	if held {
		return task.ErrMoving
	}
	return nil
}
