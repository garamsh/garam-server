package asking

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// Runs answers who asked in a run.
type Runs interface {
	Askers(ctx context.Context, id string) ([]string, error)
}

// Members answers the membership a person has now.
type Members interface {
	GetMember(ctx context.Context, org, user grn.GRN) (*org.Membership, error)
}

// Bots answers a registered bot.
type Bots interface {
	Get(ctx context.Context, bot grn.GRN) (*registration.Bot, error)
}

// Resolver reads who asked in a run. One that reads nothing leaves every
// run with nobody, which is allowed nothing they would bound.
type Resolver struct {
	Runs    Runs
	Members Members
	Bots    Bots
}

// errUnheld is a request that has no place for its run, so who asked
// could not bound it.
var errUnheld = errorx.New(errorx.KindInternal, "a request of a run that is not held to who asked")

// Enter has the request be made in standing, a run of bot. An owner's
// own turn is its owner's, whom the bot is asked with already.
func (r Resolver) Enter(ctx context.Context, bot grn.GRN, standing botrun.Standing) error {
	if standing.ID == "" || standing.Kind == botrun.KindOwner {
		return nil
	}
	at := of(ctx)
	if at == nil {
		return errUnheld
	}
	entered := &run{bot: bot, byItself: standing.Kind.ByItself(), nobody: true}
	at.run = entered
	if r.Runs == nil || r.Members == nil {
		return nil
	}
	askers, err := r.Runs.Askers(ctx, standing.ID)
	if err != nil || len(askers) == 0 {
		return err
	}
	parties := make([]party, 0, len(askers))
	for _, asker := range askers {
		who, err := grn.Parse(asker)
		if err != nil {
			return nil
		}
		if who == bot {
			continue
		}
		p, ok, err := r.party(ctx, orgOf(bot), who)
		if err != nil || !ok {
			return err
		}
		parties = append(parties, p)
	}
	entered.parties, entered.nobody = parties, false
	return nil
}

func orgOf(bot grn.GRN) grn.GRN { return grn.Org(bot.Organization) }

// party is who as the policy service is asked about them: a person who is
// active in the organization, a bot of it with the owner it has, who is
// active too, or a bot nobody owns.
func (r Resolver) party(ctx context.Context, in, who grn.GRN) (party, bool, error) {
	switch {
	case who.ServiceType == user.ServiceType:
		ok, err := r.active(ctx, in, who)
		return party{subject: who}, ok, err
	case who.ServiceType != registration.ServiceType:
		return party{}, false, nil
	case r.Bots == nil:
		return party{}, false, nil
	}
	held, err := r.Bots.Get(ctx, who)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return party{subject: who}, true, nil
	}
	if err != nil || held.State != registration.StateActive {
		return party{}, false, err
	}
	ok, err := r.active(ctx, in, held.Owner)
	return party{subject: held.Owner, actor: who}, ok, err
}

func (r Resolver) active(ctx context.Context, in, who grn.GRN) (bool, error) {
	m, err := r.Members.GetMember(ctx, in, who)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.SuspendedAt == nil, nil
}
