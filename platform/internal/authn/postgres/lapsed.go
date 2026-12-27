package postgres

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/authn/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// ForgetLapsed deletes, every every until ctx ends, what bounds no attempt
// any more, as the next attempt does: the addresses people asked from are
// kept no longer where nobody asks again.
func ForgetLapsed(ctx context.Context, pool *pgxpool.Pool, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := PruneLapsed(ctx, pool); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "lapsed attempts were not deleted", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// PruneLapsed deletes the codes past the day they are counted in, the
// attempts to sign in and to sign up that lapsed, and what was held for a
// few minutes after a sign-in.
func PruneLapsed(ctx context.Context, pool *pgxpool.Pool) error {
	q := db.New(pool)
	for _, prune := range []func(context.Context) error{q.PruneEmailCodes, q.PruneSignUpAttempts, q.PrunePasswordAttempts,
		q.PruneHeldSignIns, q.PruneSignInGrants} {
		if err := prune(ctx); err != nil {
			return pgxerr.Classify(err, "delete lapsed attempts", nil, nil)
		}
	}
	return nil
}
