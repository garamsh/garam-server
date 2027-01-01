package identity

import (
	"context"
	"errors"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithRuns has the issuer read the runs of the bots of organizations
// (ADR-0475 decision 3). An issuer given none answers no bot of an
// organization: it could not tell a place that names its runs.
func WithRuns(runs botrun.Runs) Option {
	return func(i *Issuer) { i.runs = runs }
}

// errNoRuns is an issuer built without [WithRuns] asked for a bot of an
// organization.
var errNoRuns = errorx.New(errorx.KindUnavailable, "identity: no run of a bot is read here")

// checkRun answers nil where a token may be issued for d's run: it is
// the bot's, of the place that asks, and stands. A run nobody wrote the
// turn of is given a token for garam's own audience alone: garam asks of
// each who asked for it, and no other service is registered as sending
// the run with its question. The place is kept as one that names its
// runs, and from then on a d that names none is [botrun.ErrNone].
func (i *Issuer) checkRun(ctx context.Context, d Delegation) error {
	if d.Bot.Organization == grn.RootOwner {
		if d.BotRun != "" {
			return botrun.ErrOver
		}
		return nil
	}
	at, err := placeOf(d.ClientID, d.SessionID)
	if err != nil {
		return err
	}
	run, err := i.runAt(ctx, d.BotRun, d.Bot, at)
	switch {
	case errors.Is(err, botrun.ErrNone) && d.forProcess(i.issuer):
		return nil
	case err != nil:
		return err
	case d.BotRun == "":
		return nil
	case run.Kind.ByItself() && d.Audience != i.issuer:
		return ErrInvalidTarget
	}
	return i.runs.Named(ctx, at)
}

// forProcess reports whether d is the token that what runs a bot asks
// for while it has no run: a cluster bot's process to poll, report and
// reply, and a desktop's hub to read the bot's mail and report its
// presence. It is for garam's own audience and the one action of those
// routes. What it opens beside them is decided as it is accepted.
func (d Delegation) forProcess(garam string) bool {
	return d.Audience == garam && slices.Equal(d.Scope, []string{message.ActionSend})
}

// readRun answers the run a token names, read now.
func (i *Issuer) readRun(ctx context.Context, a Accepted) (botrun.Standing, error) {
	if a.Bot.Organization == grn.RootOwner {
		return botrun.Standing{}, nil
	}
	at, err := placeOf(a.ClientID, a.SessionID)
	if err != nil {
		return botrun.Standing{}, err
	}
	return i.runAt(ctx, a.BotRun, a.Bot, at)
}

// askedOf has the request of a's run be asked of who asked in it as well
// (ADR-0475 decision 6).
func (i *Issuer) askedOf(ctx context.Context, a Accepted) error {
	who := asking.Resolver{Runs: i.runs}
	if i.botOwners != nil {
		who.Members, who.Bots = i.botOwners.members, i.botOwners.registrations
	}
	return who.Enter(ctx, a.Bot, a.Standing)
}

// runAt answers the run id of bot at the place, [botrun.ErrOver] where it
// does not stand, and [botrun.ErrNone] where id is empty and the place
// names its runs.
func (i *Issuer) runAt(ctx context.Context, id string, bot grn.GRN, at botrun.Place) (botrun.Standing, error) {
	if i.runs == nil {
		return botrun.Standing{}, errNoRuns
	}
	if id != "" {
		return i.runs.Standing(ctx, id, bot, at)
	}
	names, err := i.runs.Names(ctx, at)
	if err == nil && names {
		err = botrun.ErrNone
	}
	return botrun.Standing{}, err
}

// placeOf is where the token of the device clientID with the session
// sessionID, empty for a cluster's, is asked from.
func placeOf(clientID, sessionID string) (botrun.Place, error) {
	if sessionID != "" {
		return botrun.Place{Session: sessionID}, nil
	}
	instance, err := grn.Parse(clientID)
	if err != nil {
		return botrun.Place{}, ErrDelegationRefused
	}
	return botrun.Place{Instance: instance}, nil
}
