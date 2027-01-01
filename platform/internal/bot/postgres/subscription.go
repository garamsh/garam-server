package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// OnSubscriptionIn reports, in tx, whether the declaration of org's
// cluster's bot reaches its model by a person's subscription. keys are
// tx's own. A bot no cluster declares is ErrDeclarationNotFound, and a
// declaration that does not read is an error too.
func OnSubscriptionIn(ctx context.Context, tx pgx.Tx, keys seal.Keys, org, of grn.GRN) (bool, error) {
	d, err := db.New(tx).DeclarationOfBot(ctx, db.DeclarationOfBotParams{OrgGrn: org.String(), BotGrn: of.String()})
	if err != nil {
		return false, pgxerr.Classify(err, "read a bot's declaration", bot.ErrDeclarationNotFound, nil)
	}
	declared, err := object(ctx, keys, d)
	if err != nil {
		return false, err
	}
	return bot.ReadSubscription(declared)
}
