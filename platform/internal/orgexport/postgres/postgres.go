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
	"github.com/garamsh/garam-server/platform/internal/listfilter"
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
	var refused error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		refused = fn(db.New(tx))
		return refused
	})
	if refused != nil {
		return refused
	}
	return pgxerr.Classify(err, what, nil, nil)
}

// Prepare implements orgexport.Repository.
func (s *Store) Prepare(ctx context.Context, org, by grn.GRN, weight, room int64) (orgexport.Export, error) {
	const op = "ask for a company's file"
	id := uuid.New()
	out := orgexport.Export{ID: id.String(), AskedBy: by, State: orgexport.Preparing}
	err := s.transact(ctx, op, func(q *db.Queries) error {
		if err := q.Queue(ctx); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := holdOwner(ctx, q, org, by); err != nil {
			return err
		}
		has, err := q.Room(ctx, db.RoomParams{
			OrgGrn: org.String(), WhileSeconds: orgexport.BegunWhile.Seconds(), Most: orgexport.MaxBegun,
		})
		switch {
		case err != nil:
			return pgxerr.Classify(err, op, nil, nil)
		case has.Preparing:
			return orgexport.ErrPreparing
		case has.FullForSeconds > 0:
			return &orgexport.LimitError{After: time.Duration(has.FullForSeconds * float64(time.Second))}
		case has.Held > 0 && has.Held+weight > room:
			// One larger than the room alone is made while there is no
			// other.
			return orgexport.ErrBusy
		}
		at, err := q.Insert(ctx, db.InsertParams{ID: uid(id), OrgGrn: org.String(), AskedBy: by.String(), Weight: weight})
		if err != nil {
			return pgxerr.Classify(err, op, nil, orgexport.ErrPreparing)
		}
		out.AskedAt = at.Time
		return tell(ctx, q, org, uid(id), orgexport.ActAsked)
	})
	if err != nil {
		return orgexport.Export{}, err
	}
	return out, nil
}

// holdOwner is ErrNotOwner where who is no active owner of org. One who
// stops being an owner meanwhile does so after the transaction, and ends
// what it wrote.
func holdOwner(ctx context.Context, q *db.Queries, org, who grn.GRN) error {
	_, err := q.HoldOwner(ctx, db.HoldOwnerParams{OrgGrn: org.String(), UserGrn: who.String()})
	return pgxerr.Classify(err, "read who owns an organization", orgexport.ErrNotOwner, nil)
}

// tell writes a row of the Inbox for everybody who runs org.
func tell(ctx context.Context, q *db.Queries, org grn.GRN, export pgtype.UUID, act orgexport.Act) error {
	return pgxerr.Classify(q.TellCompany(ctx, db.TellCompanyParams{
		OrgGrn: org.String(), ExportID: export, Link: orgexport.Link(org, idString(export)), Company: string(act),
	}), "tell who runs an organization", nil, nil)
}

