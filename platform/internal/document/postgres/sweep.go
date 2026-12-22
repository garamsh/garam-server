package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/blob"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// SweepFiles finds the objects of the store that no row names and that
// were stored before before, hands each to found, and deletes them where
// remove is set (ADR-0385 decision 6). A database restored from earlier,
// and a prefix another deployment writes under, make objects in use look
// unknown, so nothing runs it by itself.
func (s *Store) SweepFiles(ctx context.Context, before time.Time, remove bool, found func(blob.Object) error) error {
	if s.files.Store == nil {
		return document.ErrFilesUnconfigured
	}
	var batch []blob.Object
	sweep := func() error {
		unknown, err := s.unknownObjects(ctx, batch)
		if err != nil {
			return err
		}
		names := make([]string, len(unknown))
		for i, o := range unknown {
			if err := found(o); err != nil {
				return err
			}
			names[i] = o.Name
		}
		batch = batch[:0]
		if !remove || len(names) == 0 {
			return nil
		}
		return s.files.Store.Delete(ctx, names)
	}
	// Deleting while listing is safe: a listing goes on after the last
	// name it answered.
	for o, err := range s.files.Store.List(ctx) {
		if err != nil {
			return err
		}
		if !o.Modified.Before(before) {
			continue
		}
		if batch = append(batch, o); len(batch) == clearBatch {
			if err := sweep(); err != nil {
				return err
			}
		}
	}
	return sweep()
}

// unknownObjects are those of objects that no row names. One whose name
// is not an ID is none this server made, and no row names it.
func (s *Store) unknownObjects(ctx context.Context, objects []blob.Object) ([]blob.Object, error) {
	var ids []pgtype.UUID
	for _, o := range objects {
		if id, err := nodeID(o.Name); err == nil && uuidString(id) == o.Name {
			ids = append(ids, id)
		}
	}
	unknown, err := s.reads().UnknownObjects(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read what the store's objects are of", nil, nil)
	}
	known := map[string]bool{}
	for _, id := range ids {
		known[uuidString(id)] = !slices.Contains(unknown, id)
	}
	var out []blob.Object
	for _, o := range objects {
		if !known[o.Name] {
			out = append(out, o)
		}
	}
	return out, nil
}
