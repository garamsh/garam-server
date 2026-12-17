package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Compile-time check that ExecutionStore satisfies bot.SupervisorTokenStore.
var _ bot.SupervisorTokenStore = (*ExecutionStore)(nil)

func (s *ExecutionStore) SupervisorCredentialHolder(ctx context.Context, credentialHash string) (bot.SupervisorCredentialHolder, error) {
	row, err := s.q.GetSupervisorCredentialHolder(ctx, credentialHash)
	if err != nil {
		return bot.SupervisorCredentialHolder{}, storageError(err, "read supervisor credential", bot.ErrSupervisorCredentialInvalid, nil)
	}
	g, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return bot.SupervisorCredentialHolder{}, errorx.Wrap(err, "stored supervisor grn", errorx.KindInternal)
	}
	return bot.SupervisorCredentialHolder{ID: row.ID, Supervisor: g}, nil
}

// RecordSupervisorToken holds the credential issuance's row while it
// records and trims, so two exchanges at once stay inside the bound;
// finding no row is a re-issue or a revocation committed meanwhile.
func (s *ExecutionStore) RecordSupervisorToken(ctx context.Context, holder bot.SupervisorCredentialHolder, t *bot.SupervisorToken) error {
	return s.inExecutionTx(ctx, "record supervisor token", func(q *db.Queries) error {
		if _, err := q.LockSupervisorCredential(ctx, holder.ID); err != nil {
			return storageError(err, "hold supervisor credential", bot.ErrSupervisorCredentialInvalid, nil)
		}
		if err := q.RecordSupervisorToken(ctx, db.RecordSupervisorTokenParams{
			TokenHash: t.Hash(), CredentialID: holder.ID, IssuedAt: pgxtype.Timestamptz(t.IssuedAt), ExpiresAt: pgxtype.Timestamptz(t.ExpiresAt),
		}); err != nil {
			return storageError(err, "record supervisor token", nil, nil)
		}
		return storageError(q.TrimSupervisorTokens(ctx, db.TrimSupervisorTokensParams{
			CredentialID: holder.ID, Keep: bot.LiveSupervisorTokensPerCredential,
		}), "trim supervisor tokens", nil, nil)
	})
}

// ResolveSupervisorToken answers what a live token names. The statement
// joins a registration that has not ended and filters on expiry, so a
// revocation, a replacement, a re-issue and an expiry are one answer:
// none.
func (s *ExecutionStore) ResolveSupervisorToken(ctx context.Context, tokenHash string) (bot.SupervisorTokenHolder, error) {
	row, err := s.q.ResolveSupervisorToken(ctx, tokenHash)
	if err != nil {
		return bot.SupervisorTokenHolder{}, storageError(err, "resolve supervisor token", bot.ErrSupervisorTokenInvalid, nil)
	}
	g, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return bot.SupervisorTokenHolder{}, errorx.Wrap(err, "stored supervisor grn", errorx.KindInternal)
	}
	return bot.SupervisorTokenHolder{Supervisor: g, IssuedAt: row.IssuedAt.Time, ExpiresAt: row.ExpiresAt.Time}, nil
}
