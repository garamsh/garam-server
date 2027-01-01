package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// TaskMoves is the base's, which says whether the tasks of org are here.
type TaskMoves interface {
	TasksMoved(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error)
}

// WithTaskMoves has a page's values make no task where m says the
// organization's tasks are the base's (garam-server ADR-0467 decision
// 18), and answers s.
func (s *Store) WithTaskMoves(m TaskMoves) *Store {
	s.taskMoves = m
	return s
}

func (q *queries) readTaskMoved(ctx context.Context, org grn.GRN) error {
	if q.taskMoves == nil {
		return nil
	}
	var err error
	q.tasksMoved, err = q.taskMoves.TasksMoved(ctx, q.t, org)
	return err
}

// oldTaskWrite refuses an old operation on tasks for an organization
// whose tasks are the base's. A pass of garam's own, as the one that
// carries a seat's tasks, goes on.
func (q *queries) oldTaskWrite(ctx context.Context) error {
	if q.tasksMoved && outside.Writer(ctx) != outside.Kept {
		return document.ErrTasksLeft
	}
	return nil
}

// changedAsATask reports whether a write that made was into now changed
// what the page said of a task.
func changedAsATask(was, now document.Node) bool {
	before, after := document.TaskOf(was), document.TaskOf(now)
	return before != after ||
		after.Is() && was.Built()[cowork.PropertyDue].String() != now.Built()[cowork.PropertyDue].String()
}
