// Package memory keeps objects in the process, for tests and
// development.
package memory

import (
	"bytes"
	"context"
	"io"
	"iter"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam/lib/errorx"
)

// Store is a blob.Store held in memory.
type Store struct {
	mu      sync.Mutex
	objects map[string]object
}

type object struct {
	data     []byte
	modified time.Time
}

var _ blob.Store = (*Store)(nil)

// New returns an empty store.
func New() *Store { return &Store{objects: map[string]object{}} }

// Put stores a copy of data under name.
func (s *Store) Put(ctx context.Context, name string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return errorx.Wrap(err, "memory: put", errorx.KindUnavailable)
	}
	if len(data) > blob.MaxObjectSize {
		return errorx.New(errorx.KindInvalidArgument, "memory: put: the object is larger than the store holds")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[name] = object{data: slices.Clone(data), modified: time.Now()}
	return nil
}

// Get returns a copy of what name holds.
func (s *Store) Get(ctx context.Context, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, errorx.Wrap(err, "memory: get", errorx.KindUnavailable)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objects[name]
	if !ok {
		return nil, blob.ErrNotFound
	}
	return slices.Clone(o.data), nil
}

// Stream reads a copy of what name holds.
func (s *Store) Stream(ctx context.Context, name string, limit int64) (io.ReadCloser, error) {
	data, err := s.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	return blob.Limit(io.NopCloser(bytes.NewReader(data)), limit), nil
}

// Delete removes the objects names name.
func (s *Store) Delete(ctx context.Context, names []string) error {
	if err := ctx.Err(); err != nil {
		return errorx.Wrap(err, "memory: delete", errorx.KindUnavailable)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range names {
		delete(s.objects, name)
	}
	return nil
}

// List yields the objects held when it is ranged over.
func (s *Store) List(ctx context.Context) iter.Seq2[blob.Object, error] {
	return func(yield func(blob.Object, error) bool) {
		if err := ctx.Err(); err != nil {
			yield(blob.Object{}, errorx.Wrap(err, "memory: list", errorx.KindUnavailable))
			return
		}
		for _, o := range s.snapshot() {
			if !yield(o, nil) {
				return
			}
		}
	}
}

func (s *Store) snapshot() []blob.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	listed := make([]blob.Object, 0, len(s.objects))
	for _, name := range slices.Sorted(maps.Keys(s.objects)) {
		listed = append(listed, blob.Object{Name: name, Modified: s.objects[name].modified})
	}
	return listed
}
