package authn

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrSignInGrantNotFound says a sign-in keeps nothing to revoke with.
var ErrSignInGrantNotFound = errorx.New(errorx.KindNotFound, "the sign-in keeps no grant")

// SignInGrantStore keeps what garam asks a provider to revoke its access
// with, sealed, with the sign-in it came with, for HeldSignInTTL.
type SignInGrantStore interface {
	// Keep keeps grant for the sign-in whose session is token's.
	Keep(ctx context.Context, token, grant string) error
	// Grant answers what is kept for signIn, or ErrSignInGrantNotFound.
	Grant(ctx context.Context, signIn string) (string, error)
}
