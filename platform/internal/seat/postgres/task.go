package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// tasksHeld is how long a process has for one page of a seat's tasks.
const tasksHeld = time.Minute

func held() pgtype.Interval {
	return pgtype.Interval{Microseconds: tasksHeld.Microseconds(), Valid: true}
}

// TakeTasks implements seat.TaskStore.
func (s *Store) TakeTasks(ctx context.Context) (*seat.Tasks, error) {
	row, err := s.q.TakeTasks(ctx, held())
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "take a seat's tasks", nil, nil)
	}
	out := &seat.Tasks{ID: row.ID.String(), After: row.AfterPage.String(), Walked: row.Walked, Last: int(row.Tries)+1 >= seat.MaxTaskLooks, PassedAt: row.PassedAt.Time}
	for at, address := range map[*grn.GRN]string{
		&out.Seat: row.SeatGrn, &out.Organization: row.OrgGrn, &out.To: row.ToBot.String, &out.By: row.ByGrn.String,
	} {
		if address == "" {
			continue
		}
		if *at, err = parse(address); err != nil {
			return nil, err
		}
	}
	bots, err := s.botsOf(ctx, row.SeatGrn)
	if err != nil {
		return nil, err
	}
	out.Of = slices.DeleteFunc(append(bots[row.SeatGrn], row.SeatGrn), func(who string) bool { return who == row.ToBot.String })
	if !row.Walked {
		return out, nil
	}
	again, err := s.q.TasksAgain(ctx, row.SeatGrn)
	if err != nil {
		return nil, pgxerr.Classify(err, "read a seat's tasks that failed", nil, nil)
	}
	out.Leaving = map[string]grn.GRN{}
	for _, r := range again {
		page := r.Page.String()
		out.Again = append(out.Again, page)
		if r.GiverGrn == "" {
			continue
		}
		if out.Leaving[page], err = parse(r.GiverGrn); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// botsOf answers every bot that is or was in each of seats.
func (s *Store) botsOf(ctx context.Context, seats ...string) (map[string][]string, error) {
	rows, err := s.q.BotsOf(ctx, seats)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the bots of a seat", nil, nil)
	}
	out := map[string][]string{}
	for _, r := range rows {
		out[r.SeatGrn] = append(out[r.SeatGrn], r.BotGrn)
	}
	return out, nil
}

// TaskLeaving implements seat.TaskStore.
func (s *Store) TaskLeaving(ctx context.Context, t *seat.Tasks, page string, giver grn.GRN) error {
	var id, node pgtype.UUID
	if err := errors.Join(id.Scan(t.ID), node.Scan(page)); err != nil {
		return errorx.Wrap(err, "parse a page", errorx.KindInternal)
	}
	return s.inTx(ctx, func(q *db.Queries) error {
		address, err := q.HoldTaskMoves(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return seat.ErrChanged
		}
		if err != nil {
			return pgxerr.Classify(err, "hold a seat's tasks", nil, nil)
		}
		return pgxerr.Classify(q.PutTaskLeft(ctx, db.PutTaskLeftParams{
			SeatGrn: address, Page: node, GiverGrn: pgtype.Text{String: giver.String(), Valid: true}, Again: true,
		}), "record who gave a task", nil, nil)
	})
}

// TaskPast implements seat.TaskStore.
func (s *Store) TaskPast(ctx context.Context, t *seat.Tasks, past seat.Past) error {
	p := db.TaskPastParams{Hold: held()}
	if err := errors.Join(p.ID.Scan(t.ID), p.Page.Scan(past.Page)); err != nil {
		return errorx.Wrap(err, "parse a page", errorx.KindInternal)
	}
	return s.inTx(ctx, func(q *db.Queries) error {
		after, err := q.TaskPast(ctx, p)
		if errors.Is(err, pgx.ErrNoRows) {
			return seat.ErrChanged
		}
		if err != nil {
			return pgxerr.Classify(err, "record a task as passed", nil, nil)
		}
		address := t.Seat.String()
		if past.Again || !past.Giver.IsZero() {
			giver := pgtype.Text{String: past.Giver.String(), Valid: !past.Again}
			err = q.PutTaskLeft(ctx, db.PutTaskLeftParams{SeatGrn: address, Page: p.Page, GiverGrn: giver, Again: past.Again})
		} else {
			err = q.DropTaskLeft(ctx, db.DropTaskLeftParams{SeatGrn: address, Page: p.Page})
		}
		if err != nil {
			return pgxerr.Classify(err, "record what became of a task", nil, nil)
		}
		t.After = after.String()
		return nil
	})
}

// TasksMoved implements seat.TaskStore.
func (s *Store) TasksMoved(ctx context.Context, t *seat.Tasks) error {
	var id pgtype.UUID
	if err := id.Scan(t.ID); err != nil {
		return errorx.Wrap(err, "parse a seat's tasks", errorx.KindInternal)
	}
	return s.keys.WithSpaceKeys(ctx, "end a seat's tasks", func(tx pgx.Tx, keys seal.Keys) error {
		q := s.q.WithTx(tx)
		address, err := q.HoldTaskMoves(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, "hold a seat's tasks", nil, nil)
		}
		told, err := q.TasksToTell(ctx, db.TasksToTellParams{OrgGrn: t.Organization.String(), SeatGrn: address})
		if err != nil {
			return pgxerr.Classify(err, "read who gave a seat's tasks", nil, nil)
		}
		for _, who := range told {
			if err := tell(ctx, q, keys, t.Seat, who.UserGrn, t.Told(who.Pages)); err != nil {
				return err
			}
		}
		if err := q.TasksTold(ctx, address); err != nil {
			return pgxerr.Classify(err, "record who was told", nil, nil)
		}
		later, err := q.TasksLater(ctx, db.TasksLaterParams{ID: id, Max: seat.MaxTaskLooks})
		if err != nil {
			return pgxerr.Classify(err, "leave a seat's tasks for later", nil, nil)
		}
		if later > 0 {
			return nil
		}
		return pgxerr.Classify(q.TasksMoved(ctx, id), "end a seat's tasks", nil, nil)
	})
}

// inTx runs do in a transaction.
func (s *Store) inTx(ctx context.Context, do func(*db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := do(s.q.WithTx(tx)); err != nil {
		return err
	}
	return pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}

// TaskMovesLeft reports, in the transaction t, whether a seat of org has
// tasks still to be moved.
func (s *Store) TaskMovesLeft(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error) {
	left, err := db.New(t).TaskMovesLeft(ctx, org.String())
	return left, pgxerr.Classify(err, "read the tasks of seats still to move", nil, nil)
}
