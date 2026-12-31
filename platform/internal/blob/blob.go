// Package blob is the port of the store that keeps objects, such as the
// sealed pieces of Cowork files (ADR-0385). Its callers name the objects,
// and what garam puts in it is sealed before it arrives. It is below
// Cowork and email, and imports neither.
package blob

import (
	"context"
	"io"
	"iter"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrNotFound is returned by Get for a name no object has.
var ErrNotFound = errorx.New(errorx.KindNotFound, "blob: object not found")

// ErrTooLarge is returned by the reader of Stream where the object holds
// more than the limit the caller gave.
var ErrTooLarge = errorx.New(errorx.KindResourceExhausted, "blob: object larger than the limit of the read")

// MaxObjectSize is the largest object garam puts in the store: a piece of 4 MiB
// and what sealing adds, with room to spare.
const MaxObjectSize = 8 << 20

// CallLimit is how long one call to a store may take before it fails, and
// one read of a stream.
const CallLimit = 30 * time.Second

// Object is one object a store lists.
type Object struct {
	Name     string
	Modified time.Time
}

// Store keeps objects under names. Every call fails in bounded time when
// the store does not answer.
type Store interface {
	// Put stores data under name, replacing what the name held.
	Put(ctx context.Context, name string, data []byte) error
	// Get returns what name holds, or ErrNotFound.
	Get(ctx context.Context, name string) ([]byte, error)
	// Stream reads what name holds as it arrives, or answers ErrNotFound.
	// It is for objects garam did not put, which may be larger than
	// MaxObjectSize: the reader hands out limit bytes at most and fails
	// with ErrTooLarge where the object holds more, so a short answer is
	// never taken for a whole one. The caller closes it.
	Stream(ctx context.Context, name string, limit int64) (io.ReadCloser, error)
	// Delete removes the objects names name. One already gone counts
	// as removed. An error says that some may remain, and a
	// *NotDeletedError which of them do.
	Delete(ctx context.Context, names []string) error
	// List yields every object in the order of their names. An error
	// is the last thing it yields.
	List(ctx context.Context) iter.Seq2[Object, error]
}
