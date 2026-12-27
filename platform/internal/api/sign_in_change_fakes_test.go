package api_test

import (
	"context"
	"crypto/sha256"
	"slices"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/grn"
)

// fakeSignInChange is a change to a way of who's account.
type fakeSignInChange struct {
	who grn.GRN
	authn.SignInChange
}

// wayAddedAt is when the double says the first way of an account was added.
var wayAddedAt = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func kindOfKey(key string) authn.SignInKind { return authn.SignInKind(key[:len(key)-sha256.Size]) }

func (s *fakeSignInStore) keepAddress(w authn.SignIn, address *authn.VerifiedAddress) {
	s.addresses[signInKey(w)] = address
	if address == nil || address.Relayed {
		s.f.orgs.setSignInAddress(s.held[signInKey(w)], nil)
		return
	}
	s.f.orgs.setSignInAddress(s.held[signInKey(w)], &address.Hash)
}

func (s *fakeSignInStore) RecordAddress(_ context.Context, w authn.SignIn, address *authn.VerifiedAddress) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keepAddress(w, address)
	return nil
}

func (s *fakeSignInStore) KindsOf(_ context.Context, address mail.Hash) ([]authn.SignInKind, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []authn.SignInKind
	for key := range s.held {
		if s.hasAddress(key, address) {
			out = append(out, kindOfKey(key))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// hasAddress reports whether a way verified address or, by email, is it.
func (s *fakeSignInStore) hasAddress(key string, address mail.Hash) bool {
	kept := s.addresses[key]
	return kept != nil && kept.Hash == address ||
		key == signInKey(authn.SignIn{Kind: authn.SignInEmail, Hash: address})
}

func (s *fakeSignInStore) HasAddress(_ context.Context, who grn.GRN, address mail.Hash) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, g := range s.held {
		if g == who && s.hasAddress(key, address) {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeSignInStore) List(_ context.Context, who grn.GRN) ([]authn.AccountSignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []authn.AccountSignIn
	for key, g := range s.held {
		if g == who {
			out = append(out, authn.AccountSignIn{Kind: kindOfKey(key), AddedAt: s.addedAt(key)})
		}
	}
	slices.SortFunc(out, func(a, b authn.AccountSignIn) int { return a.AddedAt.Compare(b.AddedAt) })
	return out, nil
}

// addedAt is when a way was added: wayAddedAt for one its account was made
// with.
func (s *fakeSignInStore) addedAt(key string) time.Time {
	if at, ok := s.added[key]; ok {
		return at
	}
	return wayAddedAt
}

// Add and Remove keep the rules one request meets. What they do to the
// other sign-ins and at once with others is the Postgres store's, which
// the integration tests exercise.
func (s *fakeSignInStore) Add(ctx context.Context, on *authn.Session, a authn.SignInAddition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, err := s.find(ctx, a.SignIn); err == nil {
		if g == on.User {
			return authn.ErrWayExists
		}
		return authn.ErrWayElsewhere
	}
	for key, g := range s.held {
		if g == on.User && kindOfKey(key) == a.SignIn.Kind {
			return authn.ErrWayExists
		}
	}
	if a.Verifier != "" {
		if err := s.f.credentials.Create(ctx, on.User, a.Verifier); err != nil {
			return err
		}
	}
	s.held[signInKey(a.SignIn)] = on.User
	s.added[signInKey(a.SignIn)] = time.Now()
	s.keepAddress(a.SignIn, a.Address)
	s.changed(on, a.SignIn.Kind, true)
	return nil
}

func (s *fakeSignInStore) Remove(ctx context.Context, on *authn.Session, kind authn.SignInKind) error {
	ways, err := s.List(ctx, on.User)
	if err != nil {
		return err
	}
	if err := authn.CheckRemoval(ways, on.SignedInBy, kind, time.Now()); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, g := range s.held {
		if g == on.User && kindOfKey(key) == kind {
			delete(s.held, key)
			s.changed(on, kind, false)
			return nil
		}
	}
	return authn.ErrSignInNotFound
}

func (s *fakeSignInStore) EndSignIns(_ context.Context, w authn.SignIn, until time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = append(s.ended, signInKey(w)+until.UTC().Format(time.RFC3339))
	return nil
}

func (s *fakeSignInStore) changed(on *authn.Session, kind authn.SignInKind, added bool) {
	s.changes = append(s.changes, fakeSignInChange{who: on.User,
		SignInChange: authn.SignInChange{Kind: kind, Added: added, At: wayAddedAt.Add(time.Duration(len(s.changes)) * time.Hour)}})
}

func (s *fakeSignInStore) Changes(_ context.Context, who grn.GRN) ([]authn.SignInChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []authn.SignInChange
	for _, c := range slices.Backward(s.changes) {
		if c.who == who {
			out = append(out, c.SignInChange)
		}
	}
	return out, nil
}

// fakeHeldSignInStore is an in-memory authn.HeldSignInStore over the
// stores an account's parts are in.
type fakeHeldSignInStore struct {
	f    *fixture
	mu   sync.Mutex
	rows map[string]authn.HeldSignIn
}

func (s *fakeHeldSignInStore) Hold(_ context.Context, token string, h authn.HeldSignIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h.ExpiresAt = time.Now().Add(authn.HeldSignInTTL)
	s.rows[token] = h
	return nil
}

func (s *fakeHeldSignInStore) Held(_ context.Context, token string) (authn.HeldSignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.rows[token]
	if !ok {
		return h, authn.ErrHeldSignInNotFound
	}
	return h, nil
}

func (s *fakeHeldSignInStore) Drop(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, token)
	return nil
}

// spend does do and lets token go where it succeeded.
func (s *fakeHeldSignInStore) spend(ctx context.Context, token string, do func() error) error {
	if _, err := s.Held(ctx, token); err != nil {
		return err
	}
	if err := do(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, token)
	return nil
}

func (s *fakeHeldSignInStore) SignUp(ctx context.Context, token string, a authn.Account, open authn.Opening) error {
	return s.spend(ctx, token, func() error {
		if err := s.f.signIns.CreateAccount(ctx, a); err != nil {
			return err
		}
		return s.f.sessions.open(ctx, open)
	})
}

func (s *fakeHeldSignInStore) SignIn(ctx context.Context, token string, open authn.Opening) error {
	return s.spend(ctx, token, func() error { return s.f.sessions.open(ctx, open) })
}

func (s *fakeHeldSignInStore) Add(ctx context.Context, token string, on *authn.Session, a authn.SignInAddition) error {
	return s.spend(ctx, token, func() error { return s.f.signIns.Add(ctx, on, a) })
}

// fakeSignInGrantStore keeps each grant by its session's token.
type fakeSignInGrantStore struct {
	f    *fixture
	kept map[string]string
}

func (s *fakeSignInGrantStore) Keep(ctx context.Context, token, grant string) error {
	sess, err := s.f.sessions.Get(ctx, token)
	if err != nil {
		return err
	}
	s.kept[sess.SignIn] = grant
	return nil
}

func (s *fakeSignInGrantStore) Grant(_ context.Context, signIn string) (string, error) {
	grant, ok := s.kept[signIn]
	if !ok {
		return "", authn.ErrSignInGrantNotFound
	}
	return grant, nil
}
