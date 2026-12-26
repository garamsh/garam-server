package mail

import "context"

// SuppressionStore keeps the addresses garam sends nothing to again,
// by Hash.
type SuppressionStore interface {
	// Suppress records h as suppressed for cause. Suppressing an
	// address already suppressed keeps its first record.
	Suppress(ctx context.Context, h Hash, cause Cause) error
	// Suppressed reports whether h is suppressed.
	Suppressed(ctx context.Context, h Hash) (bool, error)
	// Allow lets h be mailed to again, and answers whether it was
	// suppressed.
	Allow(ctx context.Context, h Hash) (bool, error)
}
