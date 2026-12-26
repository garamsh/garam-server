package botwork

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Store keeps the names. Every time it is given is garam's own.
type Store interface {
	// Report keeps what a PC says and answers the revision then held and
	// the bots named that its owner does not own.
	Report(ctx context.Context, r Report, now time.Time) (int64, []grn.GRN, error)
	// Heard keeps that the PC of session was heard, where it is held.
	Heard(ctx context.Context, session string, now time.Time) error
	// Mine answers the works of owner's bots, or of bot alone where one
	// is given, which is ErrNoBot where it is not owner's.
	Mine(ctx context.Context, owner grn.GRN, bot *grn.GRN, now time.Time) ([]Named, error)
	// Forget deletes what is past Kept.
	Forget(ctx context.Context, now time.Time) error
}
