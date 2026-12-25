package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam-server/platform/internal/user/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// HoldOpen keeps the deletion of who's account from being asked for until
// tx ends, or answers user.ErrAccountClosing where it was. A write that
// joins or makes something for who calls it before it writes, so that of
// it and a request at the same time one sees the other. in is the
// organization the write is in, where there is one: it is held first,
// since the request holds a person's organizations before their account.
// Nothing is said of a user who is not there.
func HoldOpen(ctx context.Context, tx pgx.Tx, who grn.GRN, in ...grn.GRN) error {
	q := db.New(tx)
	for _, org := range in {
		if err := q.KeepOrg(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "hold the organization", nil, nil)
		}
	}
	closing, err := q.HoldOpen(ctx, who.String())
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return pgxerr.Classify(err, "hold the account", nil, nil)
	case closing:
		return user.ErrAccountClosing
	}
	return nil
}
