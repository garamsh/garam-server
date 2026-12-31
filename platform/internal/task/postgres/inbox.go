package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// Inbox implements task.Repository.
func (s *Store) Inbox(ctx context.Context, org grn.GRN, l task.InboxListing) (task.InboxPage, error) {
	afterAt, afterID, err := at(l.After)
	if err != nil {
		return task.InboxPage{}, err
	}
	var out task.InboxPage
	err = s.reading(ctx, org, l.Who, "read the Inbox", func(o ofOrg) error {
		var rows []db.ListInboxLatestRow
		var err error
		if l.Task == "" {
			rows, out.Groups, err = o.inboxTasks(ctx, l, afterAt, afterID)
		} else {
			rows, out.Groups, err = o.inboxOfTask(ctx, l, afterAt, afterID)
		}
		if err != nil {
			return err
		}
		read := taskReads{o: o, viewer: l.Who, tasks: map[uuid.UUID]*task.State{}}
		if err := read.fill(ctx, out.Groups, rows); err != nil {
			return err
		}
		if out.Waiting, err = read.waiting(ctx); err != nil {
			return err
		}
		unread, err := o.q.CountInboxUnread(ctx, db.CountInboxUnreadParams{Who: l.Who, OrgGrn: o.org.String()})
		if err != nil {
			return pgxerr.Classify(err, "count the Inbox", nil, nil)
		}
		out.Unread = int(unread)
		out.Members, err = o.members(ctx, out.Groups)
		return err
	})
	if err != nil {
		return task.InboxPage{}, err
	}
	return out, nil
}

// inboxTasks reads a page of the tasks l.Who has rows of, and the latest
// rows of each.
func (o ofOrg) inboxTasks(ctx context.Context, l task.InboxListing, afterAt pgtype.Timestamptz, afterID pgtype.UUID) ([]db.ListInboxLatestRow, []task.InboxGroup, error) {
	found, err := o.q.ListInboxTasks(ctx, db.ListInboxTasksParams{
		Who: l.Who, OrgGrn: o.org.String(), Done: l.Done, Unread: l.Unread,
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max),
	})
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	groups := make([]task.InboxGroup, len(found))
	of := make([]pgtype.UUID, len(found))
	for i, f := range found {
		groups[i] = task.InboxGroup{TaskID: uuid.UUID(f.TaskID.Bytes).String(), At: f.LastAt.Time}
		of[i] = f.TaskID
	}
	rows, err := o.q.ListInboxLatest(ctx, db.ListInboxLatestParams{
		Who: l.Who, OrgGrn: o.org.String(), Tasks: of, Done: l.Done, Unread: l.Unread, Most: int64(l.PerTask),
	})
	return rows, groups, pgxerr.Classify(err, "list the Inbox", nil, nil)
}

// inboxOfTask reads a page of the rows of l.Task.
func (o ofOrg) inboxOfTask(ctx context.Context, l task.InboxListing, afterAt pgtype.Timestamptz, afterID pgtype.UUID) ([]db.ListInboxLatestRow, []task.InboxGroup, error) {
	id, err := uuid.Parse(l.Task)
	if err != nil {
		return nil, nil, nil
	}
	found, err := o.q.ListInboxOfTask(ctx, db.ListInboxOfTaskParams{
		Who: l.Who, OrgGrn: o.org.String(), TaskID: uid(id), Done: l.Done, Unread: l.Unread,
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max),
	})
	if err != nil || len(found) == 0 {
		return nil, nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	rows := make([]db.ListInboxLatestRow, len(found))
	for i, f := range found {
		rows[i] = db.ListInboxLatestRow(f)
	}
	return rows, []task.InboxGroup{{TaskID: id.String(), At: rows[0].At.Time}}, nil
}

// taskReads reads each task of a list once, for one viewer.
type taskReads struct {
	o      ofOrg
	viewer string
	// tasks holds nil for one the viewer is not in.
	tasks map[uuid.UUID]*task.State
}

