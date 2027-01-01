package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// HoldsOrigin implements task.Repository.
func (s *Store) HoldsOrigin(ctx context.Context, org grn.GRN, who string, o rules.Origin) (bool, error) {
	ask := db.HoldsMessageOriginParams{Kind: string(o.Kind), OrgGrn: org.String(), Who: who, Named: o.ID}
	if id, err := uuid.Parse(o.ID); err == nil {
		ask.ID = uid(id)
	}
	var held bool
	err := s.keys.WithPages(ctx, "read what a task is made from", func(tx pgx.Tx, _ seal.PageKeys) error {
		var err error
		held, err = db.New(tx).HoldsMessageOrigin(ctx, ask)
		return pgxerr.Classify(err, "read what a task is made from", nil, nil)
	})
	return held, err
}
