package authn

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// HeldSignInTTL is how long a proven sign-in waits for its person to
// decide (garam ADR-0462 decision 9), and what came with one is kept:
// the address the browser holds and the grant of a SignInGrantStore.
// They serve what only a fresh sign-in may do.
const HeldSignInTTL = user.FreshSignIn

// ErrHeldSignInNotFound says nothing is held for the browser, or it is
// for another use.
var ErrHeldSignInNotFound = errorx.New(errorx.KindNotFound, "no sign-in is held for this browser")

// HeldSignIn is what a provider proved, held until its person decides.
type HeldSignIn struct {
	SignIn   SignIn
	Nickname string
	Address  *VerifiedAddress
	// ReturnPath is where the login was to land.
	ReturnPath string
	// AddFor is the sign-in it was proven on to be added to its account,
	// and empty for a login.
	AddFor    string
	ExpiresAt time.Time
}

// HeldSignInStore keeps each held sign-in for HeldSignInTTL by the hash of
// what the browser holds. Whatever uses one spends it in the same
// transaction, and answers ErrHeldSignInNotFound where it is gone.
type HeldSignInStore interface {
	Hold(ctx context.Context, token string, h HeldSignIn) error
	// Held answers it unspent.
	Held(ctx context.Context, token string) (HeldSignIn, error)
	// Drop forgets it, and succeeds where nothing is held.
	Drop(ctx context.Context, token string) error
	// SignUp makes a and the session of open, or answers ErrSignInTaken.
	SignUp(ctx context.Context, token string, a Account, open Opening) error
	// SignIn makes the session of open.
	SignIn(ctx context.Context, token string, open Opening) error
	// Add is SignInStore.Add.
	Add(ctx context.Context, token string, on *Session, a SignInAddition) error
}
