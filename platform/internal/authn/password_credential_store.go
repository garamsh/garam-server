package authn

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// PasswordCredentialStore persists the verifier that authenticates a
// user's password, one row per user that has one. The password itself
// never reaches it — only the Argon2id verifier derived from it
// (ADR-0041).
type PasswordCredentialStore interface {
	// Create records the first verifier for a user.
	Create(ctx context.Context, userGRN grn.GRN, v Verifier) error
	// Get returns the user's verifier, or
	// ErrPasswordCredentialNotFound.
	Get(ctx context.Context, userGRN grn.GRN) (Verifier, error)
	// Replace writes fresh over held, which is how a sign-in under
	// parameters other than the current policy re-hashes without asking
	// anyone to reset. Where held is no longer the user's verifier it
	// writes nothing and answers ErrPasswordRejected.
	Replace(ctx context.Context, userGRN grn.GRN, held, fresh Verifier) error
	// Change writes fresh over held, ends every sign-in of the user but
	// the one the session keep belongs to, and records the change, all
	// or nothing (ADR-0378). It answers ErrPasswordRejected where held
	// is no longer the user's verifier.
	Change(ctx context.Context, userGRN grn.GRN, held, fresh Verifier, keep string) error
}
