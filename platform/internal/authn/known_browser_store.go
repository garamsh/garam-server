package authn

import (
	"context"
	"time"
)

// KnownBrowserTTL is how long a browser is known from its last sign-in
// with a password (garam ADR-0421 decision 12).
const KnownBrowserTTL = 180 * 24 * time.Hour

// KnownBrowserStore persists the browsers somebody signed in on with a
// password, each by the hash of a random token it keeps. The token opens
// nothing and skips no check: it says only that wrong passwords and codes
// are counted apart from a stranger's.
type KnownBrowserStore interface {
	// Known reports whether the browser that holds token signed in this
	// way within KnownBrowserTTL.
	Known(ctx context.Context, token string, signIn SignIn) (bool, error)
	// Keep records that the browser that holds token signed in this way
	// now, and forgets those that lapsed. A browser is known for one way
	// to sign in, its latest.
	Keep(ctx context.Context, token string, signIn SignIn) error
}