// Downloaded implements orgexport.Repository.
func (s *Store) Downloaded(ctx context.Context, org, by grn.GRN, id string) error {
	const op = "record a download of a company's file"
	export, err := exportID(id)
	if err != nil {
		return err
	}
	return s.transact(ctx, op, func(q *db.Queries) error {
		// In the order in which an owner who is taken down ends the file.
		if err := holdOwner(ctx, q, org, by); err != nil {
			return err
		}
		if _, err := q.HoldReady(ctx, db.HoldReadyParams{OrgGrn: org.String(), ID: export, AskedBy: by.String()}); err != nil {
			return pgxerr.Classify(err, op, orgexport.ErrState, nil)
		}
		if err := q.RecordDownload(ctx, db.RecordDownloadParams{OrgGrn: org.String(), ID: export}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return tell(ctx, q, org, export, orgexport.ActDownloaded)
	})
}

// Readable implements orgexport.Repository.
func (s *Store) Readable(ctx context.Context, org grn.GRN, f orgexport.File) error {
	export, err := exportID(f.ID)
	if err != nil {
		return err
	}
	ok, err := s.reads().Readable(ctx, db.ReadableParams{OrgGrn: org.String(), ID: export, Try: int32(f.Try)})
	if err != nil {
		return pgxerr.Classify(err, "read whether a company's file is there", nil, nil)
	}
	if !ok {
		return orgexport.ErrEnded
	}
	return nil
}

// List implements orgexport.Repository.
func (s *Store) List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]orgexport.Export, error) {
	const op = "list a company's files"
	p := db.ListParams{OrgGrn: org.String(), Most: most(f)}
	if !f.After.IsZero() {
		at, err := f.After.Time()
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(f.After.ID)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		p.BeforeAt, p.BeforeID = pgtype.Timestamptz{Time: at, Valid: true}, uid(id)
	}
	rows, err := s.reads().List(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]orgexport.Export, len(rows))
	for i, r := range rows {
		if out[i], err = exportOf(db.GetRow(r)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Get implements orgexport.Repository.
func (s *Store) Get(ctx context.Context, org grn.GRN, id string) (orgexport.Export, error) {
	export, err := exportID(id)
	if err != nil {
		return orgexport.Export{}, err
	}
	r, err := s.reads().Get(ctx, db.GetParams{OrgGrn: org.String(), ID: export})
	if err != nil {
		return orgexport.Export{}, pgxerr.Classify(err, "read a company's file", orgexport.ErrNotFound, nil)
	}
	return exportOf(r)
}

func exportOf(r db.GetRow) (orgexport.Export, error) {
	by, err := grn.Parse(r.AskedBy)
	if err != nil {
		return orgexport.Export{}, errorx.Wrap(err, "read who asked for a company's file", errorx.KindInternal)
	}
	return orgexport.Export{
		ID: idString(r.ID), AskedBy: by, State: orgexport.State(r.State), AskedAt: r.AskedAt.Time, StartedAt: timeOf(r.StartedAt),
		ReadyAt: timeOf(r.ReadyAt), EndedAt: timeOf(r.EndedAt), Size: r.Size.Int64, Passed: int(r.Passed),
	}, nil
}

// Passed implements orgexport.Repository.
func (s *Store) Passed(ctx context.Context, org grn.GRN, id string, f listfilter.Filter) ([]orgexport.Item, error) {
	const op = "list what a company's file has not"
	export, err := exportID(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.reads().ListPassed(ctx, db.ListPassedParams{
		OrgGrn: org.String(), ExportID: export, AfterKind: f.After.Key, AfterID: f.After.ID, Most: most(f),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]orgexport.Item, len(rows))
	for i, r := range rows {
		out[i] = orgexport.Item{Kind: r.Kind, ID: r.ItemID}
		if r.OnGrn == "" {
			continue
		}
		if out[i].On, err = grn.Parse(r.OnGrn); err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
	}
	return out, nil
}

// most is a filter's limit as the queries take it.
func most(f listfilter.Filter) pgtype.Int4 {
	return pgtype.Int4{Int32: int32(f.Limit), Valid: f.Limit > 0}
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
	if n > 0 {
		return nil
	}
	e, err := s.Get(ctx, org, id)
	if err != nil {
		return err
	}
	if e.State != next {
		return orgexport.ErrState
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
			return pgxerr.Classify(err, op, orgexport.ErrState, nil)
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
	const op = "end the files that lapsed"
	if err := s.reads().Lapse(ctx, keep.Seconds()); err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for more := true; more; {
		if err := s.transact(ctx, op, func(q *db.Queries) error {
			r, err := q.Forsaken(ctx, giveUp.Seconds())
			if more = !isNone(err); !more {
				return nil
			}
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			return fail(ctx, q, r.OrgGrn, r.ID, r.Failures)
		}); err != nil {
			return err
		}
	}
	return nil
}

// fail ends the export of org as failed for good and tells who asked.
func fail(ctx context.Context, q *db.Queries, org string, export pgtype.UUID, failures int32) error {
	of, err := grn.Parse(org)
	if err != nil {
		return errorx.Wrap(err, "fail a company's file", errorx.KindInternal)
	}
	return pgxerr.Classify(q.Fail(ctx, db.FailParams{
		ID: export, Failures: failures, Link: orgexport.Link(of, idString(export)),
	}), "fail a company's file", nil, nil)
}

// HeldBytes is what every file of a company's holds, that are being
// prepared as what their organization kept.
func (s *Store) HeldBytes(ctx context.Context) (int64, error) {
	n, err := s.reads().HeldBytes(ctx)
	return n, pgxerr.Classify(err, "read what companies' files hold", nil, nil)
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
