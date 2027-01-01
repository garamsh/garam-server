// Package postgres keeps the rows of companies' files in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/orgexport/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// patience is how long an export waits its turn by size. One that
// waited longer goes before any.
const patience = time.Hour

// Keys runs a transaction with the keys the files' keys are sealed
// under.
type Keys interface {
	WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
}

// Store implements orgexport.Repository.
type Store struct {
	pool *pgxpool.Pool
	keys Keys
}

var _ orgexport.Repository = (*Store)(nil)

// New constructs the store. keys derive as [seal.Exports] does.
func New(pool *pgxpool.Pool, keys Keys) *Store { return &Store{pool: pool, keys: keys} }

func (s *Store) reads() *db.Queries { return db.New(s.pool) }

func (s *Store) transact(ctx context.Context, what string, fn func(q *db.Queries) error) error {
	return pgxerr.Classify(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(db.New(tx)) }), what, nil, nil)
}

// Prepare implements orgexport.Repository.
func (s *Store) Prepare(ctx context.Context, org, by grn.GRN, weight int64) (orgexport.Export, error) {
	const op = "ask for a company's file"
	id := uuid.New()
	out := orgexport.Export{ID: id.String(), AskedBy: by, State: orgexport.Preparing}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		// Held until the row is there, so that one who stops being an
		// owner meanwhile ends it.
		if _, err := q.HoldOwner(ctx, db.HoldOwnerParams{OrgGrn: org.String(), UserGrn: by.String()}); err != nil {
			return pgxerr.Classify(err, op, orgexport.ErrNotOwner, nil)
		}
		at, err := q.Insert(ctx, db.InsertParams{ID: uid(id), OrgGrn: org.String(), AskedBy: by.String(), Weight: weight})
		out.AskedAt = at.Time
		return pgxerr.Classify(err, op, nil, orgexport.ErrPreparing)
	})
	if err != nil {
		return orgexport.Export{}, pgxerr.Classify(err, op, nil, nil)
	}
	return out, nil
}

// List implements orgexport.Repository.
func (s *Store) List(ctx context.Context, org grn.GRN, most int) ([]orgexport.Export, error) {
	const op = "list a company's files"
	rows, err := s.reads().List(ctx, db.ListParams{OrgGrn: org.String(), Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]orgexport.Export, len(rows))
	for i, r := range rows {
		by, err := grn.Parse(r.AskedBy)
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
		out[i] = orgexport.Export{
			ID: idString(r.ID), AskedBy: by, State: orgexport.State(r.State), AskedAt: r.AskedAt.Time,
			ReadyAt: timeOf(r.ReadyAt), EndedAt: timeOf(r.EndedAt), Size: r.Size.Int64, Passed: int(r.Passed),
		}
	}
	return out, nil
}

