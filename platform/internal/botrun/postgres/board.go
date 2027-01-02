package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ botrun.Board = (*Store)(nil)

// Shown implements botrun.Board.
func (s *Store) Shown(ctx context.Context, q botrun.ShownQuery) ([]botrun.Shown, error) {
	arg := db.ShownRunsParams{
		OrgGrn: q.Org.String(), BotGrn: q.Bot.String(), WhoGrn: q.Viewer.Who.String(),
		Configures: q.Viewer.Configures, Kept: interval(botrun.Kept),
		State: pgtype.Text{String: q.State, Valid: q.State != ""},
		Most:  int32(q.Most),
	}
	if !q.BeforeAt.IsZero() {
		before, err := uuid.Parse(q.BeforeID)
		if err != nil {
			return nil, botrun.ErrNotFound
		}
		arg.BeforeAt = pgtype.Timestamptz{Time: q.BeforeAt, Valid: true}
		arg.BeforeID = pgtype.UUID{Bytes: before, Valid: true}
	}
	rows, err := s.q.ShownRuns(ctx, arg)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the runs of a bot", nil, nil)
	}
	out := make([]botrun.Shown, len(rows))
	for i, row := range rows {
		out[i] = shown(db.ShownRunRow(row))
	}
	return out, nil
}

// Starts implements botrun.Board.
func (s *Store) Starts(ctx context.Context, org grn.GRN, tasks []string) ([]botrun.Start, error) {
	ids := make([]pgtype.UUID, 0, len(tasks))
	for _, t := range tasks {
		if id, ok := parse(t); ok {
			ids = append(ids, id)
		}
	}
	runs, err := s.q.TaskRunStarts(ctx, db.TaskRunStartsParams{OrgGrn: org.String(), Tasks: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the runs on tasks", nil, nil)
	}
	rows, err := s.q.TaskRowStarts(ctx, db.TaskRowStartsParams{OrgGrn: org.String(), Tasks: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what waits on tasks", nil, nil)
	}
	out := make([]botrun.Start, 0, len(runs)+len(rows))
	for _, r := range runs {
		out = append(out, botrun.Start{
			Task: uuid.UUID(r.TaskID.Bytes).String(), Running: !r.Starting, Starting: r.Starting, Since: r.Since.Time,
		})
	}
	for _, r := range rows {
		out = append(out, botrun.Start{
			Task: uuid.UUID(r.TaskID.Bytes).String(), Bot: r.OwnerGrn, Busy: r.Busy,
			Since: r.Since.Time, Until: r.Until.Time,
		})
	}
	return out, nil
}

// One implements botrun.Board.
func (s *Store) One(ctx context.Context, org, bot grn.GRN, id string, v botrun.Viewer) (botrun.Shown, error) {
	run, ok := parse(id)
	if !ok {
		return botrun.Shown{}, botrun.ErrNotFound
	}
	row, err := s.q.ShownRun(ctx, db.ShownRunParams{
		ID: run, OrgGrn: org.String(), BotGrn: bot.String(), WhoGrn: v.Who.String(),
		Configures: v.Configures, Kept: interval(botrun.Kept),
	})
	if err != nil {
		return botrun.Shown{}, pgxerr.Classify(err, "read a bot run", botrun.ErrNotFound, nil)
	}
	return shown(row), nil
}

func shown(row db.ShownRunRow) botrun.Shown {
	out := botrun.Shown{
		ID: row.ID.String(), Kind: botrun.Kind(row.Kind), State: botrun.Running, Outside: row.Outside,
		BegunAt: row.BegunAt.Time, EndedAt: row.EndedAt.Time, Askers: row.Askers, Asked: row.Asked,
		Restartable: row.Restartable,
	}
	if row.Ended.Valid {
		out.State = row.Ended.String
	}
	if row.TaskID.Valid {
		out.Task = uuid.UUID(row.TaskID.Bytes).String()
	}
	return out
}

// ForStop implements botrun.Board.
func (s *Store) ForStop(ctx context.Context, org, bot grn.GRN, id string, who grn.GRN) (botrun.ToStop, error) {
	run, ok := parse(id)
	if !ok {
		return botrun.ToStop{}, botrun.ErrNotFound
	}
	row, err := s.q.RunToStop(ctx, db.RunToStopParams{
		ID: run, OrgGrn: org.String(), BotGrn: bot.String(), WhoGrn: who.String(), Kept: interval(botrun.Kept),
	})
	if err != nil {
		return botrun.ToStop{}, pgxerr.Classify(err, "read a bot run", botrun.ErrNotFound, nil)
	}
	return botrun.ToStop{Kind: botrun.Kind(row.Kind), Over: row.Over, Asked: row.Asked}, nil
}

// Stop implements botrun.Board.
func (s *Store) Stop(ctx context.Context, id string) error {
	run, ok := parse(id)
	if !ok {
		return botrun.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.StopTurnOfRun(ctx, run); err != nil {
			return pgxerr.Classify(err, "stop the turn of a bot run", nil, nil)
		}
		// Held first, so that the stop reads what was split from it while
		// this waited.
		if err := hold(ctx, q, run); err != nil {
			return err
		}
		if err := q.TellRunToStop(ctx, run); err != nil {
			return pgxerr.Classify(err, "stop a bot run", nil, nil)
		}
		return dropWaits(ctx, q, run)
	})
}

// Restart implements botrun.Board.
func (s *Store) Restart(ctx context.Context, id string) error {
	run, ok := parse(id)
	if !ok {
		return botrun.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := Restart(ctx, tx, id); err != nil {
			return err
		}
		has, err := s.q.WithTx(tx).RunHasRows(ctx, run)
		if err == nil && !has {
			err = botrun.ErrState
		}
		return pgxerr.Classify(err, "start a bot run again", nil, nil)
	})
}
