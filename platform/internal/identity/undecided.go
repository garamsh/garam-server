package identity

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PlacedBots answers the instance the live declaration of an
// organization's bot is placed on, or a not-found error where none is;
// the bot store is one.
type PlacedBots interface {
	BotPlace(ctx context.Context, bot grn.GRN) (grn.GRN, error)
}

// WithPlacedBots has the issuer read declared bots from placed. An
// issuer given none answers every declared bot unavailable.
func WithPlacedBots(placed PlacedBots) Option {
	return func(i *Issuer) { i.placed = placed }
}

// Undecided is the error of the question q that err kept from being
// decided, as [policydecision.Undecided] answers it, but for a refusal
// of the bot as not its subject's. The policy service hears of a bot
// after garam holds it, so where garam's own records say the bot still
// acts for the subject the service is behind them: that is unavailable,
// which a caller asks again after. Where they do not, as for a bot
// whose declaration was deleted, the refusal stands.
func (i *Issuer) Undecided(ctx context.Context, q policydecision.Question, err error) error {
	if i == nil || !errors.Is(err, policydecision.ErrActorNotSubjects) {
		return policydecision.Undecided(err)
	}
	acts, readErr := i.actsFor(ctx, q.Actor, q.Subject)
	switch {
	case readErr != nil:
		return errorx.Wrap(readErr, "read whom the refused bot acts for", errorx.KindUnavailable)
	case acts:
		return errorx.Wrap(err, "the policy service does not hold the bot yet", errorx.KindUnavailable)
	}
	return policydecision.ErrActorNotSubjects
}

// actsFor reports whether garam's records say bot acts for owner now:
// for an organization that it is its declared bot, and for a person
// what [Issuer.RegisteredOwner] reads.
func (i *Issuer) actsFor(ctx context.Context, bot, owner grn.GRN) (bool, error) {
	var current grn.GRN
	var err error
	if owner.ServiceType == grn.ServiceTypeOrg {
		current, _, err = i.declared(ctx, bot)
	} else {
		current, err = i.RegisteredOwner(ctx, bot)
	}
	if errors.Is(err, ErrNotDelegable) || errors.Is(err, ErrBotSwitchedOff) {
		return false, nil
	}
	return err == nil && current == owner, err
}
