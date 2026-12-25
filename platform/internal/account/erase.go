package account

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// LookedAgainAfter is how long an account held back by an organization is
// left before it is tried again.
const LookedAgainAfter = time.Hour

// Erasing erases every account that is due, one after another.
type Erasing struct {
	accounts Eraser
	// stuck is told, after each look, how many accounts are past their date
	// and could not be erased, and failed of each time one could not.
	stuck  func(int)
	failed func(who grn.GRN, err error)
	now    func() time.Time

	// again is when an account held back is tried again.
	again map[grn.GRN]time.Time
}

// NewErasing erases what accounts says is due.
func NewErasing(accounts Eraser, stuck func(int), failed func(grn.GRN, error), now func() time.Time) *Erasing {
	return &Erasing{accounts: accounts, stuck: stuck, failed: failed, now: now, again: map[grn.GRN]time.Time{}}
}

// Run looks for due accounts every so often until ctx is done.
func (e *Erasing) Run(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		e.Look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Look erases what is due now. An account that fails keeps no other from
// being erased.
func (e *Erasing) Look(ctx context.Context) {
	due, err := e.accounts.Due(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.failed(grn.GRN{}, err)
		}
		return
	}
	left, again := 0, map[grn.GRN]time.Time{}
	for _, who := range due {
		if at, held := e.again[who]; held && e.now().Before(at) {
			again[who] = at
			left++
			continue
		}
		err := e.accounts.Erase(ctx, who)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			continue
		}
		left++
		e.failed(who, err)
		if errors.Is(err, org.ErrLastOwner) {
			again[who] = e.now().Add(LookedAgainAfter)
		}
	}
	e.again = again
	e.stuck(left)
}
