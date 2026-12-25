package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/account/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ account.Restorer = (*Store)(nil)

// Ledger implements account.Restorer, as of one moment.
func (s *Store) Ledger(ctx context.Context) (account.Ledger, error) {
	l := account.Ledger{Waiting: []account.Waiting{}, Events: []account.LedgerEvent{}, Owners: map[string][]string{}}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := db.New(tx)
		waiting, err := q.WaitingAccounts(ctx)
		if err != nil {
			return err
		}
		for _, w := range waiting {
			row := account.Waiting{Account: w.Grn, AskedAt: w.DeletionRequestedAt.Time, DueAt: w.DeletionDueAt.Time}
			if w.DeletionStartedAt.Valid {
				row.StartedAt = &w.DeletionStartedAt.Time
			}
			l.Waiting = append(l.Waiting, row)
		}
		events, err := q.DeletionEvents(ctx)
		if err != nil {
			return err
		}
		for _, e := range events {
			l.Events = append(l.Events, account.LedgerEvent{Account: e.SubjectGrn, Change: e.Change, At: e.RecordedAt.Time})
		}
		owners, err := q.ActiveOwners(ctx)
		if err != nil {
			return err
		}
		for _, o := range owners {
			l.Owners[o.OrgGrn] = append(l.Owners[o.OrgGrn], o.UserGrn)
		}
		return nil
	})
	if err != nil {
		return account.Ledger{}, pgxerr.Classify(err, "read the ledger of deletions", nil, nil)
	}
	return l, nil
}

// Restore implements account.Restorer. The records come first, so a run
// that stops half-way has lost none of who was erased.
func (s *Store) Restore(ctx context.Context, l account.Ledger) error {
	const op = "restore the ledger of deletions"
	stands := map[string]account.Waiting{}
	for _, w := range l.Waiting {
		stands[w.Account] = w
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		for _, e := range l.Events {
			if err := q.RestoreEvent(ctx, db.RestoreEventParams{SubjectGrn: e.Account, Change: e.Change, RecordedAt: pgxtype.Timestamptz(e.At)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for _, e := range l.Events {
		if e.Change == account.EventDeleted {
			stands[e.Account] = account.Waiting{Account: e.Account, AskedAt: e.At, DueAt: e.At, StartedAt: &e.At}
		}
	}

	held, err := db.New(s.pool).WaitingAccounts(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for _, h := range held {
		if _, still := stands[h.Grn]; still {
			continue
		}
		if err := s.settle(ctx, h.Grn, func(tx pgx.Tx, who grn.GRN) error {
			return each(ctx, who.String(), db.New(tx).ResumeMemberships, db.New(tx).CancelDeletion)
		}); err != nil {
			return err
		}
	}
	for _, w := range stands {
		if err := s.settle(ctx, w.Account, func(tx pgx.Tx, who grn.GRN) error { return stand(ctx, tx, who, w, l.Owners) }); err != nil {
			return err
		}
	}
	return nil
}

// settle does do with the account held, or nothing where the backup is
// from before the account was made or after it was erased.
func (s *Store) settle(ctx context.Context, account string, do func(tx pgx.Tx, who grn.GRN) error) error {
	const op = "restore a deletion"
	who, err := grn.Parse(account)
	if err != nil {
		return errorx.Wrap(err, op, errorx.KindInvalidArgument)
	}
	err = s.hold(ctx, op, who, func(tx pgx.Tx, _ user.Deletion) error { return do(tx, who) })
	if errors.Is(err, user.ErrUserNotFound) {
		return nil
	}
	return err
}

// stand makes the deletion w stand in tx, and hands each organization who
// alone owns to its owners.
func stand(ctx context.Context, tx pgx.Tx, who grn.GRN, w account.Waiting, owners map[string][]string) error {
	q := db.New(tx)
	started := pgtype.Timestamptz{}
	if w.StartedAt != nil {
		started = pgxtype.Timestamptz(*w.StartedAt)
	}
	if err := q.RestoreDeletion(ctx, db.RestoreDeletionParams{
		Grn: who.String(), RequestedAt: pgxtype.Timestamptz(w.AskedAt), DueAt: pgxtype.Timestamptz(w.DueAt), StartedAt: started,
	}); err != nil {
		return err
	}
	owned, err := ownedAlone(ctx, q, who)
	if err != nil {
		return err
	}
	for _, o := range owned {
		for _, owner := range owners[o.GRN.String()] {
			if err := q.HandOver(ctx, db.HandOverParams{OrgGrn: o.GRN.String(), UserGrn: owner, CreatedAt: pgxtype.Timestamptz(time.Now())}); err != nil {
				return err
			}
		}
	}
	// The apps' providers were asked to revoke when the person asked.
	_, err = cutOff(ctx, tx, who)
	return err
}