// Passed implements orgexport.Repository.
func (s *Store) Passed(ctx context.Context, org grn.GRN, id string) ([]orgexport.Item, error) {
	export, err := exportID(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.reads().ListPassed(ctx, db.ListPassedParams{OrgGrn: org.String(), ExportID: export})
	if err != nil {
		return nil, pgxerr.Classify(err, "list what a company's file has not", nil, nil)
	}
	out := make([]orgexport.Item, len(rows))
	for i, r := range rows {
		out[i] = orgexport.Item{Kind: r.Kind, ID: r.ItemID}
	}
	return out, nil
}

// Cancel implements orgexport.Repository.
func (s *Store) Cancel(ctx context.Context, org grn.GRN, id string) error {
	return s.end(ctx, org, id, orgexport.Preparing, orgexport.Canceled)
}

// Delete implements orgexport.Repository.
func (s *Store) Delete(ctx context.Context, org grn.GRN, id string) error {
	return s.end(ctx, org, id, orgexport.Ready, orgexport.Deleted)
}

func (s *Store) end(ctx context.Context, org grn.GRN, id string, now, next orgexport.State) error {
	export, err := exportID(id)
	if err != nil {
		return err
	}
	n, err := s.reads().End(ctx, db.EndParams{OrgGrn: org.String(), ID: export, Now: string(now), Next: string(next)})
	if err != nil {
		return pgxerr.Classify(err, "end a company's file", nil, nil)
	}
	if n == 0 {
		return orgexport.ErrNotFound
	}
	return nil
}

// File implements orgexport.Repository.
func (s *Store) File(ctx context.Context, org grn.GRN, id string) (orgexport.File, error) {
	const op = "read how a company's file is read"
	export, err := exportID(id)
	if err != nil {
		return orgexport.File{}, err
	}
	var out orgexport.File
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		r, err := q.File(ctx, db.FileParams{OrgGrn: org.String(), ID: export})
		if err != nil {
			return pgxerr.Classify(err, op, orgexport.ErrNotFound, nil)
		}
		by, err := grn.Parse(r.AskedBy)
		if err != nil {
			return errorx.Wrap(err, op, errorx.KindInternal)
		}
		out = orgexport.File{ID: idString(export), AskedBy: by, Try: int(r.Try), Size: r.Size}
		page, err := keys.Version(ctx, seal.Owner{GRN: org.String()}, r.KeyVersion, out.ID)
		if err != nil {
			return err
		}
		key, err := page.Open(keyAt(org, out.ID), r.FileKey)
		if err != nil {
			return err
		}
		if len(key) != len(out.Key) {
			return errorx.New(errorx.KindDataLoss, "the key of a company's file is not one")
		}
		copy(out.Key[:], key)
		pieces, err := q.Pieces(ctx, export)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		for _, object := range pieces {
			out.Objects = append(out.Objects, idString(object))
		}
		return nil
	})
	if err != nil {
		return orgexport.File{}, pgxerr.Classify(err, op, nil, nil)
	}
	return out, nil
}

// keyAt is where the sealed key of the file id stands.
func keyAt(org grn.GRN, id string) seal.Place {
	return seal.Place{Column: orgexport.ColumnKey, Row: org.String() + " " + id}
}

func exportID(id string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, orgexport.ErrNotFound
	}
	return uid(parsed), nil
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func idString(id pgtype.UUID) string { return uuid.UUID(id.Bytes).String() }

func timeOf(at pgtype.Timestamptz) *time.Time {
	if !at.Valid {
		return nil
	}
	return &at.Time
}

// DueObjects implements orgexport.Repository.
func (s *Store) DueObjects(ctx context.Context, after string, most int) ([]string, error) {
	from := uuid.Nil
	if after != "" {
		var err error
		if from, err = uuid.Parse(after); err != nil {
			return nil, errorx.Wrap(err, "list objects to delete", errorx.KindInvalidArgument)
		}
	}
	rows, err := s.reads().DueObjects(ctx, db.DueObjectsParams{After: uid(from), Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, "list objects to delete", nil, nil)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = idString(r)
	}
	return out, nil
}

// Deleted implements orgexport.Repository.
func (s *Store) Deleted(ctx context.Context, objects []string) error {
	ids := make([]pgtype.UUID, len(objects))
	for i, o := range objects {
		id, err := uuid.Parse(o)
		if err != nil {
			return errorx.Wrap(err, "forget deleted objects", errorx.KindInvalidArgument)
		}
		ids[i] = uid(id)
	}
	return pgxerr.Classify(s.reads().ObjectsDeleted(ctx, ids), "forget deleted objects", nil, nil)
}

// Lapse implements orgexport.Repository.
func (s *Store) Lapse(ctx context.Context, keep, giveUp time.Duration) error {
	_, err := s.reads().Lapse(ctx, db.LapseParams{KeepSeconds: keep.Seconds(), GiveUpSeconds: giveUp.Seconds()})
	return pgxerr.Classify(err, "end the files that lapsed", nil, nil)
}

// isNone says whether a query answered no row.
func isNone(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func newKey(ctx context.Context, keys seal.PageKeys, org grn.GRN, id string) (blob.UnsizedKey, []byte, int32, error) {
	key := blob.NewUnsizedKey()
	page, err := keys.Write(ctx, seal.Owner{GRN: org.String()}, id)
	if err != nil {
		return key, nil, 0, err
	}
	sealed, err := page.Seal(keyAt(org, id), key[:])
	return key, sealed, page.Version(), err
}
