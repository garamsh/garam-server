// Package orgfence holds a change of an organization to what the policy
// service was asked about it (ADR-0473 decision 7). The service is asked
// before the organization's lock is taken, so that no lock is held over
// a call. A request notes how often the organization was changed, asks,
// and writes under the lock where nothing its question rested on has
// changed since. Else it is run again.
package orgfence

import (
	"context"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Tries is how often a request is run before it is refused ErrBusy.
const Tries = 3

// pollEvery is how often a request that waits reads whether it may go on.
const pollEvery = 50 * time.Millisecond

// A request that was overtaken rests for restBase and up to restSpread
// more for each time it was, so that those that overtook one another do
// not meet again.
const (
	restBase   = 10 * time.Millisecond
	restSpread = 50 * time.Millisecond
)

// ErrBusy answers a request whose question others kept changing the
// grounds of, which wrote nothing, and one whose asker was changed
// between two of its writes, which ends after the first.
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
	// Hold has the Change of ctx find, under the organization's lock,
	// whether it moved, and writes nothing.
	Hold(ctx context.Context, org grn.GRN) error
}

// Pages reads whom an organization's pages are shared with. Cowork gives
// it, whose pages they are.
type Pages interface {
	// Reaches answers for each page, by its identifier, whom it and those
	// above it are shared with, as a value that is another once that
	// changes. It answers nothing for a page that is not there.
	Reaches(ctx context.Context, org grn.GRN, pages []string) (map[string]string, error)
	// ReachesIn is Reaches as tx sees it.
	ReachesIn(ctx context.Context, tx pgx.Tx, org grn.GRN, pages []string) (map[string]string, error)
}

// Fence runs the requests that change an organization.
type Fence struct {
	store        Store
	pages        Pages
	bound        time.Duration
	reruns, busy prometheus.Counter
}

// New constructs a Fence whose requests wait up to bound for the policy
// service.
func New(store Store, bound time.Duration) *Fence {
	return &Fence{store: store, bound: bound,
		reruns: prometheus.NewCounter(prometheus.CounterOpts{Name: RerunsMetric,
			Help: "Times a request that manages an organization was run again since what it asked about had changed."}),
		busy: prometheus.NewCounter(prometheus.CounterOpts{Name: BusyMetric,
			Help: "Requests that manage an organization and were refused org.busy."}),
	}
}

// WithPages has the requests of f rest on pages too. Without it there is
// no page for one to rest on.
func (f *Fence) WithPages(pages Pages) *Fence {
	f.pages = pages
	return f
}

// The names of what a Fence counts.
const (
	RerunsMetric = "garam_org_fence_reruns_total"
	BusyMetric   = "garam_org_fence_busy_total"
)

// RegisterMetrics registers what f counts.
func (f *Fence) RegisterMetrics(registerer prometheus.Registerer) error {
	for _, c := range []prometheus.Collector{f.reruns, f.busy} {
		if err := registerer.Register(c); err != nil {
			return errorx.Wrap(err, "register the organizations' fence", errorx.KindInternal)
		}
	}
	return nil
}

// Change is one attempt of a request that changes an organization.
type Change struct {
	// Org is the organization.
	Org grn.GRN
	// TakesAway is whether the request takes a right away. Such a one
	// waits for the change of nobody but who asks for it.
	TakesAway bool
	// Noted is how the organization stood before the first question, and
	// once a write was let through, how it stood then.
	Noted Standing
	// Askers are who asks, with a bot's owner. Of are those the
	// questions rest on, who asks among them.
	Askers, Of []grn.GRN

	// reach is whom each page the questions rest on was shared with then.
	reach map[string]string

	fence *Fence
	// counted is what the request counted, over all its attempts.
	counted map[string]bool
	// unheard are those of Of the policy service had yet to be told of
	// when the first question was asked.
	unheard []grn.GRN
	// before is held as it was before the last Hold.
	asked, held, before, moved, busy bool
}

// Look is what a write found of the organization once it had its lock.
type Look struct {
	// At is when it looked, by the database's clock, and Marks the
	// organization's count then.
	At    time.Time
	Marks int64
	// Changed is whether what the write rests on was changed.
	Changed bool
}

type changeKey struct{}

// In is the Change ctx carries, nil where it is of no such request.
func In(ctx context.Context) *Change {
	c, _ := ctx.Value(changeKey{}).(*Change)
	return c
}

// TakingBack is ctx for the writes that take back what a request wrote
// and could not finish. They are held to nothing, since who asked may
// have lost the right meanwhile.
func TakingBack(ctx context.Context) context.Context {
	return context.WithValue(ctx, changeKey{}, (*Change)(nil))
}

// Once is whether the request counts what for the first time, whichever
// of its attempts it is. What a request is limited by is counted once.
func (c *Change) Once(what string) bool {
	if c == nil {
		return true
	}
	first := !c.counted[what]
	c.counted[what] = true
	return first
}

// Moved is whether the attempt found, before it wrote anything, that it
// has to be run again.
func (c *Change) Moved() bool { return c.moved }

