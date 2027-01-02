package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

var _ agentemail.Holding = (*Inbox)(nil)

// Drop implements agentemail.Holding. A held email of a domain connected
// again is older than that connecting, and so goes with the former one.
func (s *Inbox) Drop(ctx context.Context) error {
	err := db.New(s.pool).DropHeld(ctx)
	return pgxerr.Classify(err, "delete the held email of ended connections", nil, nil)
}

// Due implements agentemail.Holding.
func (s *Inbox) Due(ctx context.Context, skip agentemail.Skipped, most int) ([]agentemail.HeldEmail, error) {
	const op = "read what held email is due to be released"
	// Neither is nil: a null array would leave nothing in.
	params := db.HeldDueParams{
		Skip: make([]pgtype.UUID, 0, len(skip.Of)), SkipOrgs: make([]string, 0, len(skip.Orgs)), Most: int32(most),
	}
	for _, one := range skip.Of {
		params.Skip = append(params.Skip, id(one))
	}
	for _, org := range skip.Orgs {
		params.SkipOrgs = append(params.SkipOrgs, org.String())
	}
	rows, err := db.New(s.pool).HeldDue(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]agentemail.HeldEmail, len(rows))
	for i, r := range rows {
		org, err := grn.Parse(r.OrgGrn)
		if err != nil {
			return nil, err
		}
		bot, err := grn.Parse(r.BotGrn)
		if err != nil {
			return nil, err
		}
		out[i] = agentemail.HeldEmail{Org: org, Bot: bot, ID: r.ID.Bytes}
	}
	return out, nil
}

// Release implements agentemail.Holding. It takes the organization's row
// first: a deletion of the organization holds that row and then deletes
// its email, so that neither waits for the other in a ring.
func (s *Inbox) Release(ctx context.Context, one agentemail.HeldEmail) error {
	err := s.keys.WithSpaceKeys(ctx, "release a held email", func(tx pgx.Tx, keys seal.Keys) error {
		m := mailbox{q: db.New(tx), tx: tx, keys: keys, org: one.Org, bot: one.Bot}
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		// An organization that went took its email with it.
		if n, err := m.q.HoldOrgOfEmail(ctx, one.Org.String()); err != nil || n == 0 {
			return err
		}
		if err := m.q.HoldMailboxes(ctx, one.Org.String()); err != nil {
			return err
		}
		row, err := m.q.LockHeld(ctx, db.LockHeldParams{OrgGrn: one.Org.String(), ID: id(one.ID)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return m.release(ctx, one.ID, row)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == lockNotAvailable {
		return agentemail.ErrOrgBusy
	}
	return pgxerr.Classify(err, "release a held email", nil, nil)
}

// release threads a held email as one that had just come, and tells the
// Inboxes of it.
func (m mailbox) release(ctx context.Context, email uuid.UUID, row db.LockHeldRow) error {
	var content said
	if err := m.open(ctx, email, agentemail.ColumnEmail, row.KeyVersion, row.ContentSealed, &content); err != nil {
		return err
	}
	digestKey, err := m.digestKey(ctx)
	if err != nil {
		return err
	}
	var sender string
	if len(content.From) > 0 {
		sender = strings.ToLower(content.From[0].Address)
	}
	thread, err := m.thread(ctx, digestKey, sender, agentemail.Arrival{
		ReceivedAt: row.ReceivedAt.Time, SenderKnown: row.SenderKnown, Covers: content.Covers,
		Letter: letter.Letter{InReplyTo: content.InReplyTo, References: content.References},
	})
	if err != nil {
		return err
	}
	if err := m.q.ReleaseEmail(ctx, db.ReleaseEmailParams{
		OrgGrn: m.org.String(), ID: id(email), ThreadID: id(thread),
	}); err != nil {
		return err
	}
	// Spam tells nobody (garam ADR-0482 decision 11).
	if row.Spam {
		return nil
	}
	return m.tellCame(ctx, email, thread)
}
