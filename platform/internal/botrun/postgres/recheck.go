package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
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
		org, err := grn.Parse(r.OrgGrn)
		if err != nil {
			return nil, err
		}
		bot, err := grn.Parse(r.BotGrn)
		if err != nil {
			return nil, err
		}
		out[i] = botrun.Open{ID: uuid.UUID(r.ID.Bytes).String(), Org: org, Bot: bot}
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
		return stopAsked(ctx, s.q.WithTx(tx), run)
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
		if err := stopAsked(ctx, q, run); err != nil {
			return err
		}
	}
	return nil
}

// stopAsked stops the run id for who asked in it. Given work that no
// process began is taken back instead, so that its rows wait and are
// weighed by who asked in them as things stand.
func stopAsked(ctx context.Context, q *db.Queries, id pgtype.UUID) error {
	of, err := q.TurnToStop(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return pgxerr.Classify(err, "read the turn of a bot run", nil, nil)
	}
	if of.Valid {
		// The turn is locked first, as every stop locks it before its run.
		turn, err := q.LockTurnToStop(ctx, of)
		if err != nil {
			return pgxerr.Classify(err, "read the turn of a bot run", nil, nil)
		}
		if turn.Kind != string(botrun.KindChat) && !turn.Begun && !turn.Completed && !turn.Stopped {
			return takeBack(ctx, q, of)
		}
	}
	if err := q.StopTurnOfRun(ctx, id); err != nil {
		return pgxerr.Classify(err, "stop the turn of a bot run", nil, nil)
	}
	return pgxerr.Classify(q.TellRunToStop(ctx, id), "stop a bot run", nil, nil)
}
