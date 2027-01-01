// Package memory is a source of email held in memory, for tests.
package memory

import (
	"bytes"
	"context"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam/lib/errorx"
)

// Hidden is how long a taken email is hidden from others.
const Hidden = time.Minute

type waiting struct {
	taken source.Taken
	raw   []byte
	until time.Time
}

// Source implements source.Source.
type Source struct {
	now func() time.Time

	mu     sync.Mutex
	emails []*waiting
}

var _ source.Source = (*Source)(nil)

// New answers a source where no email waits.
func New(now func() time.Time) *Source { return &Source{now: now} }

// Deliver puts an email at the source. Its size is the raw text's.
func (s *Source) Deliver(t source.Taken, raw []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Size = int64(len(raw))
	s.emails = append(s.emails, &waiting{taken: t, raw: raw})
}

// Take implements source.Source.
func (s *Source) Take(context.Context) (source.Taken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, e := range s.emails {
		if now.Before(e.until) {
			continue
		}
		e.until = now.Add(Hidden)
		e.taken.Tries++
		return e.taken, nil
	}
	return source.Taken{}, source.ErrNone
}

// Open implements source.Source.
func (s *Source) Open(_ context.Context, t source.Taken) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(t.ID)
	if i < 0 {
		return nil, errorx.New(errorx.KindNotFound, "the source has no such email")
	}
	if len(s.emails[i].raw) > source.MaxRaw {
		return nil, source.ErrTooLarge
	}
	return io.NopCloser(bytes.NewReader(s.emails[i].raw)), nil
}

// Later implements source.Source.
func (s *Source) Later(_ context.Context, t source.Taken, after time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(t.ID); i >= 0 {
		s.emails[i].until = s.now().Add(after)
	}
	return nil
}

// Done implements source.Source.
func (s *Source) Done(_ context.Context, t source.Taken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(t.ID); i >= 0 {
		s.emails = slices.Delete(s.emails, i, i+1)
	}
	return nil
}

func (s *Source) find(id string) int {
	return slices.IndexFunc(s.emails, func(e *waiting) bool { return e.taken.ID == id })
}
