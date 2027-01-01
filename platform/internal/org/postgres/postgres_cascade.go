package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// deleteRecording runs a delete that cascades in a transaction of its
// own, which holds the organization,
// and records the marks that transaction raised before it commits
// for a request that asked (policyfeed.WithRaised). The cascade marks
// each group, project, bot, operator and member it takes with the
// row, which no handler can name before it runs (ADR-0165 item 3). A
// caller that asked for no collection gets the same single DELETE,
// which was one transaction before and is one now; the extra round
// trips are begin and commit, and the record reads nothing.
func (s *Store) deleteRecording(
	ctx context.Context, op string, orgGRN grn.GRN, notFound error, del func(q *db.Queries) (int64, error),
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, notFound, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := hold(ctx, tx, orgGRN); err != nil {
		return err
	}
	if err := deleteRecordingIn(ctx, tx, s.q.WithTx(tx), op, notFound, del); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(pgxerr.Classify(err, op, notFound, nil), op)
	}
	return nil
}

// deleteRecordingIn is deleteRecording in the transaction q runs in,
// which the caller commits.
func deleteRecordingIn(
	ctx context.Context, tx pgx.Tx, q *db.Queries, op string, notFound error, del func(q *db.Queries) (int64, error),
) error {
	n, err := del(q)
	if err := classifyRows(n, err, op, notFound); err != nil {
		return err
	}
	return policyfeedpg.Record(ctx, tx)
}

// hold takes the lock on the organization's pages (LockPages). Every
// transaction here that changes who is in an organization or what they
// may do takes it before any row, so that what one of them read stands
// until it wrote, and is held to what its request asked (ADR-0473
// decision 7).
func hold(ctx context.Context, tx pgx.Tx, orgGRN grn.GRN) error {
	return orgfencepg.Hold(ctx, tx, orgGRN)
}

// holding is inTx for a change of the organization, which it holds.
func (s *Store) holding(ctx context.Context, op string, orgGRN grn.GRN, do func(q *db.Queries) error) error {
	return s.inTx(ctx, op, func(tx pgx.Tx) error {
		if err := hold(ctx, tx, orgGRN); err != nil {
			return err
		}
		return do(s.q.WithTx(tx))
	})
}

// inTx runs do in a transaction of its own and commits what it did.
func (s *Store) inTx(ctx context.Context, op string, do func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := do(tx); err != nil {
		return err
	}
	return pgxerr.Classify(tx.Commit(ctx), op, nil, nil)
}

// changeMembership runs change, which puts a member in a group or a
// project or takes one out, and answers the rows it changed. It holds the
// org's pages: the row marks the member and the bots they own, as a list
// of a page that names them does.
func (s *Store) changeMembership(ctx context.Context, op string, orgGRN grn.GRN, change func(q *db.Queries) (int64, error)) (int64, error) {
	var n int64
	err := s.holding(ctx, op, orgGRN, func(q *db.Queries) error {
		var err error
		n, err = change(q)
		return pgxerr.Classify(err, op, nil, nil)
	})
	return n, err
}
