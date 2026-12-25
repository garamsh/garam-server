package webhook

import (
	"sync"
	"time"
)

// Bounds of the requests one client sends in a minute, before anything
// is read for them.
const (
	// MaxFromClient is how many it sends to every address together, and
	// MaxFromClientToOne to one.
	MaxFromClient      = 3000
	MaxFromClientToOne = 120
	rateWindow         = time.Minute
	// ratesKept is how many counts of a kind one minute holds.
	ratesKept = 200_000
)

// Rates counts what each client sent in the running minute, in this
// process alone. Every count goes with its minute.
type Rates struct {
	now func() time.Time

	mu      sync.Mutex
	since   time.Time
	clients map[string]int
	pairs   map[clientAndHook]int
}

type clientAndHook struct {
	client string
	hook   ID
}

// NewRates constructs one that reads the time from now.
func NewRates(now func() time.Time) *Rates { return &Rates{now: now} }

// Take counts a request of client to hook, and answers how long until
// one more is taken where this one is past a bound, and zero where it
// is not. A request past MaxFromClient takes no room for its hook.
// Every address that has not an address's form counts as one. Where a
// minute holds ratesKept clients a new one waits for the next; past as
// many pairs a client's own bound stands alone, so no client's
// addresses shut out another's.
func (r *Rates) Take(client string, hook ID) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.clients == nil || now.Sub(r.since) >= rateWindow {
		r.since, r.clients, r.pairs = now, map[string]int{}, map[clientAndHook]int{}
	}
	left := r.since.Add(rateWindow).Sub(now)
	sent, known := r.clients[client]
	if sent >= MaxFromClient || !known && len(r.clients) >= ratesKept {
		return left
	}
	r.clients[client] = sent + 1
	pair := clientAndHook{client, hook}
	toOne, known := r.pairs[pair]
	if toOne >= MaxFromClientToOne {
		return left
	}
	if known || len(r.pairs) < ratesKept {
		r.pairs[pair] = toOne + 1
	}
	return 0
}
