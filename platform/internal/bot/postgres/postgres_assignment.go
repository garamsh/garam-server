package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Assign binds the bot to an assignee at the next epoch. Every call
// raises the epoch, so the pods of the assignment it replaces are
// fenced out whether or not the assignee changed, and ends the
// activation the replaced assignment's runtime held (ADR-0078).
//
// The execution row is locked before the assignment is written: that
// is the order every transaction taking both follows (ADR-0080).
func (s *ExecutionStore) Assign(ctx context.Context, botGRN, assigneeGRN grn.GRN) (*bot.Assignment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.q.WithTx(tx)
	if _, err := q.LockBotExecution(ctx, botGRN.String()); err != nil {
		return nil, pgxerr.Classify(err, "assign", bot.ErrBotNotFound, nil)
	}
	now := pgxtype.Timestamptz(time.Now().UTC())
	row, err := q.AssignBot(ctx, db.AssignBotParams{
		BotGrn:      botGRN.String(),
		AssigneeGrn: assigneeGRN.String(),
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "assign", bot.ErrBotNotFound, nil)
	}
	if err := q.EndReassignedActivation(ctx, db.EndReassignedActivationParams{
		BotGrn:    botGRN.String(),
		UpdatedAt: now,
	}); err != nil {
		return nil, pgxerr.Classify(err, "assign", nil, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errorx.Wrap(err, "commit")
	}
	return rowToAssignment(row)
}

// GetAssignment returns the assignee the bot is assigned to and the
// epoch it is assigned at, or ErrAssignmentNotFound.
func (s *ExecutionStore) GetAssignment(ctx context.Context, botGRN grn.GRN) (*bot.Assignment, error) {
	row, err := s.q.GetBotAssignment(ctx, botGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get assignment", bot.ErrAssignmentNotFound, nil)
	}
	return rowToAssignment(row)
}

// ListAssignmentsByOrg returns the assignments of the organization's
// bots. An unassigned bot contributes none.
func (s *ExecutionStore) ListAssignmentsByOrg(ctx context.Context, orgGRN grn.GRN) ([]*bot.Assignment, error) {
	rows, err := s.q.ListBotAssignmentsByOrg(ctx, orgGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list assignments", nil, nil)
	}
	assignments := make([]*bot.Assignment, 0, len(rows))
	for _, row := range rows {
		a, err := rowToAssignment(row)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, a)
	}
	return assignments, nil
}

// errNeverActivated is the row LatestGeneration finds for a bot
// never activated: none, which it answers as nil rather than an error.
var errNeverActivated = errorx.New(errorx.KindNotFound, "bot never activated")

// LatestGeneration reads the generation of the bot's most recent
// activation.
func (s *ExecutionStore) LatestGeneration(ctx context.Context, botGRN grn.GRN) (*bot.Generation, error) {
	raw, err := s.q.GetLatestGeneration(ctx, botGRN.String())
	if err != nil {
		err = pgxerr.Classify(err, "get latest generation", errNeverActivated, nil)
		if errors.Is(err, errNeverActivated) {
			return nil, nil
		}
		return nil, err
	}
	g, err := bot.ParseGeneration(raw)
	if err != nil {
		return nil, errorx.Wrap(err, "stored generation", errorx.KindInternal)
	}
	return &g, nil
}

// LatestGenerationsByOrg reads the generation of each of the
// organization's bots' most recent activation.
func (s *ExecutionStore) LatestGenerationsByOrg(ctx context.Context, orgGRN grn.GRN) (map[grn.GRN]bot.Generation, error) {
	rows, err := s.q.ListLatestGenerationsByOrg(ctx, orgGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list latest generations", nil, nil)
	}
	out := make(map[grn.GRN]bot.Generation, len(rows))
	for _, row := range rows {
		botGRN, err := grn.Parse(row.BotGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "stored activation bot grn", errorx.KindInternal)
		}
		g, err := bot.ParseGeneration(row.Generation)
		if err != nil {
			return nil, errorx.Wrap(err, "stored generation", errorx.KindInternal)
		}
		out[botGRN] = g
	}
	return out, nil
}

func rowToAssignment(row db.BotAssignment) (*bot.Assignment, error) {
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "assignment bot grn", errorx.KindInternal)
	}
	assigneeGRN, err := grn.Parse(row.AssigneeGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "assignment assignee grn", errorx.KindInternal)
	}
	return &bot.Assignment{
		Bot:       botGRN,
		Assignee:  assigneeGRN,
		Epoch:     int(row.Epoch),
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}, nil
}
