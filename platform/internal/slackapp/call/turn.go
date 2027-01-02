package call

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Sort is what is written in Slack for an organization.
type Sort string

// The sorts.
const (
	SortLines   Sort = "lines"
	SortAnswers Sort = "answers"
)

// Turn is that one replica writes what there is of Sort for an organization,
// one after the other: no other writes it meanwhile, and a Slack that is
// slow for one organization delays no other's.
type Turn struct {
	Sort   Sort
	Org    string
	Holder uuid.UUID
	// At is when it was taken. What is due after that is a later turn's.
	At time.Time
}

// TurnLease is how long a turn is left to who took it, from the last it took
// of it.
const TurnLease = 90 * time.Second

// Turns hands out the turns.
type Turns interface {
	// Turn takes the turn of an organization for which something of sort is
	// due, or answers false where there is none that nobody has.
	Turn(ctx context.Context, sort Sort) (Turn, bool, error)
	EndTurn(ctx context.Context, t Turn) error
}

// inTurns has each do every turn there is, one after the other. One that
// fails leaves the others theirs.
func inTurns(ctx context.Context, turns Turns, sort Sort, each func(context.Context, Turn) error) error {
	var failed []error
	for {
		t, found, err := turns.Turn(ctx, sort)
		if err != nil || !found {
			return errors.Join(append(failed, err)...)
		}
		failed = append(failed, each(ctx, t), turns.EndTurn(ctx, t))
	}
}

// atOnce is for how many organizations one replica writes at once.
const atOnce = 4

// repeat does do every every, atOnce times side by side, until ctx is done.
// A failure is handed to warn.
func repeat(ctx context.Context, every time.Duration, do func(context.Context) error, warn func(error)) {
	var writers sync.WaitGroup
	for range atOnce {
		writers.Go(func() {
			tick := time.NewTicker(every)
			defer tick.Stop()
			for {
				if err := do(ctx); err != nil && ctx.Err() == nil {
					warn(err)
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		})
	}
	writers.Wait()
}
