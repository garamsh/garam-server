package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/orgexport/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Take implements orgexport.Repository.
func (s *Store) Take(ctx context.Context, lease time.Duration) (orgexport.Try, bool, error) {
	for {
		t, found, failed, err := s.take(ctx, lease)
		if err != nil || !found {
			return orgexport.Try{}, false, err
		}
		if !failed {
			return t, true, nil
		}
	}
}

// take holds the next export, or fails it where it was begun too often.
func (s *Store) take(ctx context.Context, lease time.Duration) (t orgexport.Try, found, failed bool, err error) {
	const op = "take a company's file to make"
	holder := uuid.New()
	err = s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		t, found, failed = orgexport.Try{}, false, false
		q := db.New(tx)
		next, err := q.Next(ctx, patience.Seconds())
		if isNone(err) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		found = true
		failures := next.Failures
		if next.Stopped {
			failures++
		}
		if failures >= orgexport.MaxFailures {
			failed = true
			return fail(ctx, q, next.OrgGrn, next.ID, failures)
		}
		org, err := grn.Parse(next.OrgGrn)
		if err != nil {
			return errorx.Wrap(err, op, errorx.KindInternal)
		}
		id := idString(next.ID)
		key, sealed, version, err := newKey(ctx, keys, org, id)
		if err != nil {
			return err
		}
		if err := q.ClearPieces(ctx, next.ID); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		number, err := q.Take(ctx, db.TakeParams{
			ID: next.ID, Failures: failures, Holder: uid(holder), LeaseSeconds: lease.Seconds(), FileKey: sealed, KeyVersion: version,
		})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		t = orgexport.Try{ID: id, Org: org, Holder: holder.String(), Number: int(number), Key: key}
		return nil
	})
	return t, found, failed, pgxerr.Classify(err, op, nil, nil)
}

// heldBy are a try's export and its holder as the queries take them.
func heldBy(t orgexport.Try) (id, holder pgtype.UUID, err error) {
	if id, err = exportID(t.ID); err != nil {
		return id, holder, err
	}
	parsed, err := uuid.Parse(t.Holder)
	if err != nil {
		return id, holder, orgexport.ErrEnded
	}
	return id, uid(parsed), nil
}

// mine is ErrEnded where a statement on the caller's export changed no
// row.
func mine(n int64, err error, op string) error {
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if n == 0 {
		return orgexport.ErrEnded
	}
	return nil
}

// Renew implements orgexport.Repository.
func (s *Store) Renew(ctx context.Context, t orgexport.Try, lease time.Duration) error {
	id, holder, err := heldBy(t)
	if err != nil {
		return err
	}
	n, err := s.reads().Renew(ctx, db.RenewParams{ID: id, Holder: holder, LeaseSeconds: lease.Seconds()})
	return mine(n, err, "hold a company's file")
}

// Held implements orgexport.Repository.
func (s *Store) Held(ctx context.Context, t orgexport.Try) error {
	id, holder, err := heldBy(t)
	if err != nil {
		return err
	}
	held, err := s.reads().Held(ctx, db.HeldParams{ID: id, Holder: holder})
	if err != nil {
		return pgxerr.Classify(err, "read who makes a company's file", nil, nil)
	}
	if !held {
		return orgexport.ErrEnded
	}
	return nil
}

// NamePiece implements orgexport.Repository.
func (s *Store) NamePiece(ctx context.Context, t orgexport.Try, number int, hold time.Duration) (string, error) {
	id, holder, err := heldBy(t)
	if err != nil {
		return "", err
	}
	object := uuid.New()
	n, err := s.reads().NamePiece(ctx, db.NamePieceParams{
		ExportID: id, Holder: holder, Number: int32(number), ObjectID: uid(object), HoldSeconds: hold.Seconds(),
	})
	return object.String(), mine(n, err, "name a piece of a company's file")
}

// Finish implements orgexport.Repository.
func (s *Store) Finish(ctx context.Context, t orgexport.Try, size int64, pieces, passed int, named []orgexport.Item) error {
	const op = "end the making of a company's file"
	id, holder, err := heldBy(t)
	if err != nil {
		return err
	}
	return s.transact(ctx, op, func(q *db.Queries) error {
		if err := q.LockOpen(ctx, id); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		org, err := q.LockHeld(ctx, db.LockHeldParams{ID: id, Holder: holder})
		if err != nil {
			return pgxerr.Classify(err, op, orgexport.ErrEnded, nil)
		}
		kept, err := q.CountPieces(ctx, id)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if int(kept) != pieces {
			return errorx.New(errorx.KindInternal, "a company's file has not the pieces it was written in")
		}
		if err := q.PiecesStored(ctx, id); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := pass(ctx, q, id, named); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := q.DeleteReady(ctx, org); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return pgxerr.Classify(q.Ready(ctx, db.ReadyParams{ID: id, Size: size, Passed: int32(passed)}), op, nil, nil)
	})
}

func pass(ctx context.Context, q *db.Queries, id pgtype.UUID, named []orgexport.Item) error {
	kinds, items, on := make([]string, len(named)), make([]string, len(named)), make([]string, len(named))
	for i, item := range named {
		kinds[i], items[i] = item.Kind, item.ID
		if !item.On.IsZero() {
			on[i] = item.On.String()
		}
	}
	return q.Pass(ctx, db.PassParams{ExportID: id, Kinds: kinds, ItemIds: items, OnGrns: on})
}

// GiveBack implements orgexport.Repository.
func (s *Store) GiveBack(ctx context.Context, t orgexport.Try, failed bool) error {
	id, holder, err := heldBy(t)
	if err != nil {
		return err
	}
	var one int32
	if failed {
		one = 1
	}
	n, err := s.reads().Release(ctx, db.ReleaseParams{ID: id, Holder: holder, Failed: one})
	return mine(n, err, "give a company's file back")
}

// Abandon implements orgexport.Repository.
func (s *Store) Abandon(ctx context.Context, t orgexport.Try) error {
	id, holder, err := heldBy(t)
	if err != nil {
		return err
	}
	const op = "fail a company's file"
	return s.transact(ctx, op, func(q *db.Queries) error {
		org, err := q.LockHeld(ctx, db.LockHeldParams{ID: id, Holder: holder})
		if err != nil {
			return pgxerr.Classify(err, op, orgexport.ErrEnded, nil)
		}
		return fail(ctx, q, org, id, orgexport.MaxFailures)
	})
}
