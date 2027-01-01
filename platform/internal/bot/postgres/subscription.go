package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

// OnSubscriptionIn reports, in tx, whether the declaration of org's
// cluster's bot reaches its model by a person's subscription. A bot no
// cluster declares is not one. Only a sealed declaration is opened,
// with keys, which takes a second connection.
func OnSubscriptionIn(ctx context.Context, tx pgx.Tx, keys sealedtext.KeySpace, org, of grn.GRN) (bool, error) {
	d, err := db.New(tx).DeclarationOfBot(ctx, db.DeclarationOfBotParams{OrgGrn: org.String(), BotGrn: of.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, pgxerr.Classify(err, "read a bot's declaration", nil, nil)
	}
	declared := json.RawMessage(d.Object)
	if d.KeyVersion > 0 {
		err = keys.WithSpaceKeys(ctx, "read how a bot reaches its model", func(_ pgx.Tx, opening seal.Keys) (err error) {
			declared, err = object(ctx, opening, d)
			return err
		})
		if err != nil {
			return false, err
		}
	}
	return bot.OnSubscription(declared), nil
}
