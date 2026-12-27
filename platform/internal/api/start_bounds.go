package api

import (
	"time"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/operator"
)

// How often one client may start a sign-in, by the provider redirect or
// by a device code (ADR-0426). The bound on an address is wide enough
// for a home or an office that shares one, and a network's holds what
// has many addresses.
const (
	startsPerClient  = 30
	startsPerNetwork = 150
	startWindow      = 10 * time.Minute
)

// startBounds counts one kind of start by client, in this process alone:
// behind N replicas the ceiling is N times each bound. It is asked
// before the start takes a slot of the deployment's own bound.
type startBounds struct {
	client, network *operator.Limiter
}

func newStartBounds(now func() time.Time) startBounds {
	return boundsPerClient(startsPerClient, startsPerNetwork, startWindow, operator.TrackedClients, now)
}

// boundsPerClient holds an address to client calls in a window and a
// network to network of them, tracking at most keys of each.
func boundsPerClient(client, network int, window time.Duration, keys int, now func() time.Time) startBounds {
	limiter := func(limit int) *operator.Limiter {
		return operator.NewLimiter(operator.LimiterConfig{Limit: limit, Window: window, MaxKeys: keys, Now: now})
	}
	return startBounds{client: limiter(client), network: limiter(network)}
}

// take counts a start of from, or answers an *operator.Exceeded.
func (b startBounds) take(from authn.Client) error {
	// A full network is refused first, so that its addresses take no
	// room among the clients counted. An address past its own bound
	// spends nothing of its network's.
	if from.Network != "" {
		if err := b.network.Full(from.Network); err != nil {
			return err
		}
	}
	if err := b.client.Check(from.Address); err != nil {
		return err
	}
	if from.Network != "" {
		return b.network.Check(from.Network)
	}
	return nil
}

func (b startBounds) refusedFull() uint64 {
	return b.client.RefusedFull() + b.network.RefusedFull()
}

// StartsRefusedFull is how many sign-in starts this process refused
// because a bound's table of clients was full, which refuses a client
// that has started none.
func (s *Server) StartsRefusedFull() uint64 {
	return s.loginStarts.refusedFull() + s.deviceStarts.refusedFull()
}
