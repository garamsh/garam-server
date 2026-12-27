package photo

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Repository keeps which object is whose.
type Repository interface {
	// Reserve records id as nobody's, to be cleared once lapses is past
	// unless it is attached.
	Reserve(ctx context.Context, id string, lapses time.Duration) error
	// Attach makes id the photo of who and the one before it nobody's,
	// or answers ErrNotFound where id is reserved no longer.
	Attach(ctx context.Context, who grn.GRN, id string) error
	// Detach makes the photo of who, if any, nobody's.
	Detach(ctx context.Context, who grn.GRN) error
	// Of answers the photo of each of users that has one.
	Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error)
	// Readable says whether id is the photo of who, or of a member of an
	// organization who is an active member of.
	Readable(ctx context.Context, who grn.GRN, id string) (bool, error)
	// Cleared answers up to most photos of nobody that are due.
	Cleared(ctx context.Context, most int) ([]string, error)
	// Forget drops the rows of photos of nobody.
	Forget(ctx context.Context, ids []string) error
}
