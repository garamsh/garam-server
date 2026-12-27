// Package postgres keeps which photo is whose in PostgreSQL.
package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/photo/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Store is a photo.Repository over PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
	keys sealedtext.KeySpace
}

var _ photo.Repository = (*Store)(nil)

// New keeps photos' rows in pool, their keys sealed under keys.
func New(pool *pgxpool.Pool, keys sealedtext.KeySpace) *Store { return &Store{pool: pool, keys: keys} }

// Reserve implements photo.Repository.
func (s *Store) Reserve(ctx context.Context, id string, lapses time.Duration) error {
	err := db.New(s.pool).Reserve(ctx, db.ReserveParams{ID: id, Seconds: lapses.Seconds()})
	return pgxerr.Classify(err, "reserve a photo", nil, nil)
}

// Attach implements photo.Repository.
func (s *Store) Attach(ctx context.Context, who grn.GRN, id string, with photo.Sealing) error {
	const op = "attach a photo"
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		q := db.New(tx)
		if err := q.Bound(ctx); err != nil {
			return err
		}
		if _, err := q.Hold(ctx, who.String()); err != nil {
			return err
		}
		if err := q.Detach(ctx, who.String()); err != nil {
			return err
		}
		key, err := keys.Write(ctx, seal.Owner{GRN: who.String(), Person: true})
		if err != nil {
			return err
		}
		wrapping, err := keyOf(key, id)
		if err != nil {
			return err
		}
		sealed, err := wrapping.Seal(keyAt(who, id), with.Key[:])
		if err != nil {
			return err
		}
		n, err := q.Attach(ctx, db.AttachParams{
			ID: id, UserGrn: who.String(), PhotoKey: sealed, KeyVersion: key.Version(), Size: int32(with.Size),
		})
		if err == nil && n == 0 {
			return photo.ErrBusy
		}
		return err
	})
	if pgxerr.IsLockTimeout(err) {
		return photo.ErrBusy
	}
	return pgxerr.Classify(err, op, photo.ErrNotFound, nil)
}

// Detach implements photo.Repository.
func (s *Store) Detach(ctx context.Context, who grn.GRN) error {
	return pgxerr.Classify(db.New(s.pool).Detach(ctx, who.String()), "detach a photo", nil, nil)
}

// Of implements photo.Repository.
func (s *Store) Of(ctx context.Context, users []grn.GRN) (map[grn.GRN]string, error) {
	const op = "read the photos of people"
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.String()
	}
	rows, err := db.New(s.pool).PhotosOf(ctx, names)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	of := make(map[grn.GRN]string, len(rows))
	for _, r := range rows {
		who, err := grn.Parse(r.UserGrn)
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
		of[who] = r.ID
	}
	return of, nil
}

// Readable implements photo.Repository.
func (s *Store) Readable(ctx context.Context, who grn.GRN, id string) (photo.Held, error) {
	const op = "read whose a photo is"
	var held photo.Held
	err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		row, err := db.New(tx).Readable(ctx, db.ReadableParams{ID: id, Reader: who.String()})
		if err != nil {
			return err
		}
		owner, err := grn.Parse(row.UserGrn)
		if err != nil {
			return errorx.Wrap(err, op, errorx.KindInternal)
		}
		key, err := keys.Version(ctx, seal.Owner{GRN: row.UserGrn, Person: true}, row.KeyVersion)
		if err != nil {
			return err
		}
		wrapping, err := keyOf(key, id)
		if err != nil {
			return err
		}
		opened, err := wrapping.Open(keyAt(owner, id), row.PhotoKey)
		if err != nil {
			return err
		}
		held = photo.Held{Owner: owner, Sealing: photo.Sealing{Size: int(row.Size)}}
		if len(opened) != len(held.Key) {
			return errorx.New(errorx.KindDataLoss, "the key of a photo is not one")
		}
		copy(held.Key[:], opened)
		return nil
	})
	return held, pgxerr.Classify(err, op, photo.ErrNotFound, nil)
}

// keyOf derives what seals the key of the photo at id, by the address
// in the form the rotation reads it.
func keyOf(key seal.SpaceKey, id string) (*seal.Page, error) {
	row, err := uuid.Parse(id)
	if err != nil {
		return nil, errorx.Wrap(err, "photo address", errorx.KindInternal)
	}
	return key.Derive(seal.Photos, row.String())
}

// keyAt is where a photo's sealed key stands, as the rotation binds it.
func keyAt(who grn.GRN, id string) seal.Place {
	return seal.Place{Column: photo.ColumnKey, Row: who.String() + " " + id}
}

// Cleared implements photo.Repository.
func (s *Store) Cleared(ctx context.Context, after string, most int) ([]string, error) {
	ids, err := db.New(s.pool).Cleared(ctx, db.ClearedParams{After: after, Most: int32(most)})
	return ids, pgxerr.Classify(err, "read the photos to clear", nil, nil)
}

// Forget implements photo.Repository.
func (s *Store) Forget(ctx context.Context, ids []string) error {
	return pgxerr.Classify(db.New(s.pool).Forget(ctx, ids), "forget cleared photos", nil, nil)
}
