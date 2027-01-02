package automation

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// LookEvery is how often a process looks for automations that are due.
const LookEvery = 10 * time.Second

// duePage is how many it reads at once.
const duePage = 100

// Why an automation that came due is turned off in place of run (garam
// ADR-0481 decision 13).
const (
	OffMakerLeft      Off = "maker_left"
	OffMakerSuspended Off = "maker_suspended"
	OffMakerMayNot    Off = "maker_may_not"
	OffSubscription   Off = "subscription"
)

// Due is an automation that is due.
type Due struct {
	ID       string
	Org, Bot grn.GRN
	Maker    grn.GRN
	Version  int
	At       time.Time
	// Instruction is empty where its words do not open any more.
	Instruction string
	// Err is why it could not be read, which says nothing of the others.
	Err error
}

// Starts are the automations that are due, and what starts them.
type Starts interface {
	// Due answers at most so many that are due and no switch holds, the
	// longest due first, past after where it is not nil.
	Due(ctx context.Context, after *Due, most int) ([]Due, error)
	// Start writes d as a turn of its maker's chat with the bot, once
	// however many processes do, and has it due again. may is that the
	// maker may chat with the bot. Where they may not, left, or are
	// suspended, or the bot is on a subscription, it is turned off with
	// why. One whose last turn no process began is not written again, and
	// one that a switch holds stays due.
	Start(ctx context.Context, d Due, may bool) error
}

// RunDue starts what is due every so often until ctx is done. may asks
// whether a person may chat with a bot. What could not be started is
// handed to warn and stays due, and keeps no other from starting.
func RunDue(ctx context.Context, s Starts, may func(ctx context.Context, who, bot grn.GRN) (bool, error), every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := StartDue(ctx, s, may); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// StartDue starts each that is due now.
func StartDue(ctx context.Context, s Starts, may func(ctx context.Context, who, bot grn.GRN) (bool, error)) error {
	var failed []error
	var last *Due
	for {
		due, err := s.Due(ctx, last, duePage)
		if err != nil {
			return errors.Join(append(failed, err)...)
		}
		for _, d := range due {
			if err := start(ctx, s, may, d); err != nil {
				failed = append(failed, errorx.Wrap(err, "start the automation "+d.ID))
			}
			if ctx.Err() != nil {
				return errors.Join(failed...)
			}
		}
		if len(due) < duePage {
			return errors.Join(failed...)
		}
		last = &due[len(due)-1]
	}
}

func start(ctx context.Context, s Starts, may func(ctx context.Context, who, bot grn.GRN) (bool, error), d Due) error {
	if d.Err != nil {
		return d.Err
	}
	// The policy service is asked before anything is held.
	allowed, err := may(ctx, d.Maker, d.Bot)
	if err != nil {
		return err
	}
	return s.Start(ctx, d, allowed)
}
