package asking

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"

	"github.com/garamsh/garam-server/platform/internal/botrun"
)

// Runs answers who asked in a run of a bot of org.
type Runs interface {
	Asked(ctx context.Context, id string, org, bot grn.GRN) ([]botrun.Asker, error)
}

// Resolver reads who asked in a run. One with no runs names nobody.
type Resolver struct{ Runs Runs }

var (
	// errUnheld is a request that has no place for its run, so who asked
	// could not bound it.
	errUnheld = errorx.New(errorx.KindInternal, "a request of a run that is not held to who asked")
	// errUnnamed refuses a run nobody wrote the turn of whose askers
	// cannot all be named (ADR-0475 decision 6): what the policy service
	// is not asked about is closed with what it is.
	errUnnamed = errorx.New(errorx.KindPermissionDenied, "who asked for the bot's run cannot all be named")
)

// Enter has the request be made in standing, a run of bot.
//
// A chat turn's askers bound what manages an organization alone, so they
// are read once the request is known to manage. An owner's own turn is
// its owner's, whom the bot is asked with already, until somebody else
// asked in it.
func (r Resolver) Enter(ctx context.Context, bot grn.GRN, standing botrun.Standing) error {
	if standing.ID == "" {
		return nil
	}
	at := of(ctx)
	if at == nil {
		return errUnheld
	}
	entered := &run{bot: bot, byItself: standing.Kind.ByItself(), task: standing.Task, nobody: true}
	at.run = entered
	if standing.Kind == botrun.KindChat {
		entered.read = func(ctx context.Context) error {
			asked, err := r.asked(ctx, standing.ID, bot)
			if err == nil {
				entered.name(asked)
			}
			return err
		}
		if at.manages {
			return entered.load(ctx)
		}
		return nil
	}
	asked, err := r.asked(ctx, standing.ID, bot)
	if err != nil {
		return err
	}
	if standing.Kind == botrun.KindOwner {
		if !outsider(asked, bot) {
			at.run = nil
			return nil
		}
		entered.byItself = true
	}
	entered.name(asked)
	if entered.nobody && entered.byItself {
		return errUnnamed
	}
	return nil
}

func (r Resolver) asked(ctx context.Context, id string, bot grn.GRN) ([]botrun.Asker, error) {
	if r.Runs == nil {
		return nil, nil
	}
	return r.Runs.Asked(ctx, id, grn.Org(bot.Organization), bot)
}

// outsider reports that somebody beside bot and its owner asked.
func outsider(asked []botrun.Asker, bot grn.GRN) bool {
	for _, a := range asked {
		if !a.Owns && a.Who != bot.String() {
			return true
		}
	}
	return false
}

// name takes who asked. The run stays one of nobody where one of them
// cannot be named, or none but the bot itself asked.
func (r *run) name(asked []botrun.Asker) {
	r.outsider = outsider(asked, r.bot)
	parties := make([]party, 0, len(asked))
	for _, a := range asked {
		if a.Who == r.bot.String() {
			continue
		}
		subject, err := grn.Parse(a.Subject)
		if err != nil {
			return
		}
		p := party{subject: subject}
		if a.Actor != "" {
			if p.actor, err = grn.Parse(a.Actor); err != nil {
				return
			}
		}
		parties = append(parties, p)
	}
	if len(parties) == 0 {
		return
	}
	r.parties, r.nobody = parties, false
}
