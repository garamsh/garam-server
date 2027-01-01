package cli

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/api"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	orgservicepg "github.com/garamsh/garam-server/platform/internal/orgservice/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// newErasures asks every service this program knows to erase. A service
// added to it is added here.
func newErasures(pool *pgxpool.Pool, logger *slog.Logger) *orgservicepg.Erasures {
	return orgservicepg.NewErasures(pool, map[string]orgservice.Erasure{
		orgservice.Cowork: documentpg.New(pool, nil, nil),
	}, func(service string, subject grn.GRN, err error) {
		logger.Error("a service did not erase", slog.String("service", service),
			slog.String("subject", subject.String()), slog.String("error", err.Error()))
	})
}

// finishOrgErasing goes on, every minute until ctx ends, with the
// deletions of organizations that a request did not finish.
func finishOrgErasing(ctx context.Context, srv *api.Server, logger *slog.Logger) {
	tick := time.NewTicker(accountsErasedEvery)
	defer tick.Stop()
	for {
		if err := srv.FinishErasing(ctx); err != nil && ctx.Err() == nil {
			logger.ErrorContext(ctx, "organization not erased", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