// task answers the task id as the viewer reads it, nil where they are
// not in it: the right to what a row links is asked as the row is shown.
func (r taskReads) task(ctx context.Context, id uuid.UUID) (*task.State, error) {
	if there, ok := r.tasks[id]; ok {
		return there, nil
	}
	read, err := r.o.tasks(ctx, r.viewer, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	var out *task.State
	if len(read) == 1 {
		out = &read[0]
	}
	r.tasks[id] = out
	return out, nil
}

// fill puts rows into their groups, with what each is of.
func (r taskReads) fill(ctx context.Context, groups []task.InboxGroup, rows []db.ListInboxLatestRow) error {
	for i := range groups {
		g := &groups[i]
		id, err := uuid.Parse(g.TaskID)
		if err != nil {
			return pgxerr.Classify(err, "read a row of the Inbox", nil, nil)
		}
		if g.Task, err = r.task(ctx, id); err != nil {
			return err
		}
		var of []db.ListInboxLatestRow
		for _, row := range rows {
			if row.TaskID.Bytes == id {
				of = append(of, row)
			}
		}
		moves := map[string]task.Moved{}
		if g.Task != nil {
			if moves, err = r.o.on(id).movesOf(ctx, of); err != nil {
				return err
			}
		}
		for _, row := range of {
			out := task.InboxRow{
				ID: uuid.UUID(row.ID.Bytes).String(), At: row.At.Time, OfType: row.OfType,
				OfID: uuid.UUID(row.OfID.Bytes).String(), Read: row.ReadAt.Valid, Done: row.DoneAt.Valid,
			}
			if row.Later.Valid {
				out.Later = &row.Later.Time
			}
			if m, ok := moves[out.OfID]; ok && row.OfType == task.OfMove {
				out.Move = &m
			}
			if g.Task != nil && row.OfType == task.OfComment {
				switch c, err := r.o.on(id).find(ctx, row.OfID); {
				case errors.Is(err, errNoComment):
				case err != nil:
					return err
				default:
					out.Comment = &c
				}
			}
			g.Rows = append(g.Rows, out)
		}
	}
	return nil
}

// waiting are the tasks with a row that waits for the viewer. Only the
// rows of open tasks can, and whether one does is in its sealed words.
func (r taskReads) waiting(ctx context.Context) ([]string, error) {
	found, err := r.o.q.ListInboxWaiting(ctx, db.ListInboxWaitingParams{Who: r.viewer, OrgGrn: r.o.org.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "count the Inbox", nil, nil)
	}
	of := map[uuid.UUID][]db.ListInboxLatestRow{}
	var order []uuid.UUID
	for _, f := range found {
		id := uuid.UUID(f.TaskID.Bytes)
		if _, ok := of[id]; !ok {
			order = append(order, id)
		}
		of[id] = append(of[id], db.ListInboxLatestRow(f))
	}
	var out []string
	for _, id := range order {
		t, err := r.task(ctx, id)
		if err != nil {
			return nil, err
		}
		if t == nil {
			continue
		}
		moves, err := r.o.on(id).movesOf(ctx, of[id])
		if err != nil {
			return nil, err
		}
		for _, m := range moves {
			if t.Waits(r.viewer, m) {
				out = append(out, id.String())
				break
			}
		}
	}
	return out, nil
}

// movesOf answers the moves rows are of, by their IDs.
func (t onTask) movesOf(ctx context.Context, rows []db.ListInboxLatestRow) (map[string]task.Moved, error) {
	var ids []pgtype.UUID
	for _, r := range rows {
		if r.OfType == task.OfMove {
			ids = append(ids, r.OfID)
		}
	}
	out := map[string]task.Moved{}
	if len(ids) == 0 {
		return out, nil
	}
	found, err := t.q.GetMoves(ctx, db.GetMovesParams{OrgGrn: t.org(), TaskID: t.id(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's moves", nil, nil)
	}
	for _, r := range found {
		m, err := t.moved(ctx, db.ListMovesRow(r))
		if err != nil {
			return nil, err
		}
		out[m.ID] = m
	}
	return out, nil
}

// members are those the rows name as having done something who are
// still of the organization.
func (o ofOrg) members(ctx context.Context, groups []task.InboxGroup) ([]string, error) {
	var whom []string
	for _, g := range groups {
		for _, r := range g.Rows {
			switch {
			case r.Move != nil:
				whom = append(whom, r.Move.By)
				// How a question ended names who answered it too.
				if q := g.Task.Sent(*r.Move); q != nil && q.Answer != nil {
					whom = append(whom, q.Answer.By)
				}
			case r.Comment != nil:
				whom = append(whom, r.Comment.By)
			}
		}
	}
	if len(whom) == 0 {
		return nil, nil
	}
	slices.Sort(whom)
	out, err := o.q.ActiveParties(ctx, db.ActivePartiesParams{OrgGrn: o.org.String(), Whom: slices.Compact(whom)})
	return out, pgxerr.Classify(err, "read who is of an organization", nil, nil)
}

// Mark implements task.Repository.
func (s *Store) Mark(ctx context.Context, org grn.GRN, who string, ids []string, m task.InboxMarks) error {
	var asked []pgtype.UUID
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil {
			asked = append(asked, uid(parsed))
		}
	}
	var only string
	if !org.IsZero() {
		only = org.String()
	}
	return s.keys.WithPages(ctx, "mark the Inbox", func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		rows, err := q.LockInboxRows(ctx, db.LockInboxRowsParams{Who: who, Ids: asked, OrgGrn: only})
		if err != nil {
			return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
		}
		found := make([]pgtype.UUID, len(rows))
		for i, r := range rows {
			found[i] = r.ID
			if m.Done == nil || !*m.Done || r.OfType != task.OfMove {
				continue
			}
			of, err := grn.Parse(r.OrgGrn)
			if err != nil {
				return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
			}
			open, err := ofOrg{q: q, keys: keys, org: of}.asksStill(ctx, who, r)
			if err != nil {
				return err
			}
			if open {
				return task.ErrYourTurn
			}
		}
		later := pgtype.Timestamptz{}
		if m.Later != nil {
			later = stamp(m.Later.In(time.UTC))
		}
		return pgxerr.Classify(q.MarkInboxRows(ctx, db.MarkInboxRowsParams{
			Read: flag(m.Read), Done: flag(m.Done), PutOff: m.PutOff, Later: later, Ids: found,
		}), "mark the Inbox", nil, nil)
	})
}

// asksStill reports whether the row of a move has a question that is
// still open for who. One they may no longer read asks them nothing.
func (o ofOrg) asksStill(ctx context.Context, who string, r db.LockInboxRowsRow) (bool, error) {
	read, err := o.tasks(ctx, who, []uuid.UUID{r.TaskID.Bytes})
	if err != nil || len(read) == 0 {
		return false, err
	}
	moves, err := o.on(r.TaskID.Bytes).movesOf(ctx, []db.ListInboxLatestRow{{OfType: r.OfType, OfID: r.OfID}})
	if err != nil {
		return false, err
	}
	for _, m := range moves {
		if q := read[0].Sent(m); q != nil && q.Open() && read[0].Head.Answers(who, q.By) {
			return true, nil
		}
	}
	return false, nil
}

func flag(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}
