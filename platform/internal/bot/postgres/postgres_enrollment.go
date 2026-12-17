package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func (s *ExecutionStore) CreateManaged(ctx context.Context, c bot.ManagedCreation) (*bot.ManagedCreation, bool, error) {
	err := s.inExecutionTx(ctx, "create managed bot", func(q *db.Queries) error {
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		return createManaged(ctx, q, &c, now)
	})
	if errorx.IsKind(err, errorx.KindAlreadyExists) {
		// A unique key refused the write, so this one wrote nothing:
		// a concurrent creation committed first. Under the same
		// reference, audience, request and controller it is the same
		// creation; anything else conflicts.
		prior, err := s.GetManagedCreationByReference(ctx, c.OperationRef)
		if err != nil {
			return nil, false, err
		}
		if prior == nil || prior.Audience != c.Audience || prior.RequestID != c.RequestID || prior.Controller != c.Controller {
			return nil, false, bot.ErrCreationConflict
		}
		return prior, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &c, true, nil
}

func (s *ExecutionStore) GetManagedCreation(ctx context.Context, botGRN grn.GRN) (*bot.ManagedCreation, error) {
	row, err := s.q.GetManagedCreation(ctx, botGRN.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err, "read managed creation", nil, nil)
	}
	return creationOf(row)
}

func (s *ExecutionStore) GetManagedCreationByReference(ctx context.Context, ref string) (*bot.ManagedCreation, error) {
	row, err := s.q.GetManagedCreationByReference(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err, "read managed creation", nil, nil)
	}
	return creationOf(row)
}

// creationOf reads a stored creation back. A value that no longer
// parses is data corruption, hence internal.
func creationOf(row db.BotManagedCreation) (*bot.ManagedCreation, error) {
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored managed bot", errorx.KindInternal)
	}
	audience, err := grn.Parse(row.AudienceGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored managed creation audience", errorx.KindInternal)
	}
	controller, err := grn.Parse(row.ControllerGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored managed creation controller", errorx.KindInternal)
	}
	return &bot.ManagedCreation{
		Bot:          botGRN,
		Audience:     audience,
		Controller:   controller,
		RequestID:    bot.RequestID(row.RequestID),
		OperationRef: row.OperationRef,
		Epoch:        int(row.Epoch),
		Lineage:      bot.Lineage(row.Lineage.Bytes),
		Name:         storedName(row.Name),
	}, nil
}
