// Package orgfence holds a change of an organization to what the policy
// service was asked about it (ADR-0473 decision 7). The service is asked
// before the organization's lock is taken, so that no lock is held over
// a call. A request notes how often the organization was changed, asks,
// and writes under the lock where nothing its question rested on has
// changed since. Else it is run again.
package orgfence

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Tries is how often a request is run before it is refused ErrBusy.
const Tries = 3

// pollEvery is how often a request that waits reads whether it may go on.
const pollEvery = 50 * time.Millisecond

// ErrBusy answers a request whose question others kept changing the
// grounds of. Nothing was written.
var ErrBusy = errorx.NewWithCode(errorx.KindFailedPrecondition, "org.busy",
	"the organization is being changed; ask again in a moment", nil)

// errMoved ends an attempt at the write. No caller of Run sees it.
var errMoved = errorx.New(errorx.KindFailedPrecondition, "the organization was changed meanwhile")

// Standing is how an organization stands at one moment.
type Standing struct {
	// At is that moment, by the database's clock.
	At time.Time
	// Writes and Marks count what the policy service was asked to write
	// for it, and the changes of who is in what.
	Writes, Marks int64
	// Writing is whether the policy service has such a write to answer.
	Writing bool
	// Behind is whether the policy service has yet to be told of a
	// change of those who were named, or of a team or a project they are
	// in.
	Behind bool
}

// Store reads how an organization stands.
type Store interface {
	Read(ctx context.Context, org grn.GRN, of []grn.GRN) (Standing, error)
}

// Fence runs the requests that change an organization.
type Fence struct {
	store Store
	bound time.Duration
}

// New constructs a Fence whose requests wait up to bound for the policy
// service.
func New(store Store, bound time.Duration) *Fence {
	return &Fence{store: store, bound: bound}
}

// Change is one attempt of a request that changes an organization.
type Change struct {
	// Org is the organization.
	Org grn.GRN
	// TakesAway is whether the request takes a right away. Such a one
	// waits for the change of nobody but who asks for it.
	TakesAway bool
	// Noted is how the organization stood before the first question.
	Noted Standing
	// Of are those the questions rest on, who asks first.
	Of []grn.GRN

	asked, held, moved bool
}

type changeKey struct{}

// In is the Change ctx carries, nil where it is of no such request.
func In(ctx context.Context) *Change {
	c, _ := ctx.Value(changeKey{}).(*Change)
	return c
}

// Moved is whether the attempt found, before it wrote anything, that it
// has to be run again.
func (c *Change) Moved() bool { return c.moved }

// Hold is what the attempt's write calls once it has the organization's
// lock. changed reads whether what the questions rested on was changed
// since they were asked. A further write of the same request, one that
// takes back what the first did, is held to nothing more.
func (c *Change) Hold(org grn.GRN, changed func() (bool, error)) error {
	switch {
	case c.held:
		return nil
	case !c.asked || c.Org != org:
		return errorx.New(errorx.KindInternal, "a change of "+org.String()+" that noted nothing before it was asked about")
	}
	moved, err := changed()
	if err != nil {
		return err
	}
	if moved {
		c.moved = true
		return errMoved
	}
	c.held = true
	return nil
}

// Run runs attempt, which answers its request unless its Change moved,
// and runs it again where it did.
func (f *Fence) Run(ctx context.Context, org grn.GRN, takesAway bool, attempt func(ctx context.Context, c *Change)) error {
	for range Tries {
		c := &Change{Org: org, TakesAway: takesAway}
		attempt(context.WithValue(ctx, changeKey{}, c), c)
		if !c.moved {
			return nil
		}
	}
	return ErrBusy
}

// Ask notes how the organization stands, for a request of who, a bot's
// owner beside the bot. It comes before the first question, and waits
// until the policy service can answer one.
func (f *Fence) Ask(ctx context.Context, who ...grn.GRN) error {
	c := In(ctx)
	if c == nil || c.asked {
		return errorx.New(errorx.KindInternal, "a request that manages an organization and is not run as one")
	}
	at, err := f.settled(ctx, c, who)
	if err != nil {
		return err
	}
	c.Noted, c.Of, c.asked = at, who, true
	return nil
}

// RestsOn adds whom or what else the next question rests on, and waits
// as Ask does. A request that takes a right away rests on who asks
// alone.
func (f *Fence) RestsOn(ctx context.Context, of ...grn.GRN) error {
	c := In(ctx)
	if c == nil || !c.asked {
		return errorx.New(errorx.KindInternal, "a request that manages an organization and noted nothing")
	}
	if c.TakesAway {
		return nil
	}
	c.Of = append(c.Of, of...)
	_, err := f.settled(ctx, c, of)
	return err
}

// settled waits until the policy service has all it was told of those
// named and has no write to answer, and answers the standing then.
func (f *Fence) settled(ctx context.Context, c *Change, of []grn.GRN) (Standing, error) {
	bound := time.NewTimer(f.bound)
	defer bound.Stop()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		at, err := f.store.Read(ctx, c.Org, of)
		if err != nil || !at.Behind && (c.TakesAway || !at.Writing) {
			return at, err
		}
		select {
		case <-ctx.Done():
			return Standing{}, errorx.Wrap(ctx.Err(), "wait for the policy service", errorx.KindCanceled)
		case <-bound.C:
			return Standing{}, ErrBusy
		case <-tick.C:
		}
	}
}
