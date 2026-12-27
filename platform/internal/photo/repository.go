package photo

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// Sealing is what opens an object: its own key and the bytes of the
// picture in it.
type Sealing struct {
	Key  cowork.FileKey
	Size int
}

// Held is a photo as it may be read.
type Held struct {
	Sealing
	Owner grn.GRN
}

// Repository keeps which object is whose, and its key sealed under
// their space key.
type Repository interface {
	// Reserve records id as nobody's, to be cleared once lapses is past
	// unless it is attached.
	Reserve(ctx context.Context, id string, lapses time.Duration) error
	// Attach makes id the photo of who and the one before it nobody's,
	// or answers ErrBusy where id is reserved no longer or who is held by
	// another change.
	Attach(ctx context.Context, who grn.GRN, id string, with Sealing) error
	// Detach makes the photo of who, if any, nobody's.
	Detach(ctx context.Context, who grn.GRN) error
	// Of answers the photo of each of users that has one.
	Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error)
	// Readable answers the photo at id where it is the photo of who, or
	// of a member of an organization who is an active member of, and
	// ErrNotFound otherwise.
	Readable(ctx context.Context, who grn.GRN, id string) (Held, error)
	// Cleared answers, in order, up to most photos of nobody after after
	// that are due.
	Cleared(ctx context.Context, after string, most int) ([]string, error)
	// Forget drops the rows of photos of nobody.
	Forget(ctx context.Context, ids []string) error
}
