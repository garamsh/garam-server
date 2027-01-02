package givenwork

import (
	"cmp"
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/grn"
)

// DeskRuns are the runs of the bots on computers, as they are kept.
type DeskRuns interface {
	Made(ctx context.Context, b botrun.Beginning) (botrun.Standing, bool, error)
	Before(ctx context.Context, b botrun.Beginning) (botrun.Before, error)
	Begin(ctx context.Context, b botrun.Beginning) (botrun.Standing, error)
	Answered(ctx context.Context, b botrun.Beginning) (botrun.Answered, error)
	Follow(ctx context.Context, b botrun.Beginning, asked botrun.Answered) error
	GoOnFollowing(ctx context.Context, b botrun.Beginning, before botrun.Before) error
	SplitSource(ctx context.Context, b botrun.Beginning) ([]string, error)
	Split(ctx context.Context, b botrun.Beginning, asked []string) (string, error)
}

// DeskWork is what waits for those bots, as it is kept.
type DeskWork interface {
	Named(ctx context.Context, org, bot grn.GRN, rows []string) (botrun.Candidate, error)
	StartAt(ctx context.Context, b botrun.Beginning, c botrun.Candidate, l botrun.Limits) (string, error)
	GoOnAt(ctx context.Context, b botrun.Beginning, before botrun.Before, l botrun.Limits) (string, error)
	// FollowAt and GoOnFollowingAt are [DeskRuns.Follow] and
	// [DeskRuns.GoOnFollowing] of a run on a task, which must still be the
	// bot's work.
	FollowAt(ctx context.Context, b botrun.Beginning, asked botrun.Answered) error
	GoOnFollowingAt(ctx context.Context, b botrun.Beginning, before botrun.Before) error
}

// Desk starts a registered bot on what was given to it, when its
// computer asks (garam ADR-0481). Which of those who may give it work its
// owner takes work from is the computer's to judge.
type Desk struct {
	runs DeskRuns
	rule Service
}

// NewDesk constructs the service. A zero limit is the ADR's.
func NewDesk(runs DeskRuns, work interface {
	DeskWork
	Work
}, limits botrun.Limits) *Desk {
	return &Desk{runs: runs, rule: *New(nil, work, limits)}
}

// Begin makes the run b asks for, of rows, in place of one cut off or
// split from one, or answers the one the same request made. may is asked
// of who asked for rows, and still of who asked for a run gone on with or
// split from.
func (d *Desk) Begin(ctx context.Context, b botrun.Beginning, may, still May) (botrun.Standing, error) {
	if made, ok, err := d.runs.Made(ctx, b); err != nil || ok {
		return made, err
	}
	work := d.rule.work.(DeskWork)
	var err error
	switch {
	case b.SplitFrom != "":
		err = d.split(ctx, b, still)
	case b.After == "":
		err = d.start(ctx, work, b, may)
	default:
		var before botrun.Before
		before, err = d.runs.Before(ctx, b)
		switch {
		case err != nil:
		case before.OfCall:
			if err = d.ask(ctx, b, before.Askers, still); err == nil {
				if before.Task != "" {
					err = work.GoOnFollowingAt(ctx, b, before)
				} else {
					err = d.runs.GoOnFollowing(ctx, b, before)
				}
			}
		case before.Kind != botrun.KindGiven:
			return d.runs.Begin(ctx, b)
		default:
			err = d.goOn(ctx, work, b, before, still)
		}
	}
	// One sent twice at once finds its rows taken by the other.
	made, ok, madeErr := d.runs.Made(ctx, b)
	if ok {
		return made, nil
	}
	return botrun.Standing{}, cmp.Or(err, madeErr, errors.New("the run that was begun is not there"))
}

func (d *Desk) split(ctx context.Context, b botrun.Beginning, may May) error {
	who, err := d.runs.SplitSource(ctx, b)
	if err != nil {
		return err
	}
	if err := d.ask(ctx, b, who, may); err != nil {
		return err
	}
	_, err = d.runs.Split(ctx, b, who)
	return err
}

func (d *Desk) start(ctx context.Context, work DeskWork, b botrun.Beginning, may May) error {
	asked, err := d.runs.Answered(ctx, b)
	if err != nil {
		return err
	}
	if asked.Run != "" {
		if err := d.ask(ctx, b, asked.Askers, may); err != nil {
			return err
		}
		if asked.Task != "" {
			return work.FollowAt(ctx, b, asked)
		}
		return d.runs.Follow(ctx, b, asked)
	}
	c, err := work.Named(ctx, b.Org, b.Bot, b.Rows)
	if err != nil {
		return err
	}
	if err := d.ask(ctx, b, append(append([]string{}, c.Askers...), c.Also...), may); err != nil {
		return err
	}
	_, err = work.StartAt(ctx, b, c, d.rule.limits)
	d.rule.noteLimit(ctx, d.rule.work, c.Rows, err)
	// Another took the rows while who asked was being asked.
	if errors.Is(err, botrun.ErrState) {
		if _, now := work.Named(ctx, b.Org, b.Bot, b.Rows); errors.Is(now, botrun.ErrStarted) {
			return now
		}
	}
	return err
}

func (d *Desk) goOn(ctx context.Context, work DeskWork, b botrun.Beginning, before botrun.Before, may May) error {
	if err := d.ask(ctx, b, before.Askers, may); err != nil {
		return err
	}
	_, err := work.GoOnAt(ctx, b, before, d.rule.limits)
	return err
}

// ask is botrun.ErrNoAsker unless everybody of who may give the bot work.
func (d *Desk) ask(ctx context.Context, b botrun.Beginning, who []string, may May) error {
	allowed, err := d.rule.allowed(ctx, b.Org, b.Bot, who, may)
	if err == nil && !allowed {
		err = botrun.ErrNoAsker
	}
	return err
}
