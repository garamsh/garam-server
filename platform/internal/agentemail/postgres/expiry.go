package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ agentemail.Expiring = (*Expiry)(nil)

// Expiry is what is deleted of email for its age. It opens nothing, so it
// needs no key.
type Expiry struct{ pool *pgxpool.Pool }

// NewExpiry is the Expiry of the pool's database.
func NewExpiry(pool *pgxpool.Pool) *Expiry { return &Expiry{pool: pool} }

// Due implements agentemail.Expiring.
func (e *Expiry) Due(ctx context.Context, spamBefore, unsentBefore time.Time, skip agentemail.Skipped,
	most int) ([]agentemail.Expired, error) {
	const op = "read what email is due to be deleted"
	// Neither is nil: a null array would leave nothing in.
	params := db.ExpiredEmailParams{
		SpamBefore: at(spamBefore), UnsentBefore: at(unsentBefore), Most: int32(most),
		Skip: make([]pgtype.UUID, 0, len(skip.Of)), SkipOrgs: make([]string, 0, len(skip.Orgs)),
	}
	for _, of := range skip.Of {
		params.Skip = append(params.Skip, id(of))
	}
	for _, org := range skip.Orgs {
		params.SkipOrgs = append(params.SkipOrgs, org.String())
	}
	rows, err := db.New(e.pool).ExpiredEmail(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]agentemail.Expired, len(rows))
	for i, r := range rows {
		org, err := grn.Parse(r.OrgGrn)
		if err != nil {
			return nil, err
		}
		out[i] = agentemail.Expired{Org: org, Of: r.Of.Bytes, Spam: r.Spam}
	}
	return out, nil
}

// Delete implements agentemail.Expiring. It holds the organization's
// mailboxes, as what takes and sends its email does, so that two of it at
// once delete a copy two sends share. It waits only so long for them, so
// that one organization holds no other's deletion.
func (e *Expiry) Delete(ctx context.Context, one agentemail.Expired, before time.Time) error {
	const op = "delete email for its age"
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		org := one.Org.String()
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		if err := q.HoldMailboxes(ctx, org); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == lockNotAvailable {
				return agentemail.ErrOrgBusy
			}
			return err
		}
		if one.Spam {
			if err := q.HoldThreadOfEmail(ctx, db.HoldThreadOfEmailParams{OrgGrn: org, ID: id(one.Of)}); err != nil {
				return err
			}
			threads, err := q.DeleteSpam(ctx, db.DeleteSpamParams{OrgGrn: org, ID: id(one.Of), Before: at(before)})
			if err != nil {
				return err
			}
			for _, thread := range threads {
				if !thread.Valid {
					continue
				}
				if err := q.DeleteEmptyThread(ctx, db.DeleteEmptyThreadParams{OrgGrn: org, ID: thread}); err != nil {
					return err
				}
			}
			return nil
		}
		if err := q.HoldThreadOfSend(ctx, db.HoldThreadOfSendParams{OrgGrn: org, Key: id(one.Of)}); err != nil {
			return err
		}
		n, err := q.ClearSend(ctx, db.ClearSendParams{OrgGrn: org, Key: id(one.Of), Before: at(before)})
		if err != nil || n == 0 {
			return err
		}
		if err := q.DeleteClearedCopies(ctx, db.DeleteClearedCopiesParams{OrgGrn: org, SendKey: id(one.Of)}); err != nil {
			return err
		}
		return q.DeleteUncountedAddresses(ctx, db.DeleteUncountedAddressesParams{OrgGrn: org, SendKey: id(one.Of)})
	})
	if errors.Is(err, agentemail.ErrOrgBusy) {
		return err
	}
	return pgxerr.Classify(err, op, nil, nil)
}
