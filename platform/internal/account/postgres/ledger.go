package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/account/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ account.Restorer = (*Store)(nil)

// Save implements account.Restorer.
func (s *Store) Save(ctx context.Context, environment string) (account.Ledger, error) {
	l := account.Ledger{ID: uuid.New()}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		q := db.New(tx)
		at, err := q.KeepLedger(ctx, pgtype.UUID{Bytes: l.ID, Valid: true})
		if err != nil {
			return err
		}
		l.SavedAt = at.Time
		if l.Source, err = source(ctx, q, environment); err != nil {
			return err
		}
		if l.Waiting, l.Events, err = deletions(ctx, q); err != nil {
			return err
		}
		l.Organizations, err = organizations(ctx, q, false)
		return err
	})
	if err != nil {
		return account.Ledger{}, pgxerr.Classify(err, "save the ledger of deletions", nil, nil)
	}
	return l, nil
}

// Restored implements account.Restorer.
func (s *Store) Restored(ctx context.Context, environment string) (account.Restored, error) {
	var r account.Restored
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := db.New(tx)
		times, err := q.LedgerTimes(ctx)
		if err != nil {
			return err
		}
		r.Now, r.NewestAt = times.Now.Time, times.NewestAt.Time
		if r.Source, err = source(ctx, q, environment); err != nil {
			return err
		}
		kept, err := q.KeptLedgers(ctx)
		if err != nil {
			return err
		}
		for _, l := range kept {
			if l.Restored {
				r.Carried = append(r.Carried, l.ID.Bytes)
			} else {
				r.SavedFrom = append(r.SavedFrom, l.ID.Bytes)
			}
		}
		if r.Accounts, err = q.AccountGRNs(ctx); err != nil {
			return err
		}
		if r.Waiting, r.Events, err = deletions(ctx, q); err != nil {
			return err
		}
		r.Organizations, err = organizations(ctx, q, true)
		return err
	})
	if err != nil {
		return account.Restored{}, pgxerr.Classify(err, "read the restored database", nil, nil)
	}
	return r, nil
}

func source(ctx context.Context, q *db.Queries, environment string) (account.Source, error) {
	began, err := q.DatabaseBegan(ctx)
	return account.Source{Environment: environment, Began: began.Time}, err
}

func deletions(ctx context.Context, q *db.Queries) ([]account.Waiting, []account.LedgerEvent, error) {
	rows, err := q.WaitingAccounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	waiting := make([]account.Waiting, len(rows))
	for i, w := range rows {
		waiting[i] = account.Waiting{Account: w.Grn, AskedAt: w.DeletionRequestedAt.Time, DueAt: w.DeletionDueAt.Time}
		if w.DeletionStartedAt.Valid {
			waiting[i].StartedAt = &w.DeletionStartedAt.Time
		}
	}
	recorded, err := q.DeletionEvents(ctx)
	if err != nil {
		return nil, nil, err
	}
	events := make([]account.LedgerEvent, len(recorded))
	for i, e := range recorded {
		events[i] = account.LedgerEvent{Account: e.SubjectGrn, Change: e.Change, At: e.RecordedAt.Time}
	}
	return waiting, events, nil
}

// organizations reads each with its active owners, and where leaving is
// true those that asked for their deletion suspended.
func organizations(ctx context.Context, q *db.Queries, leaving bool) ([]account.Organization, error) {
	rows, err := q.OrganizationsOwned(ctx, leaving)
	if err != nil {
		return nil, err
	}
	all := make([]account.Organization, len(rows))
	for i, row := range rows {
		all[i] = account.Organization{GRN: row.Grn, CreatedAt: row.CreatedAt.Time, Owners: row.Owners}
	}
	return all, nil
}

