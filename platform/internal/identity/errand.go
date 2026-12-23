package identity

import (
	"context"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// Errands is what the issuer reads the run of an errand at work
// through (ADR-0395 decision 12). The Cowork store is one.
type Errands interface {
	// RunOf answers the number of the errand's run at work for the bot,
	// the session and the key, or a refusal.
	RunOf(ctx context.Context, w document.ErrandWord) (int, error)
}

// WithErrands has the issuer exchange a token for an errand. An issuer
// given none refuses each.
func WithErrands(errands Errands) Option {
	return func(i *Issuer) { i.errands = errands }
}

// errandScope reports whether scope asks for nothing but reading and
// writing pages, which is all an errand's token is for.
func errandScope(scope []string) bool {
	return !slices.ContainsFunc(scope, func(action string) bool {
		return action != org.ActionDocumentRead && action != org.ActionDocumentWrite
	})
}

// runAtWork is the run a token is asked for. Whatever the errand is
// not, its refusal is [ErrInvalidGrant] and says no more.
func (i *Issuer) runAtWork(ctx context.Context, w document.ErrandWord) (int, error) {
	if i.errands == nil {
		return 0, ErrInvalidGrant
	}
	run, err := i.errands.RunOf(ctx, w)
	if errorx.IsKind(err, errorx.KindNotFound) || errorx.IsKind(err, errorx.KindFailedPrecondition) {
		return 0, ErrInvalidGrant
	}
	return run, err
}
