package postgres

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	rules "github.com/garamsh/garam/lib/task"
)

// waiting is how many lines of tasks wait in the viewer's turn (garam
// ADR-0499): one for a task with a row that waits for them or that is
// theirs to do, and one for each further open question of it. Only rows
// and tasks of open tasks count, and what either says is in sealed words.
func (r taskReads) waiting(ctx context.Context) (int, error) {
	found, err := r.o.q.ListInboxWaiting(ctx, db.ListInboxWaitingParams{Who: r.viewer, OrgGrn: r.o.org.String(),
		Held: r.o.held.on, Among: r.o.held.among})
	if err != nil {
		return 0, pgxerr.Classify(err, "count the Inbox", nil, nil)
	}
	rows := make([]db.ListInboxLatestRow, len(found))
	var order []uuid.UUID
	for i, f := range found {
		rows[i] = db.ListInboxLatestRow(f)
		if id := uuid.UUID(f.TaskID.Bytes); !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	if err := r.load(ctx, order); err != nil {
		return 0, err
	}
	moves, err := r.o.movesOf(ctx, rows)
	if err != nil {
		return 0, err
	}
	own, err := r.own(ctx)
	if err != nil {
		return 0, err
	}
	count := len(own)
	for _, id := range order {
		t := r.tasks[id]
		if t == nil {
			continue
		}
		waits, asked := false, 0
		for _, m := range moves[id] {
			if !t.Waits(r.viewer, m) {
				continue
			}
			waits = true
			if q := t.Sent(m); q != nil && q.Open() {
				asked++
			}
		}
		if !own[id] && !waits {
			continue
		}
		count += max(asked, 1)
		// One of the viewer's own is in count already.
		if own[id] {
			count--
		}
	}
	return count, nil
}

// own are the open tasks the viewer is to do: those they are the
// assignee of, but one in review, which another person reviews, and one
// with a row they put off. Only the heads are opened. One that does not
// open names no assignee, so its task is not theirs to count.
func (r taskReads) own(ctx context.Context) (map[uuid.UUID]bool, error) {
	heads, err := r.o.q.ListOpenHeads(ctx, db.ListOpenHeadsParams{OrgGrn: r.o.org.String(), Who: r.viewer,
		Held: r.o.held.on, Among: r.o.held.among})
	if err != nil {
		return nil, pgxerr.Classify(err, "count the Inbox", nil, nil)
	}
	off, err := r.o.q.ListInboxPutOff(ctx, db.ListInboxPutOffParams{Who: r.viewer, OrgGrn: r.o.org.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "count the Inbox", nil, nil)
	}
	out := map[uuid.UUID]bool{}
	for _, row := range heads {
		if slices.Contains(off, row.ID) {
			continue
		}
		var said headSaid
		if err := r.o.on(row.ID.Bytes).key.open(ctx, task.ColumnHead, row.ID.Bytes, row.KeyVersion, row.Head, &said); err != nil {
			return nil, err
		}
		h := said.head()
		if h.Assignee != r.viewer || h.Status == rules.StatusReview {
			continue
		}
		out[row.ID.Bytes] = true
	}
	return out, nil
}
