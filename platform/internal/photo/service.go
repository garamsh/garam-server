package photo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// objectPrefix begins every object's name. The sweep of Cowork files,
// which share the store, deletes objects named as a file's piece is, and
// leaves every other name.
const objectPrefix = "photo-"

const (
	// reservedFor is longer than storing one object takes.
	reservedFor = 2 * blob.CallLimit
	// clearBatch is how many are cleared at a time.
	clearBatch = 100
)

// Service is what the domain offers.
type Service interface {
	// Set makes upload the photo of who and answers its address.
	Set(ctx context.Context, who grn.GRN, upload []byte) (string, error)
	// Remove leaves who without a photo.
	Remove(ctx context.Context, who grn.GRN) error
	// Of answers the address of the photo of each of users that has one.
	Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error)
	// Read answers the photo at id to who.
	Read(ctx context.Context, who grn.GRN, id string) ([]byte, error)
	// Clear deletes the objects of photos that are nobody's.
	Clear(ctx context.Context) error
}

type service struct {
	rows  Repository
	store blob.Store
}

// NewService keeps photos in store, which is nil where the deployment
// names none.
func NewService(rows Repository, store blob.Store) Service {
	return &service{rows: rows, store: store}
}

func (s *service) Set(ctx context.Context, who grn.GRN, upload []byte) (string, error) {
	if s.store == nil {
		return "", ErrUnavailable
	}
	picture, err := remade(upload)
	if err != nil {
		return "", err
	}
	var drawn [16]byte
	if _, err := rand.Read(drawn[:]); err != nil {
		return "", errorx.Wrap(err, "photo: draw an address", errorx.KindInternal)
	}
	id := hex.EncodeToString(drawn[:])
	// The row stands before the object, so that no object is stored
	// which nothing would clear.
	if err := s.rows.Reserve(ctx, id, reservedFor); err != nil {
		return "", err
	}
	if err := s.store.Put(ctx, objectPrefix+id, picture); err != nil {
		return "", errorx.Wrap(err, "photo: store", errorx.KindUnavailable)
	}
	if err := s.rows.Attach(ctx, who, id); err != nil {
		return "", err
	}
	return id, nil
}

func (s *service) Remove(ctx context.Context, who grn.GRN) error {
	return s.rows.Detach(ctx, who)
}

func (s *service) Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error) {
	return s.rows.Of(ctx, users)
}

func (s *service) Read(ctx context.Context, who grn.GRN, id string) ([]byte, error) {
	ok, err := s.rows.Readable(ctx, who, id)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, ErrNotFound
	case s.store == nil:
		return nil, ErrUnavailable
	}
	picture, err := s.store.Get(ctx, objectPrefix+id)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, errorx.Wrap(err, "photo: read", errorx.KindUnavailable)
	}
	return picture, nil
}

func (s *service) Clear(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	for {
		ids, err := s.rows.Cleared(ctx, clearBatch)
		if err != nil || len(ids) == 0 {
			return err
		}
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = objectPrefix + id
		}
		// The object goes before its row, so that one which stays is
		// tried again.
		if err := s.store.Delete(ctx, names); err != nil {
			return errorx.Wrap(err, "photo: clear", errorx.KindUnavailable)
		}
		if err := s.rows.Forget(ctx, ids); err != nil {
			return err
		}
		if len(ids) < clearBatch {
			return nil
		}
	}
}
