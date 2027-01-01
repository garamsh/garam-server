package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// StopByThemselves tells the runs that nobody's turn began to stop, in
// tx: those of bot, or with a zero bot those of every bot of org.
func StopByThemselves(ctx context.Context, tx pgx.Tx, org, bot grn.GRN) error {
	q := db.New(tx)
	// What no process began is not lost: its rows wait again, and are
	// told of once the switch is on.
	unbegun, err := q.LockUnbegunByThemselves(ctx, db.LockUnbegunByThemselvesParams{OrgGrn: org.String(), BotGrn: oneBot(bot)})
	if err != nil {
		return pgxerr.Classify(err, "read the turns that did not begin", nil, nil)
	}
	for _, turn := range unbegun {
		if err := takeBack(ctx, q, turn.ID); err != nil {
			return err
		}
	}
	if err := q.StopTurnsByThemselves(ctx, db.StopTurnsByThemselvesParams{OrgGrn: org.String(), BotGrn: oneBot(bot)}); err != nil {
		return pgxerr.Classify(err, "stop the turns of bots", nil, nil)
	}
	err = q.StopRunsByThemselves(ctx, db.StopRunsByThemselvesParams{OrgGrn: org.String(), BotGrn: oneBot(bot)})
	return pgxerr.Classify(err, "stop the runs of bots", nil, nil)
}

// CountByThemselves counts what StopByThemselves would tell.
func CountByThemselves(ctx context.Context, q db.DBTX, org, bot grn.GRN) (int, error) {
	n, err := db.New(q).CountRunsByThemselves(ctx, db.CountRunsByThemselvesParams{OrgGrn: org.String(), BotGrn: oneBot(bot)})
	return int(n), pgxerr.Classify(err, "count the runs of bots", nil, nil)
}

func oneBot(bot grn.GRN) pgtype.Text {
	if bot.IsZero() {
		return pgtype.Text{}
	}
	return pgtype.Text{String: bot.String(), Valid: true}
}
