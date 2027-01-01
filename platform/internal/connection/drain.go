package connection

import (
	"context"
	"sync"
)

// inflight counts the calls under way.
type inflight struct {
	mu sync.Mutex
	n  int
	// idle is closed as the count comes to zero, and nil while nobody
	// waits.
	idle chan struct{}
}

// begin counts one more call, and answers what ends it.
func (f *inflight) begin() func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	return f.end
}

func (f *inflight) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n--
	if f.n == 0 && f.idle != nil {
		close(f.idle)
		f.idle = nil
	}
}

// done answers a channel closed once no call is under way.
func (f *inflight) done() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n == 0 {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	if f.idle == nil {
		f.idle = make(chan struct{})
	}
	return f.idle
}

// DrainWithin is the longest a call under way takes to end.
const DrainWithin = callWithin + providerTimeout + 2*keepWithin

// Drain waits until no call is under way, which a process that stops
// does once it takes no more requests: one cut off is left for the sweep
// to call unclear. It returns at once where none is.
func (a *Asks) Drain(ctx context.Context) error {
	select {
	case <-a.flying.done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