// Hold is what each write of the attempt calls once it has the
// organization's lock. look reads whether what the write rests on was
// changed. For the first write that is all the questions rested on.
// Where it was, the attempt ends and is run again. A further write rests
// on who asks alone, since the first may have changed the rest itself.
// Where that was changed the request ends there, as what it wrote is not
// written again.
func (c *Change) Hold(org grn.GRN, look func(further bool) (Look, error)) error {
	if !c.asked || !c.held && c.Org != org {
		return errorx.New(errorx.KindInternal, "a change of "+org.String()+" that noted nothing before it was asked about")
	}
	c.before = c.held
	found, err := look(c.held)
	// No question that was allowed waited for what the address names.
	found.Changed = found.Changed || !c.held && len(c.unheard) > 0
	switch {
	case err != nil:
		return err
	case found.Changed && c.held:
		return c.refuse()
	case found.Changed:
		c.moved = true
		return errMoved
	}
	c.Noted.At, c.Noted.Marks, c.held = found.At, found.Marks, true
	return nil
}

// SharedOtherwise is whether a page the questions rest on is shared with
// others in tx, which holds the organization's lock, than it was then. A
// page is shared, moved and deleted under that lock, so what tx reads
// stands until it ends.
func (c *Change) SharedOtherwise(ctx context.Context, tx pgx.Tx) (bool, error) {
	if len(c.reach) == 0 {
		return false, nil
	}
	now, err := c.fence.pages.ReachesIn(ctx, tx, c.Org, slices.Collect(maps.Keys(c.reach)))
	return !maps.Equal(now, c.reach), err
}

// refuse answers ErrBusy, which is counted once for a request.
func (c *Change) refuse() error {
	if !c.busy {
		c.busy = true
		c.fence.busy.Inc()
	}
	return ErrBusy
}

// LetGo says that the transaction that held the organization was given
// up and wrote nothing, so that the next one is held to the same again.
func (c *Change) LetGo() {
	if c != nil {
		c.held = c.before
	}
}

// Run runs attempt, which answers its request unless its Change moved,
// and runs it again where it did.
func (f *Fence) Run(ctx context.Context, org grn.GRN, takesAway bool, attempt func(ctx context.Context, c *Change)) error {
	counted := map[string]bool{}
	for try := range Tries {
		if try > 0 {
			f.reruns.Inc()
			if err := rest(ctx, try); err != nil {
				return err
			}
		}
		c := &Change{Org: org, TakesAway: takesAway, fence: f, counted: counted}
		attempt(context.WithValue(ctx, changeKey{}, c), c)
		if !c.moved {
			return nil
		}
	}
	f.busy.Inc()
	return ErrBusy
}

// rest waits before the attempt after the one numbered tried.
func rest(ctx context.Context, tried int) error {
	select {
	case <-ctx.Done():
		return errorx.Wrap(ctx.Err(), "wait to ask again", errorx.KindCanceled)
	case <-time.After(restBase + rand.N(time.Duration(tried)*restSpread)): //nolint:gosec // When to ask again is no secret.
		return nil
	}
}

// Ask notes how the organization stands, for a request of who, a bot's
// owner beside the bot. It comes before the first question, and waits
// until the policy service can answer one about them. The request's
// address names of. Whether they were changed may be a secret to who
// asks, so they are waited for once a question was allowed (Allowed).
func (f *Fence) Ask(ctx context.Context, who []grn.GRN, of ...grn.GRN) error {
	c := In(ctx)
	if c == nil || c.asked {
		return errorx.New(errorx.KindInternal, "a request that manages an organization and is not run as one")
	}
	at, err := f.settled(ctx, c, who)
	if err != nil {
		return err
	}
	c.Noted, c.Askers, c.Of, c.asked = at, who, append([]grn.GRN{}, who...), true
	if c.TakesAway || len(of) == 0 {
		return nil
	}
	c.Of = append(c.Of, of...)
	if at, err = f.store.Read(ctx, c.Org, of); at.Behind {
		c.unheard = of
	}
	return err
}

// Allowed is called once a question was allowed. Where the policy
// service had yet to be told of what the request's address names, it
// waits for that, and the question is to be asked again.
func (f *Fence) Allowed(ctx context.Context) (again bool, err error) {
	c := In(ctx)
	if c == nil || len(c.unheard) == 0 {
		return false, nil
	}
	of := c.unheard
	c.unheard = nil
	_, err = f.settled(ctx, c, of)
	return true, err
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

// Hold holds a request to what it asked before its first write, where
// that is one of the policy service. Such a write counts as a change
// itself, so a later one could not tell it from somebody else's.
func (f *Fence) Hold(ctx context.Context) error {
	c := In(ctx)
	if c == nil {
		return errorx.New(errorx.KindInternal, "a request that manages an organization and is not run as one")
	}
	return f.store.Hold(ctx, c.Org)
}

// RestsOnPages adds the pages the next question rests on, by their
// identifiers, whose sharing the write then finds as it is now. It waits
// for nothing: whom a page is shared with is in no mark of the
// organization's. A page that is not there is nobody's to give.
func (f *Fence) RestsOnPages(ctx context.Context, pages ...string) error {
	c := In(ctx)
	if c == nil || !c.asked {
		return errorx.New(errorx.KindInternal, "a request that manages an organization and noted nothing")
	}
	if c.TakesAway || f.pages == nil || len(pages) == 0 {
		return nil
	}
	reach, err := f.pages.Reaches(ctx, c.Org, pages)
	if err != nil {
		return err
	}
	if c.reach == nil {
		c.reach = map[string]string{}
	}
	for page, shared := range reach {
		// An earlier question rested on how the page was shared first.
		if _, noted := c.reach[page]; !noted {
			c.reach[page] = shared
		}
	}
	return nil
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
			return Standing{}, c.refuse()
		case <-tick.C:
		}
	}
}
