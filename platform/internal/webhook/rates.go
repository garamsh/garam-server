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
	// MaxFromNetwork is how many the clients of one network send, whose
	// holder has many client addresses.
	MaxFromNetwork = 10 * MaxFromClient
	rateWindow     = time.Minute
	// ratesKept is how many counts of a kind one minute holds.
	ratesKept = 200_000
	// others is the one that those past ratesKept are counted as.
	others = "others"
)

// Rates counts what each client sent in the running minute, in this
// process alone. Every count goes with its minute.
type Rates struct {
	now func() time.Time

	mu       sync.Mutex
	since    time.Time
	clients  map[string]int
	networks map[string]int
	pairs    map[clientAndHook]int
}

type clientAndHook struct {
	client string
	hook   ID
}

// NewRates constructs one that reads the time from now.
func NewRates(now func() time.Time) *Rates { return &Rates{now: now} }

// Take counts a request to hook of a client, in a network where it is
// known to be in one, and answers how long until one more is taken
// where this one is past a bound, and zero where it is not. A request
// past the client's bound or the network's takes no room for its hook.
// Every address that has not an address's form counts as one.
//
// Where a minute holds ratesKept clients, those that come after share
// one count, as networks do. Past as many pairs the client's own bound
// stands alone, so no client's addresses shut out another's.
func (r *Rates) Take(client, network string, hook ID) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.clients == nil || now.Sub(r.since) >= rateWindow {
		r.since, r.clients, r.networks, r.pairs = now, map[string]int{}, map[string]int{}, map[clientAndHook]int{}
	}
	left := r.since.Add(rateWindow).Sub(now)
	client = countedAs(r.clients, client)
	if r.clients[client] >= MaxFromClient {
		return left
	}
	r.clients[client]++
	if network != "" {
		network = countedAs(r.networks, network)
		if r.networks[network] >= MaxFromNetwork {
			return left
		}
		r.networks[network]++
	}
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

// countedAs is the key of counts that who is counted under.
func countedAs(counts map[string]int, who string) string {
	if _, known := counts[who]; known || len(counts) < ratesKept {
		return who
	}
	return others
}
