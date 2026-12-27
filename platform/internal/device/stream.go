package device

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Changes tells that something of a person's devices changed, whichever
// process changed it. A follower reads what it needs itself.
type Changes interface {
	Follow(owner grn.GRN) (<-chan struct{}, func())
}

// Presence is whether a device's stream is open, and when one last was.
type Presence struct {
	Device    remote.Hash
	Connected bool
	Heard     time.Time
}

// Kept is the last kept number garam was given by a sender.
type Kept struct {
	From   remote.Hash
	Number int64
}

// Named is an envelope that waits, without its bytes.
type Named struct {
	Place
	// Head and Body are the hashes of its head and of its ciphertext.
	// Body is zero for a kept one that ended.
	Head, Body remote.Hash
}

// Ended reports whether only the head is left.
func (n Named) Ended() bool { return n.Body == remote.Hash{} }

// OpenStream makes the caller's stream the one of owner's device id,
// and answers its name. The one before is no longer it.
func (s *Service) OpenStream(ctx context.Context, owner grn.GRN, id remote.Hash) (string, error) {
	return s.store.OpenStream(ctx, owner, id)
}

// BeatStream notes that the stream is heard of, and reports false where
// it is no longer its device's.
func (s *Service) BeatStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) (bool, error) {
	return s.store.BeatStream(ctx, owner, id, stream)
}

// CloseStream ends the stream, where it is still its device's.
func (s *Service) CloseStream(ctx context.Context, owner grn.GRN, id remote.Hash, stream string) error {
	return s.store.CloseStream(ctx, owner, id, stream)
}

// Presences answers each of owner's devices that ever opened a stream.
func (s *Service) Presences(ctx context.Context, owner grn.GRN) ([]Presence, error) {
	return s.store.Presences(ctx, owner)
}

// KeptNumbers answers the last kept number of each listed sender to
// owner's device id.
func (s *Service) KeptNumbers(ctx context.Context, owner grn.GRN, id remote.Hash) ([]Kept, error) {
	return s.store.KeptNumbers(ctx, owner, id)
}

// Names answers what waits for owner's device id, without the bytes.
func (s *Service) Names(ctx context.Context, owner grn.GRN, id remote.Hash) ([]Named, error) {
	return s.store.Names(ctx, owner, id)
}

// Read answers one envelope that waits for owner's device id, and false
// where it no longer does.
func (s *Service) Read(ctx context.Context, owner grn.GRN, id remote.Hash, at Place) (remote.Envelope, bool, error) {
	return s.store.Read(ctx, owner, id, at)
}
