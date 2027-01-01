package botrun

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Open is a run that runs.
type Open struct {
	ID       string
	Org, Bot grn.GRN
}

// Rechecked is what the askers of the runs are asked again through.
type Rechecked interface {
	// Open answers up to most runs that run and were not told to stop,
	// but an owner's own, in the order of their IDs after after.
	Open(ctx context.Context, after string, most int) ([]Open, error)
	// Asked is [Runs.Asked].
	Asked(ctx context.Context, id string, org, bot grn.GRN) ([]Asker, error)
	// StopAsked stops the run id for who asked in it. One that ended or
	// was told to is left as it is.
	StopAsked(ctx context.Context, id string) error
}

// May answers whether who may now give bot work.
type May func(ctx context.Context, who, bot grn.GRN) (bool, error)

// Recheck stops every run one of whose askers left, was suspended or may
// no longer give its bot work (ADR-0475 decision 11). Each question is
// asked once. A run whose question has no answer runs on, and the first
// such failure is answered once every run was gone through.
func Recheck(ctx context.Context, runs Rechecked, may May) error {
	type question struct{ who, bot string }
	type answer struct {
		may bool
		err error
	}
	answers := map[question]answer{}
	var unanswered error
	after := ""
	for {
		page, err := runs.Open(ctx, after, SweepBatch)
		if err != nil {
			return err
		}
		for _, run := range page {
			after = run.ID
			asked, err := runs.Asked(ctx, run.ID, run.Org, run.Bot)
			if err != nil {
				return err
			}
			for _, a := range asked {
				if a.Who == run.Bot.String() {
					continue
				}
				// One who cannot be named left, is suspended or is
				// switched off, which the policy service is not needed for.
				stop := a.Subject == ""
				if !stop {
					who, err := grn.Parse(a.Who)
					if err != nil {
						return err
					}
					q := question{a.Who, run.Bot.String()}
					got, seen := answers[q]
					if !seen {
						got.may, got.err = may(ctx, who, run.Bot)
						answers[q] = got
					}
					if got.err != nil && unanswered == nil {
						unanswered = got.err
					}
					stop = got.err == nil && !got.may
				}
				if stop {
					if err := runs.StopAsked(ctx, run.ID); err != nil {
						return err
					}
					break
				}
			}
		}
		if len(page) < SweepBatch {
			return unanswered
		}
	}
}

// RunRecheck runs Recheck every until ctx is done. A failure is handed
// to warn and it goes on.
func RunRecheck(ctx context.Context, runs Rechecked, may May, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := Recheck(ctx, runs, may); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
