package bot

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// RemovalSlowAfter is how long a place has to delete what it was told to
// before it counts as one that cannot be told.
const RemovalSlowAfter = 5 * time.Minute

// Refusals of a removal (ADR-0422).
var (
	// ErrPlaceSilent refuses to go on without a place that cannot be told
	// to delete what it runs, where nobody was shown so.
	ErrPlaceSilent = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.changed",
		"a cluster of the organization cannot be reached; read what the deletion takes again", nil)
	// ErrPlacesBusy says a place has not reported yet that what it ran is
	// gone. Nothing is undone, and the same request goes on.
	ErrPlacesBusy = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.clusters_busy",
		"a cluster is still taking its bots away; ask again in a moment", nil)
)

// RunningPlace is an instance that still runs what garam declared on it:
// it holds a live declaration, or has not reported the object of a
// deleted one gone. One whose connector never came is none.
type RunningPlace struct {
	Instance grn.GRN
	Name     string
	// Bots is how many of what it runs are bots.
	Bots int
	// Declared reports whether a declaration of it is still live.
	Declared bool
	// Reachable reports whether it deletes what it is told to: it made
	// contact within its interval, does not only report, and is not at
	// one deletion for longer than RemovalSlowAfter.
	Reachable bool
}

// Removal has the places of an organization delete what they run.
type Removal struct {
	Store DeclarationStore
	// Within bounds one End, and Every is how often it reads the places.
	Within, Every time.Duration
}

// Check answers ErrPlaceSilent where a place cannot be told and leaves
// does not name it, and the places that run something otherwise.
func (r Removal) Check(ctx context.Context, orgGRN grn.GRN, leaves func(grn.GRN) bool) ([]RunningPlace, error) {
	places, err := r.Store.PlacesRunning(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		if !p.Reachable && !leaves(p.Instance) {
			return nil, ErrPlaceSilent
		}
	}
	return places, nil
}

// End deletes every declaration on the places of orgGRN and answers once
// each place reported that what it ran is gone, without waiting for one
// leaves names. It is ErrPlacesBusy where that takes longer than Within.
func (r Removal) End(ctx context.Context, orgGRN grn.GRN, leaves func(grn.GRN) bool) error {
	ctx, cancel := context.WithTimeoutCause(ctx, r.Within, ErrPlacesBusy)
	defer cancel()
	for {
		busy, err := r.tell(ctx, orgGRN, leaves)
		if errors.Is(context.Cause(ctx), ErrPlacesBusy) {
			return ErrPlacesBusy
		}
		if err != nil || !busy {
			return err
		}
		select {
		case <-time.After(r.Every):
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// tell deletes what is still declared, and answers whether a place that
// is waited for runs something yet.
func (r Removal) tell(ctx context.Context, orgGRN grn.GRN, leaves func(grn.GRN) bool) (bool, error) {
	places, err := r.Check(ctx, orgGRN, leaves)
	if err != nil {
		return false, err
	}
	busy := false
	for _, p := range places {
		if p.Declared {
			err := r.Store.TombstoneAll(ctx, p.Instance)
			if err != nil && !errors.Is(err, app.ErrInstanceNotFound) {
				return false, err
			}
		}
		busy = busy || !leaves(p.Instance)
	}
	return busy, nil
}
