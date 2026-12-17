package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Compile-time checks that ExecutionStore satisfies AccessTokenStore and
// ShownTokenReader.
var (
	_ bot.AccessTokenStore = (*ExecutionStore)(nil)
	_ bot.ShownTokenReader = (*ExecutionStore)(nil)
)

// MintAccessToken holds the bot's execution row FOR SHARE, reads the
// assignment after it, decides, and records the token
// with the epoch and lineage it read, in one transaction. A
// reassignment or recovery committing after the read waits for the
// mint; one committing before it is what the mint is decided on.
//
// It records the token before deleting any, so the audience's
// registration, which the insert's foreign key holds, is waited on
// holding no token another transaction could want; the trim after it
// is the one statement that waits on tokens (#1434).
func (s *ExecutionStore) MintAccessToken(ctx context.Context, caller grn.GRN, t *bot.AccessToken) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.q.WithTx(tx)
	lineage, err := q.ShareBotLineage(ctx, t.Bot.String())
	if err != nil {
		return pgxerr.Classify(err, "bot execution", bot.ErrNotAssigned, nil)
	}
	assignment, err := q.GetBotAssignment(ctx, t.Bot.String())
	if err != nil {
		return pgxerr.Classify(err, "bot assignment", bot.ErrNotAssigned, nil)
	}
	if assignment.AssigneeGrn != caller.String() {
		return bot.ErrNotAssigned
	}
	if !lineage.Valid {
		return bot.ErrIssuedByLifecycle
	}

	t.Assignee = caller
	t.Epoch = int(assignment.Epoch)
	current := bot.Lineage(uuid.UUID(lineage.Bytes))
	t.Lineage = &current
	audience := pgtype.Text{}
	if t.Audience != nil {
		audience = pgtype.Text{String: t.Audience.String(), Valid: true}
	}
	if err := q.RecordBotAccessToken(ctx, db.RecordBotAccessTokenParams{
		TokenHash:   t.Hash(),
		Serial:      t.Serial(),
		BotGrn:      t.Bot.String(),
		AssigneeGrn: caller.String(),
		Epoch:       assignment.Epoch,
		Lineage:     lineage,
		AudienceGrn: audience,
		IssuedAt:    pgxtype.Timestamptz(t.IssuedAt),
		ExpiresAt:   pgxtype.Timestamptz(t.ExpiresAt),
	}); err != nil {
		// The execution row is held, so the one key a missing row can
		// refuse here is the audience's: a hosted operator deleted
		// since the service read its registration.
		return pgxerr.Classify(err, "record bot access token", bot.ErrAccessTokenAudience, nil)
	}
	if err := q.TrimBotAccessTokens(ctx, db.TrimBotAccessTokensParams{
		BotGrn: t.Bot.String(), AudienceGrn: audience,
		KeepPerAudience: bot.LiveAccessTokensPerAudience, KeepInAll: bot.LiveAccessTokensPerBot,
	}); err != nil {
		return pgxerr.Classify(err, "trim bot access tokens", nil, nil)
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit")
	}
	return nil
}

// AccessTokenShownTo reads the token's row alone, by its hash and the
// audience it was minted to be shown to.
func (s *ExecutionStore) AccessTokenShownTo(ctx context.Context, tokenHash string, audience grn.GRN) (bot.AccessTokenHolder, error) {
	row, err := s.q.GetBotAccessTokenShownTo(ctx, db.GetBotAccessTokenShownToParams{
		TokenHash: tokenHash, CallerGrn: pgtype.Text{String: audience.String(), Valid: true},
	})
	if err != nil {
		return bot.AccessTokenHolder{}, pgxerr.Classify(err, "bot access token shown to an audience", bot.ErrTokenNotProven, nil)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return bot.AccessTokenHolder{}, errorx.Wrap(err, "stored bot grn", errorx.KindInternal)
	}
	holder := bot.AccessTokenHolder{Bot: botGRN, Serial: row.Serial, IssuedAt: row.IssuedAt.Time, ExpiresAt: row.ExpiresAt.Time}
	if row.AudienceGrn.Valid {
		holder.Audience = &audience
	}
	return holder, nil
}

// ResolveAccessToken answers what a live token names. The statement
// joins the current assignment and execution, so a reassignment, a
// recovery, a deleted bot and an expiry are one answer: none.
func (s *ExecutionStore) ResolveAccessToken(ctx context.Context, tokenHash string) (bot.AccessTokenHolder, error) {
	row, err := s.q.ResolveBotAccessToken(ctx, tokenHash)
	if err != nil {
		return bot.AccessTokenHolder{}, pgxerr.Classify(err, "resolve bot access token", bot.ErrAccessTokenInvalid, nil)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return bot.AccessTokenHolder{}, errorx.Wrap(err, "stored bot grn", errorx.KindInternal)
	}
	holder := bot.AccessTokenHolder{Bot: botGRN, Serial: row.Serial,
		IssuedAt: row.IssuedAt.Time, ExpiresAt: row.ExpiresAt.Time}
	if row.AudienceGrn.Valid {
		audience, err := grn.Parse(row.AudienceGrn.String)
		if err != nil {
			return bot.AccessTokenHolder{}, errorx.Wrap(err, "stored audience grn", errorx.KindInternal)
		}
		holder.Audience = &audience
	}
	return holder, nil
}
