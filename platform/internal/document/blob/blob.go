// Package blob is the port of the store that keeps the sealed pieces of
// Cowork files as objects (ADR-0385). Its callers name the objects, and
// what it keeps is sealed before it arrives.
package blob

import (
	"context"
	"iter"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrNotFound is returned by Get for a name no object has.
var ErrNotFound = errorx.New(errorx.KindNotFound, "blob: object not found")

// MaxObjectSize is the largest object the store holds: a piece of 4 MiB
// and what sealing adds, with room to spare.
const MaxObjectSize = 8 << 20

// CallLimit is how long one call to a store may take before it fails.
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
	// Delete removes the objects names name. One already gone counts
	// as removed. An error says that some may remain, and a
	// *NotDeletedError which of them do.
	Delete(ctx context.Context, names []string) error
	// List yields every object in the order of their names. An error
	// is the last thing it yields.
	List(ctx context.Context) iter.Seq2[Object, error]
}
