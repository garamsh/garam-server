// Package previewtest is a preview session store in memory, with the
// rules the Postgres store's queries keep, for the tests of the
// packages that start and serve previews.
package previewtest

import (
	"context"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/preview"
)

type row struct {
	token, code string
	codeUntil   time.Time
	session     preview.Session
}

// Store keeps preview sessions in memory.
type Store struct {
	mu   sync.Mutex
	rows []*row
}

var _ preview.Store = (*Store)(nil)

// Len answers how many sessions are kept, lapsed ones among them.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}

// Create implements preview.Store.
func (s *Store) Create(_ context.Context, codeHash, tokenHash []byte, codeExpiresAt time.Time, ps preview.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, &row{token: string(tokenHash), code: string(codeHash), codeUntil: codeExpiresAt, session: ps})
	return nil
}

// Redeem implements preview.Store.
func (s *Store) Redeem(_ context.Context, codeHash, tokenHash []byte, t preview.Target, now time.Time) (preview.Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rows {
		if r.code != "" && r.code == string(codeHash) && r.codeUntil.After(now) && r.session.ExpiresAt.After(now) &&
			r.session.Target == t {
			r.code, r.token = "", string(tokenHash)
			return r.session, true, nil
		}
	}
	return preview.Session{}, false, nil
}

// Session implements preview.Store.
func (s *Store) Session(_ context.Context, tokenHash []byte, t preview.Target, now time.Time) (preview.Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rows {
		if r.code == "" && r.token == string(tokenHash) && r.session.ExpiresAt.After(now) && r.session.Target == t {
			return r.session, true, nil
		}
	}
	return preview.Session{}, false, nil
}

// Delete implements preview.Store.
func (s *Store) Delete(_ context.Context, tokenHash []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.rows[:0]
	for _, r := range s.rows {
		if r.token != string(tokenHash) {
			kept = append(kept, r)
		}
	}
	s.rows = kept
	return nil
}

// DeleteLapsed implements preview.Store.
func (s *Store) DeleteLapsed(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.rows[:0]
	for _, r := range s.rows {
		if r.session.ExpiresAt.After(now) {
			kept = append(kept, r)
		}
	}
	s.rows = kept
	return nil
}
