package photo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"

	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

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
	// May answers ErrNotFound where who may not read the photo at id.
	May(ctx context.Context, who grn.GRN, id string) error
	// Read answers the photo at id to who.
	Read(ctx context.Context, who grn.GRN, id string) ([]byte, error)
	// Clear deletes the objects of photos that are nobody's.
	Clear(ctx context.Context) error
}

type service struct {
	rows  Repository
	store blob.Store
	// drawing holds a place for each upload being decoded.
	drawing chan struct{}
}

// NewService keeps photos in store, which is nil where the deployment
// names none.
func NewService(rows Repository, store blob.Store) Service {
	return &service{rows: rows, store: store, drawing: make(chan struct{}, MaxDrawing)}
}

func (s *service) Set(ctx context.Context, who grn.GRN, upload []byte) (string, error) {
	if s.store == nil {
		return "", ErrUnavailable
	}
	picture, err := s.draw(upload)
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
	key := cowork.NewFileKey()
	sealed, err := cowork.SealPiece(key, piece(who, id, len(picture)), picture)
	if err != nil {
		return "", errorx.Wrap(err, "photo: seal", errorx.KindInternal)
	}
	if err := s.store.Put(ctx, ObjectPrefix+id, sealed); err != nil {
		return "", errorx.Wrap(err, "photo: store", errorx.KindUnavailable)
	}
	if err := s.rows.Attach(ctx, who, id, Sealing{Key: key, Size: len(picture)}); err != nil {
		return "", err
	}
	s.clearNow(ctx)
	return id, nil
}

// draw is remade where a place is free, and ErrBusy where none is.
func (s *service) draw(upload []byte) ([]byte, error) {
	select {
	case s.drawing <- struct{}{}:
		defer func() { <-s.drawing }()
		return remade(upload)
	default:
		return nil, ErrBusy
	}
}

func (s *service) Remove(ctx context.Context, who grn.GRN) error {
	if err := s.rows.Detach(ctx, who); err != nil {
		return err
	}
	s.clearNow(ctx)
	return nil
}

// clearNow deletes what a change just left nobody's. The change stands
// whether or not it works, and the sweep tries again.
func (s *service) clearNow(ctx context.Context) {
	if err := s.Clear(context.WithoutCancel(ctx)); err != nil {
		slog.WarnContext(ctx, "old photos were not removed", slog.String("error", err.Error()))
	}
}

func (s *service) Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error) {
	return s.rows.Of(ctx, users)
}

func (s *service) May(ctx context.Context, who grn.GRN, id string) error {
	_, err := s.rows.Readable(ctx, who, id)
	return err
}

func (s *service) Read(ctx context.Context, who grn.GRN, id string) ([]byte, error) {
	held, err := s.rows.Readable(ctx, who, id)
	switch {
	case err != nil:
		return nil, err
	case s.store == nil:
		return nil, ErrUnavailable
	}
	sealed, err := s.store.Get(ctx, ObjectPrefix+id)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, errorx.Wrap(err, "photo: read", errorx.KindUnavailable)
	}
	picture, err := cowork.OpenPiece(held.Key, piece(held.Owner, id, held.Size), sealed)
	if err != nil {
		return nil, errorx.Wrap(err, "photo: open", errorx.KindDataLoss)
	}
	return picture, nil
}

// Clear goes over every photo due. One whose object the store does not
// delete keeps its row for the next time and holds back no other.
func (s *service) Clear(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	var (
		after   string
		refused error
	)
	for {
		ids, err := s.rows.Cleared(ctx, after, clearBatch)
		if err != nil || len(ids) == 0 {
			return errors.Join(err, refused)
		}
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = ObjectPrefix + id
		}
		// The object goes before its row, so that one which stays is
		// tried again.
		remain := map[string]bool{}
		if err := s.store.Delete(ctx, names); err != nil {
			refused = errorx.Wrap(err, "photo: clear", errorx.KindUnavailable)
			var some *blob.NotDeletedError
			if !errors.As(err, &some) {
				return refused
			}
			for _, name := range some.Names {
				remain[name] = true
			}
		}
		gone := make([]string, 0, len(ids))
		for i, id := range ids {
			if !remain[names[i]] {
				gone = append(gone, id)
			}
		}
		if err := s.rows.Forget(ctx, gone); err != nil {
			return errors.Join(err, refused)
		}
		if len(ids) < clearBatch {
			return refused
		}
		after = ids[len(ids)-1]
	}
}
