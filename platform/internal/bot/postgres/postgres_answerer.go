package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// Answerer is who bot_answerers names for the bot, or the zero GRN
// (ADR-0477 decision 5). The owner of an active registration answers with
// no row, which this does not say.
func Answerer(ctx context.Context, tx pgx.Tx, org, bot grn.GRN) (grn.GRN, error) {
	person, err := db.New(tx).GetAnswerer(ctx, db.GetAnswererParams{OrgGrn: org.String(), BotGrn: bot.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return grn.GRN{}, nil
	}
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "read who answers for a bot", nil, nil)
	}
	return grn.Parse(person)
}

// SetAnswerer names who answers for the bot, for its connectors and its
// email, in the caller's transaction, where the caller has held the person
// to be an active member.
func SetAnswerer(ctx context.Context, tx pgx.Tx, org, bot, person grn.GRN) error {
	err := db.New(tx).SetAnswerer(ctx, db.SetAnswererParams{
		OrgGrn: org.String(), BotGrn: bot.String(), PersonGrn: person.String(),
	})
	return pgxerr.Classify(err, "name who answers for a bot", nil, nil)
}
