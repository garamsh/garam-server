package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/registration/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// Seated is what a bot in a seat is registered with. A seat's own store
// writes it, in the transaction that fills the seat and under the
// organization's lock (ADR-0393 decision 3).
type Seated struct {
	Organization grn.GRN
	Owner        grn.GRN
	Seat         grn.GRN
	// Bot is the registration an application of before is, or zero, where
	// a new one is made.
	Bot       grn.GRN
	Terms     SeatedTerms
	Isolation registration.Isolation
	// AI is nil where the PC did not tell it.
	AI *registration.AI
}

// SeatedTerms is one version of a seat's terms, as a registration keeps
// them.
type SeatedTerms struct {
	Version int
	Name    string
	Job     string
	// Soul is what the version says, opened.
	Soul string
}

// Room refuses owner another bot, request or application in the
// organization past the bounds. A caller holds the organization's lock.
func Room(ctx context.Context, tx pgx.Tx, org, owner grn.GRN) error {
	return room(ctx, db.New(tx), org, owner)
}

func room(ctx context.Context, q *db.Queries, org, owner grn.GRN) error {
	held, err := q.CountHeld(ctx, db.CountHeldParams{OrgGrn: org.String(), OwnerGrn: owner.String()})
	if err != nil {
		return pgxerr.Classify(err, "count registrations", nil, nil)
	}
	if int(held.Open) >= registration.MaxOpen || int(held.Total) >= registration.MaxRecords {
		return registration.ErrTooManyRegistrations
	}
	return nil
}

// Seat registers the bot of a seat, active, and answers its GRN.
func Seat(ctx context.Context, tx pgx.Tx, keys seal.Keys, in Seated) (grn.GRN, error) {
	q, bot := db.New(tx), in.Bot
	if bot == (grn.GRN{}) {
		var err error
		if bot, err = freeBot(ctx, q, in.Organization); err != nil {
			return grn.GRN{}, err
		}
	}
	soul, err := sealedtext.Word(ctx, keys, InstructionsAt(in.Organization.String(), bot.String()), in.Terms.Soul)
	if err != nil {
		return grn.GRN{}, err
	}
	p := db.PutSeatedBotParams{
		Grn: bot.String(), OrgGrn: in.Organization.String(), OwnerGrn: in.Owner.String(), Name: in.Terms.Name,
		Isolation: text(string(in.Isolation)), Soul: text(soul.Plain), SoulSealed: soul.Sealed, KeyVersion: soul.Version, SoulVersion: version(in.Terms.Version),
		Job: in.Terms.Job, SeatGrn: text(in.Seat.String()),
	}
	if in.AI != nil {
		p.Engine, p.Company, p.Model = text(in.AI.Engine), optionalText(in.AI.Company), optionalText(in.AI.Model)
	}
	_, err = q.PutSeatedBot(ctx, p)
	return bot, pgxerr.Classify(err, "register the bot of a seat", registration.ErrWrongState, nil)
}

// Retell gives the bot in a seat the terms its owner accepted.
func Retell(ctx context.Context, tx pgx.Tx, keys seal.Keys, bot grn.GRN, t SeatedTerms) error {
	soul, err := sealedtext.Word(ctx, keys, InstructionsAt(orgOf(bot).String(), bot.String()), t.Soul)
	if err != nil {
		return err
	}
	return pgxerr.Classify(db.New(tx).RetellSeatedBot(ctx, db.RetellSeatedBotParams{
		Name: t.Name, Soul: text(soul.Plain), SoulSealed: soul.Sealed, KeyVersion: soul.Version, SoulVersion: version(t.Version), Job: t.Job, Grn: bot.String(),
	}), "change the terms of a bot in its seat", nil, nil)
}

// End ends the registration of a bot that left its seat, or of an
// application of before that is over.
func End(ctx context.Context, tx pgx.Tx, bot grn.GRN) error {
	return pgxerr.Classify(db.New(tx).EndRegisteredBot(ctx, bot.String()), "end registration", nil, nil)
}

func version(v int) pgtype.Int4 { return pgtype.Int4{Int32: int32(v), Valid: true} }
