package authn

import (
	"context"
	"time"
)

// OAuthStateStore persists the states a login issues, by the hash of
// the state. A state is live until it is consumed or its lifetime runs
// out, whichever comes first, so the callback that consumes one is the
// only callback that state completes.
type OAuthStateStore interface {
	// Issue records state as live for ttl, or returns
	// ErrOAuthStateRateLimited when MaxLiveOAuthStates are already
	// live. A refused issue still prunes the states that lapsed, so
	// shedding load cannot wedge the table. What the login asked for is
	// held with the state and spent with it.
	Issue(ctx context.Context, state string, ttl time.Duration, asked LoginAsked) error
	// Asked answers what a live state was issued with and leaves it
	// live, or returns ErrOAuthStateNotLive.
	Asked(ctx context.Context, state string) (LoginAsked, error)
	// Consume spends a live state and answers what it was issued with,
	// or returns ErrOAuthStateNotLive.
	Consume(ctx context.Context, state string) (LoginAsked, error)
}

// LoginAsked is what a login was started with.
type LoginAsked struct {
	// ReturnPath is where it lands once the callback completes, or empty.
	ReturnPath string
	// AgeConfirmed says the person confirmed they are of the age an
	// account takes, which only the making of one asks.
	AgeConfirmed bool
	// AddFor is the sign-in the login proves a way to add on, and empty for
	// one that signs in.
	AddFor string
}
