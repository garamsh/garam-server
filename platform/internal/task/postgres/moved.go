package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// TasksMoved reports whether the tasks of org are here.
func (s *Store) TasksMoved(ctx context.Context, t pgx.Tx, org grn.GRN) (bool, error) {
	moved, err := db.New(t).TasksMoved(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return moved == true, pgxerr.Classify(err, "read whether tasks are moved", nil, nil)
}
