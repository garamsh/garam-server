package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/user"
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
	out := &seat.Tasks{ID: row.ID.String(), After: row.AfterPage.String()}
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

// TaskPast implements seat.TaskStore.
func (s *Store) TaskPast(ctx context.Context, t *seat.Tasks, page string, notice *seat.Notice) error {
	p := db.TaskPastParams{Hold: held()}
	if err := errors.Join(p.ID.Scan(t.ID), p.Page.Scan(page), p.AfterPage.Scan(t.After)); err != nil {
		return errorx.Wrap(err, "parse a page", errorx.KindInternal)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	n, err := q.TaskPast(ctx, p)
	if err != nil {
		return pgxerr.Classify(err, "record a task as moved", nil, nil)
	}
	if n == 0 {
		return seat.ErrChanged
	}
	if notice != nil {
		org, address, who := t.Organization.String(), t.Seat.String(), notice.To.String()
		if notice.To.ServiceType == user.ServiceType {
			err = q.TellMember(ctx, db.TellMemberParams{SeatGrn: address, Body: notice.Body, OrgGrn: org, Who: who})
		} else {
			err = q.TellBot(ctx, db.TellBotParams{Who: who, SeatGrn: address, Body: notice.Body, OrgGrn: org})
		}
		if err != nil {
			return pgxerr.Classify(err, "tell who gave a task", nil, nil)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return pgxerr.Classify(err, "commit", nil, nil)
	}
	t.After = page
	return nil
}

// TasksMoved implements seat.TaskStore.
func (s *Store) TasksMoved(ctx context.Context, t *seat.Tasks) error {
	var id pgtype.UUID
	if err := id.Scan(t.ID); err != nil {
		return errorx.Wrap(err, "parse a seat's tasks", errorx.KindInternal)
	}
	return pgxerr.Classify(s.q.TasksMoved(ctx, id), "end a seat's tasks", nil, nil)
}
