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

// WithPlacedBots has the issuer read a declared bot's declaration where
// the policy service refuses the bot ([Issuer.Undecided]).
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
// what [Issuer.OwnerOf] reads, and for an organization's declared bot,
// which has no record there, that its declaration is live.
func (i *Issuer) actsFor(ctx context.Context, bot, owner grn.GRN) (bool, error) {
	current, err := i.OwnerOf(ctx, bot)
	switch {
	case errors.Is(err, ErrNotDelegable), errors.Is(err, ErrBotSwitchedOff):
		return false, nil
	case err != nil:
		return false, err
	case current != owner:
		return false, nil
	case owner.ServiceType != grn.ServiceTypeOrg:
		return true, nil
	case i.placed == nil:
		return false, errorx.New(errorx.KindUnavailable, "identity: no declaration of a bot is read here")
	}
	_, err = i.placed.BotPlace(ctx, bot)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return false, nil
	}
	return err == nil, err
}
