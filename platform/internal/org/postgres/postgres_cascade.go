package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam/lib/errorx"
)

// deleteRecording runs a delete that cascades in a transaction of its
// own, and records the marks that transaction raised before it commits
// for a request that asked (policyfeed.WithRaised). The cascade marks
// each group, project, bot, operator and member it takes with the
// row, which no handler can name before it runs (ADR-0165 item 3). A
// caller that asked for no collection gets the same single DELETE,
// which was one transaction before and is one now; the extra round
// trips are begin and commit, and the record reads nothing.
func (s *Store) deleteRecording(
	ctx context.Context, op string, notFound error, del func(q *db.Queries) (int64, error),
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, notFound, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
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
// project or takes one out, in a transaction, and answers the rows it
// changed. change takes the lock on the org's pages first (LockPages): the
// row marks the member and the bots they own, as a list of a page that
// names them does.
func (s *Store) changeMembership(ctx context.Context, op string, change func(q *db.Queries) (int64, error)) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, pgxerr.Classify(err, op, nil, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	n, err := change(s.q.WithTx(tx))
	if err != nil {
		return 0, pgxerr.Classify(err, op, nil, nil)
	}
	return n, pgxerr.Classify(tx.Commit(ctx), op, nil, nil)
}
