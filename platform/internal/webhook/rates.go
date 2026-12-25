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
	// Those past ratesKept are counted as one of each family, since a
	// sender has many IPv6 addresses and few IPv4 ones.
	othersIPv4 = "other IPv4"
	othersIPv6 = "other IPv6"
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

// Take counts a request of a client to hook, and answers how long until
// one more is taken where this one is past a bound, and zero where it
// is not. network is the one an IPv6 client is in, empty for an IPv4
// one. A request past the network's bound or the client's takes no room
// for its hook, and one past the network's none for its client. Every
// address that has not an address's form counts as one.
//
// Where a minute holds ratesKept clients, those that come after share
// one count, the IPv6 ones theirs and the IPv4 ones theirs, as networks
// do. Past as many pairs the client's own bound stands alone, so no
// client's addresses shut out another's.
func (r *Rates) Take(client, network string, hook ID) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.clients == nil || now.Sub(r.since) >= rateWindow {
		r.since, r.clients, r.networks, r.pairs = now, map[string]int{}, map[string]int{}, map[clientAndHook]int{}
	}
	left := r.since.Add(rateWindow).Sub(now)
	// The network before the client, so that its addresses past the bound
	// take none of the clients' room.
	shared := othersIPv4
	if network != "" {
		shared, network = othersIPv6, countedAs(r.networks, network, othersIPv6)
		if r.networks[network] >= MaxFromNetwork {
			return left
		}
	}
	client = countedAs(r.clients, client, shared)
	if r.clients[client] >= MaxFromClient {
		return left
	}
	r.clients[client]++
	if network != "" {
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

// countedAs is the key of counts that who is counted under: its own, or
// others where counts is full.
func countedAs(counts map[string]int, who, others string) string {
	if _, known := counts[who]; known || len(counts) < ratesKept {
		return who
	}
	return others
}
