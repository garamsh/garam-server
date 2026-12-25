package cli

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam-server/platform/internal/account"
	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// accountsErasedEvery is how often `serve api` looks for accounts past the
// date they are erased on (garam ADR-0420).
const accountsErasedEvery = time.Minute

// eraseAccounts starts erasing the accounts that are due, until ctx is
// done.
func eraseAccounts(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, registry prometheus.Registerer) error {
	stuck := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "garam_account_deletions_stuck",
		Help: "Accounts past the date they are erased on that could not be erased.",
	})
	if err := registry.Register(stuck); err != nil {
		return errorx.Wrap(err, "register the stuck deletions gauge", errorx.KindInternal)
	}
	go account.NewErasing(accountpg.New(pool),
		func(n int) { stuck.Set(float64(n)) },
		func(who grn.GRN, err error) {
			logger.ErrorContext(ctx, "account not erased", slog.String("user_id", who.String()), slog.String("error", err.Error()))
		}, time.Now).Run(ctx, accountsErasedEvery)
	return nil
}
