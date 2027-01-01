package botrun

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Open is a run that runs.
type Open struct {
	ID       string
	Org, Bot grn.GRN
	// Err is why the run cannot be asked about.
	Err error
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
// no longer give its bot work (ADR-0475 decision 11). Those with an
// asker who cannot be named are stopped first, as that needs no answer of
// the policy service. Each question is asked once. A run that fails, or
// whose question has no answer, runs on, and the first such failure is
// answered once every run was gone through.
func Recheck(ctx context.Context, runs Rechecked, may May) error {
	var failed error
	keep := func(err error) {
		if failed == nil {
			failed = err
		}
	}
	ask, err := stopUnnamed(ctx, runs, keep)
	if err != nil {
		return err
	}
	type question struct{ who, bot string }
	type answer struct {
		may bool
		err error
	}
	answers := map[question]answer{}
	for _, run := range ask {
		for _, a := range run.asked {
			if a.Who == run.Bot.String() {
				continue
			}
			who, err := grn.Parse(a.Who)
			if err != nil {
				keep(err)
				continue
			}
			q := question{a.Who, run.Bot.String()}
			got, seen := answers[q]
			if !seen {
				got.may, got.err = may(ctx, who, run.Bot)
				answers[q] = got
			}
			if got.err != nil {
				keep(got.err)
				continue
			}
			if !got.may {
				keep(runs.StopAsked(ctx, run.ID))
				break
			}
		}
	}
	return failed
}

// askedRun is a run and who asked in it.
type askedRun struct {
	Open
	asked []Asker
}

// stopUnnamed stops each run one of whose askers cannot be named: they
// left, are suspended or are switched off. It answers the others, and
// hands keep what failed of one run.
func stopUnnamed(ctx context.Context, runs Rechecked, keep func(error)) ([]askedRun, error) {
	var named []askedRun
	after := ""
	for {
		page, err := runs.Open(ctx, after, SweepBatch)
		if err != nil {
			return nil, err
		}
		for _, run := range page {
			after = run.ID
			if run.Err != nil {
				keep(run.Err)
				continue
			}
			asked, err := runs.Asked(ctx, run.ID, run.Org, run.Bot)
			if err != nil {
				keep(err)
				continue
			}
			if slices.ContainsFunc(asked, func(a Asker) bool { return a.Who != run.Bot.String() && a.Subject == "" }) {
				keep(runs.StopAsked(ctx, run.ID))
				continue
			}
			named = append(named, askedRun{run, asked})
		}
		if len(page) < SweepBatch {
			return named, nil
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