// Restore implements account.Restorer. The records come first, so a run
// that stops half-way has lost none of who was erased, and what it left is
// in the next Plan.
func (s *Store) Restore(ctx context.Context, p account.Plan) error {
	if err := s.inTx(ctx, "restore the records of deletions", func(tx pgx.Tx) error {
		for _, e := range p.Events {
			if err := db.New(tx).RestoreEvent(ctx, db.RestoreEventParams{
				SubjectGrn: e.Account, Change: e.Change, RecordedAt: pgxtype.Timestamptz(e.At),
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, o := range p.Delete {
		if err := s.deleteOrg(ctx, o.GRN); err != nil {
			return err
		}
	}
	for _, who := range p.Keep {
		if err := s.settle(ctx, who, func(tx pgx.Tx, _ grn.GRN) error {
			return each(ctx, who, db.New(tx).ResumeMemberships, db.New(tx).CancelDeletion)
		}); err != nil {
			return err
		}
	}
	for _, standing := range [][]account.Waiting{p.Wait, p.Erase} {
		for _, w := range standing {
			if err := s.settle(ctx, w.Account, func(tx pgx.Tx, who grn.GRN) error { return stand(ctx, tx, who, w) }); err != nil {
				return err
			}
		}
	}
	if err := s.inTx(ctx, "hand organizations over", func(tx pgx.Tx) error {
		orgs := make([]string, len(p.HandOver))
		for i, o := range p.HandOver {
			orgs[i] = o.GRN
		}
		if err := db.New(tx).LockOrgPages(ctx, orgs); err != nil {
			return err
		}
		for _, o := range p.HandOver {
			for _, owner := range o.Owners {
				if err := db.New(tx).HandOver(ctx, db.HandOverParams{OrgGrn: o.GRN, UserGrn: owner}); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return s.inTx(ctx, "end every sign-in", func(tx pgx.Tx) error {
		if err := db.New(tx).EndEverySignIn(ctx); err != nil {
			return err
		}
		if err := connectionpg.TakeAll(ctx, tx); err != nil {
			return err
		}
		return staffaccesspg.EndAll(ctx, tx)
	})
}

// Carried implements account.Restorer.
func (s *Store) Carried(ctx context.Context, l account.Ledger) error {
	return s.inTx(ctx, "keep that a ledger was restored", func(tx pgx.Tx) error {
		return db.New(tx).KeepCarried(ctx, db.KeepCarriedParams{
			ID: pgtype.UUID{Bytes: l.ID, Valid: true}, SavedAt: pgxtype.Timestamptz(l.SavedAt),
		})
	})
}

// inTx runs do in a transaction that records the policy marks it raised.
func (s *Store) inTx(ctx context.Context, op string, do func(tx pgx.Tx) error) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := do(tx); err != nil {
			return err
		}
		return policyfeedpg.Record(ctx, tx)
	})
	return pgxerr.Classify(err, op, nil, nil)
}

// deleteOrg deletes an organization that was deleted after the backup was
// made, with what it holds, as its owner did then: the organizations its
// apps are installed in are told so. Its clusters, its connections'
// providers and the policy service were told that time.
func (s *Store) deleteOrg(ctx context.Context, organization string) error {
	g, err := grn.Parse(organization)
	if err != nil {
		return errorx.Wrap(err, "delete an organization again", errorx.KindInternal)
	}
	reach, err := s.orgs.DeletionReach(ctx, g)
	if err != nil {
		return err
	}
	if err := s.orgs.BeginDeletion(ctx, g, org.Confirm(reach, nil)); err != nil {
		return err
	}
	apps := apppg.New(s.pool)
	for _, installed := range reach.Installed {
		installations, err := apps.ListAppInstallations(ctx, installed.App)
		if err != nil {
			return err
		}
		for _, i := range installations {
			if i.Organization == g {
				continue
			}
			if _, err := apps.DeleteInstallation(ctx, i.GRN, app.EndedAppOwnerDeleted); err != nil {
				return err
			}
		}
	}
	if err := s.orgs.BeginErasing(ctx, g, g); err != nil {
		return err
	}
	// A service not done fails this, and the command is run again.
	if _, err := s.services.Ask(ctx, orgservice.Subject{GRN: g, Org: true}); err != nil {
		return err
	}
	return s.orgs.DeleteOrg(ctx, g)
}

// settle does do with the account held.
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

// stand makes the deletion w stand in tx.
func stand(ctx context.Context, tx pgx.Tx, who grn.GRN, w account.Waiting) error {
	started := pgtype.Timestamptz{}
	if w.StartedAt != nil {
		started = pgxtype.Timestamptz(*w.StartedAt)
	}
	if err := db.New(tx).RestoreDeletion(ctx, db.RestoreDeletionParams{
		Grn: who.String(), RequestedAt: pgxtype.Timestamptz(w.AskedAt), DueAt: pgxtype.Timestamptz(w.DueAt), StartedAt: started,
	}); err != nil {
		return err
	}
	// The apps' providers were asked to revoke when the person asked.
	_, err := cutOff(ctx, tx, who)
	return err
}
