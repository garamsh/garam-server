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

// ErrServicesBusy is an account that waits for a service to say it
// erased it.
var ErrServicesBusy = errors.New("a service has not said done")

const (
	// StuckAfter is how long past its date an account not erased is one
	// that is stuck.
	StuckAfter = time.Hour
	// StuckUnknown is told in place of a count that could not be read.
	StuckUnknown = -1
	// erasedWithin bounds one try at one account. The next goes on from
	// what it did.
	erasedWithin = 5 * time.Minute
)

// Erasing erases every account that is due, one after another.
type Erasing struct {
	accounts Eraser
	// stuck is told how many accounts are StuckAfter past their date, or
	// StuckUnknown, before a look and after each account of it, and failed
	// of each time one could not be erased.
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

// Look erases what is due now. An account that fails, or takes longer
// than it may, keeps no other from being erased.
func (e *Erasing) Look(ctx context.Context) {
	e.count(ctx)
	due, err := e.accounts.Due(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.failed(grn.GRN{}, err)
		}
		return
	}
	again := map[grn.GRN]time.Time{}
	for _, who := range due {
		if at, held := e.again[who]; held && e.now().Before(at) {
			again[who] = at
			continue
		}
		err := e.erase(ctx, who)
		if ctx.Err() != nil {
			return
		}
		e.count(ctx)
		// One a service has not answered for is looked at again; the services
		// tell of their own failures.
		if err == nil || errors.Is(err, ErrServicesBusy) {
			continue
		}
		e.failed(who, err)
		if errors.Is(err, org.ErrLastOwner) {
			again[who] = e.now().Add(LookedAgainAfter)
		}
	}
	e.again = again
}

func (e *Erasing) erase(ctx context.Context, who grn.GRN) error {
	ctx, cancel := context.WithTimeout(ctx, erasedWithin)
	defer cancel()
	return e.accounts.Erase(ctx, who)
}

// count tells how many are stuck. A failure to read it is told by the
// count itself.
func (e *Erasing) count(ctx context.Context) {
	n, err := e.accounts.Overdue(ctx, StuckAfter)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		n = StuckUnknown
	}
	e.stuck(n)
}
