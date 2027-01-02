package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ botrun.Rechecked = (*Store)(nil)

// Open implements botrun.Rechecked.
func (s *Store) Open(ctx context.Context, after string, most int) ([]botrun.Open, error) {
	from := pgtype.UUID{Valid: true}
	if after != "" {
		var ok bool
		if from, ok = parse(after); !ok {
			return nil, botrun.ErrNotFound
		}
	}
	rows, err := s.q.RunsToRecheck(ctx, db.RunsToRecheckParams{After: from, Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the runs that run", nil, nil)
	}
	out := make([]botrun.Open, len(rows))
	for i, r := range rows {
		org, orgErr := grn.Parse(r.OrgGrn)
		bot, botErr := grn.Parse(r.BotGrn)
		out[i] = botrun.Open{ID: uuid.UUID(r.ID.Bytes).String(), Org: org, Bot: bot, Err: errors.Join(orgErr, botErr)}
	}
	return out, nil
}

// StopAsked implements botrun.Rechecked.
func (s *Store) StopAsked(ctx context.Context, id string) error {
	run, ok := parse(id)
	if !ok {
		return botrun.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return stopAsked(ctx, tx, run)
	})
}

// StopAskedBy tells the runs of org that who asked in to stop, in tx, as
// who leaves the organization or is suspended (ADR-0475 decision 11).
func StopAskedBy(ctx context.Context, tx pgx.Tx, org, who grn.GRN) error {
	q := db.New(tx)
	runs, err := q.RunsAskedBy(ctx, db.RunsAskedByParams{OrgGrn: org.String(), WhoGrn: who.String()})
	if err != nil {
		return pgxerr.Classify(err, "read the runs somebody asked in", nil, nil)
	}
	for _, run := range runs {
		if err := stopAsked(ctx, tx, run); err != nil {
			return err
		}
	}
	return nil
}

// stopAsked stops the run id for who asked in it. What no process began
// waits again instead, given work as its rows, and is weighed by who
// asked in it as things stand. The turn is locked
// first, then the run, then its calls, as every stop locks them.
func stopAsked(ctx context.Context, tx pgx.Tx, id pgtype.UUID) error {
	q := db.New(tx)
	of, err := q.TurnToStop(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return pgxerr.Classify(err, "read the turn of a bot run", nil, nil)
	}
	if of.Valid {
		turn, err := q.LockTurnToStop(ctx, of)
		switch {
		// A turn taken back since leaves only the run to stop.
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read the turn of a bot run", nil, nil)
		case turn.Kind != string(botrun.KindChat) && !turn.Begun && !turn.Completed && !turn.Stopped:
			return waitAgain(ctx, q, botrun.Kind(turn.Kind), of)
		}
	}
	if _, err := q.LockRunToStop(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return pgxerr.Classify(err, "hold a bot run", nil, nil)
	}
	if _, err := q.HoldSplitRuns(ctx, id); err != nil {
		return pgxerr.Classify(err, "hold the runs split from a bot run", nil, nil)
	}
	if err := connectionpg.CancelOfRunAskerGone(ctx, tx, uuid.UUID(id.Bytes)); err != nil {
		return err
	}
	if err := q.StopTurnOfRun(ctx, id); err != nil {
		return pgxerr.Classify(err, "stop the turn of a bot run", nil, nil)
	}
	return pgxerr.Classify(q.TellRunToStop(ctx, id), "stop a bot run", nil, nil)
}

// StopOnTask stops the runs in hand on a task whose bot ends answers
// true for, but the run named except. It is called by the write that
// leaves them nothing to do, in its transaction (garam ADR-0521).
func StopOnTask(ctx context.Context, tx pgx.Tx, org string, task uuid.UUID, except string, ends func(bot string) bool) error {
	runs, err := db.New(tx).RunsOnTask(ctx, db.RunsOnTaskParams{
		OrgGrn: org, TaskID: pgtype.UUID{Bytes: task, Valid: true}, GivenFor: interval(botrun.GivenFor),
	})
	if err != nil {
		return pgxerr.Classify(err, "read the runs on a task", nil, nil)
	}
	for _, run := range runs {
		if uuid.UUID(run.ID.Bytes).String() == except || !ends(run.BotGrn) {
			continue
		}
		if err := stopAsked(ctx, tx, run.ID); err != nil {
			return err
		}
	}
	return nil
}
