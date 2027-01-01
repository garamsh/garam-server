// Package postgres keeps what owners allow garam's staff in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam-server/platform/internal/staffaccess/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Keys runs a transaction with the keys the reasons are sealed under,
// SnapshotPages one that only reads.
type Keys interface {
	WithPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
	SnapshotPages(ctx context.Context, what string, fn func(t pgx.Tx, keys seal.PageKeys) error) error
}

// Store implements staffaccess.Grants.
type Store struct{ keys Keys }

var _ staffaccess.Grants = (*Store)(nil)

// New constructs the store. keys derive as [seal.StaffGrants] does.
func New(keys Keys) *Store { return &Store{keys: keys} }

// writing runs fn in a transaction that holds by an active owner of org,
// which is not being deleted.
func (s *Store) writing(ctx context.Context, op string, org, by grn.GRN, fn func(q *db.Queries, keys seal.PageKeys) error) error {
	err := s.keys.WithPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		if _, err := q.HoldOrg(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "hold an organization", staffaccess.ErrNotFound, nil)
		}
		if err := there(ctx, q, org); err != nil {
			return err
		}
		// One who stops being an owner meanwhile does so after the
		// transaction, and ends what it wrote.
		if _, err := q.HoldOwner(ctx, db.HoldOwnerParams{OrgGrn: org.String(), UserGrn: by.String()}); err != nil {
			return pgxerr.Classify(err, "read who owns an organization", staffaccess.ErrNotOwner, nil)
		}
		return fn(q, keys)
	})
	if err = pgxerr.Classify(err, op, nil, nil); errors.Is(err, pgxerr.ErrOrgDeleting) {
		// Its deletion began since it was read.
		return staffaccess.ErrNotFound
	}
	return err
}

// there is ErrNotFound where org is being deleted.
func there(ctx context.Context, q *db.Queries, org grn.GRN) error {
	gone, err := q.BeingDeleted(ctx, org.String())
	if err == nil && gone {
		return staffaccess.ErrNotFound
	}
	return pgxerr.Classify(err, "read whether an organization is being deleted", nil, nil)
}

// Allow implements staffaccess.Grants.
func (s *Store) Allow(ctx context.Context, org, by grn.GRN, r staffaccess.Request) (out staffaccess.Grant, err error) {
	err = s.writing(ctx, "allow garam's staff to read", org, by, func(q *db.Queries, keys seal.PageKeys) error {
		out, err = insert(ctx, q, keys, org, by, r)
		if err != nil {
			return err
		}
		return tell(ctx, q, org, out.ID, staffaccess.ActAllowed)
	})
	return out, err
}

// Change implements staffaccess.Grants.
func (s *Store) Change(ctx context.Context, org, by grn.GRN, id string, r staffaccess.Request) (out staffaccess.Grant, err error) {
	grant, err := grantID(id)
	if err != nil {
		return staffaccess.Grant{}, err
	}
	err = s.writing(ctx, "change what garam's staff read", org, by, func(q *db.Queries, keys seal.PageKeys) error {
		active, err := hold(ctx, q, org, grant)
		if err != nil {
			return err
		}
		if !active {
			return staffaccess.ErrOver
		}
		if err := end(ctx, q, org, by, grant); err != nil {
			return err
		}
		if out, err = insert(ctx, q, keys, org, by, r); err != nil {
			return err
		}
		return tell(ctx, q, org, out.ID, staffaccess.ActChanged)
	})
	return out, err
}

// End implements staffaccess.Grants.
func (s *Store) End(ctx context.Context, org, by grn.GRN, id string) error {
	grant, err := grantID(id)
	if err != nil {
		return err
	}
	return s.writing(ctx, "end what garam's staff read", org, by, func(q *db.Queries, _ seal.PageKeys) error {
		active, err := hold(ctx, q, org, grant)
		if err != nil || !active {
			return err
		}
		if err := end(ctx, q, org, by, grant); err != nil {
			return err
		}
		return tell(ctx, q, org, uuid.UUID(grant.Bytes).String(), staffaccess.ActEnded)
	})
}

// EndAll ends in tx every grant there is, as garam's own act, and tells
// who runs each organization.
func EndAll(ctx context.Context, tx pgx.Tx) error {
	const op = "end every staff grant"
	q := db.New(tx)
	ended, err := q.EndEvery(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	for _, g := range ended {
		org, err := grn.Parse(g.OrgGrn)
		if err != nil {
			return errorx.Wrap(err, op, errorx.KindInternal)
		}
		if err := tell(ctx, q, org, uuid.UUID(g.ID.Bytes).String(), staffaccess.ActEnded); err != nil {
			return err
		}
	}
	return nil
}

// hold answers whether the grant is active, which it stays until the
// transaction ends it.
func hold(ctx context.Context, q *db.Queries, org grn.GRN, grant pgtype.UUID) (bool, error) {
	active, err := q.Hold(ctx, db.HoldParams{OrgGrn: org.String(), ID: grant})
	return active, pgxerr.Classify(err, "hold a grant to garam's staff", staffaccess.ErrNotFound, nil)
}

func end(ctx context.Context, q *db.Queries, org, by grn.GRN, grant pgtype.UUID) error {
	return pgxerr.Classify(q.End(ctx, db.EndParams{OrgGrn: org.String(), ID: grant, EndedBy: by.String()}),
		"end a grant to garam's staff", nil, nil)
}

// insert makes a grant of r and answers it.
func insert(ctx context.Context, q *db.Queries, keys seal.PageKeys, org, by grn.GRN, r staffaccess.Request) (staffaccess.Grant, error) {
	const op = "make a grant to garam's staff"
	id := uuid.New()
	out := staffaccess.Grant{ID: id.String(), AllowedBy: by, Reason: r.Reason, Active: true, Scopes: r.Scopes}
	page, err := keys.Write(ctx, seal.Owner{GRN: org.String()}, out.ID)
	if err != nil {
		return out, err
	}
	reason, err := page.SealText(reasonAt(org, out.ID), r.Reason)
	if err != nil {
		return out, err
	}
	at, err := q.Insert(ctx, db.InsertParams{
		ID: uid(id), OrgGrn: org.String(), AllowedBy: by.String(), Hours: int32(24 * r.Days), Reason: reason, KeyVersion: page.Version(),
	})
	if err != nil {
		return out, pgxerr.Classify(err, op, nil, nil)
	}
	out.StartedAt, out.EndsAt = at.StartedAt.Time, at.EndsAt.Time
	things, opens := make([]string, len(r.Scopes)), make([]string, len(r.Scopes))
	for i, s := range r.Scopes {
		if s.Opens == staffaccess.Task && uuid.Validate(s.Thing.Identifier) != nil {
			return out, staffaccess.ErrNoThing
		}
		things[i], opens[i] = s.Thing.String(), string(s.Opens)
	}
	wrote, err := q.InsertScopes(ctx, db.InsertScopesParams{GrantID: uid(id), OrgGrn: org.String(), Things: things, Opens: opens})
	if err != nil {
		return out, pgxerr.Classify(err, op, nil, nil)
	}
	if wrote != int64(len(r.Scopes)) {
		return out, staffaccess.ErrNoThing
	}
	return out, nil
}

// tell writes a row of the Inbox for everybody who runs org.
func tell(ctx context.Context, q *db.Queries, org grn.GRN, id, act string) error {
	grant, err := grantID(id)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.TellCompany(ctx, db.TellCompanyParams{
		OrgGrn: org.String(), GrantID: grant, Link: staffaccess.Link(org, id), Company: act,
	}), "tell who runs an organization", nil, nil)
}

// List implements staffaccess.Grants.
func (s *Store) List(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]staffaccess.Grant, error) {
	const op = "list what garam's staff were allowed"
	p := db.ListParams{OrgGrn: org.String(), Most: pgtype.Int4{Int32: int32(f.Limit), Valid: f.Limit > 0}}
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
	var out []staffaccess.Grant
	err := s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		if err := there(ctx, q, org); err != nil {
			return err
		}
		rows, err := q.List(ctx, p)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out = make([]staffaccess.Grant, len(rows))
		ids, at := make([]pgtype.UUID, len(rows)), make(map[pgtype.UUID]int, len(rows))
		for i, r := range rows {
			if out[i], err = opened(ctx, keys, org, r); err != nil {
				return err
			}
			ids[i], at[r.ID] = r.ID, i
		}
		scopes, err := q.Scopes(ctx, ids)
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		for _, sc := range scopes {
			thing, err := grn.Parse(sc.ThingGrn)
			if err != nil {
				return errorx.Wrap(err, op, errorx.KindInternal)
			}
			g := &out[at[sc.GrantID]]
			g.Scopes = append(g.Scopes, staffaccess.Scope{Thing: thing, Opens: staffaccess.Opens(sc.Opens)})
		}
		return nil
	})
	return out, pgxerr.Classify(err, op, nil, nil)
}

// opened is the grant of a row, with its reason open.
func opened(ctx context.Context, keys seal.PageKeys, org grn.GRN, r db.ListRow) (staffaccess.Grant, error) {
	out := staffaccess.Grant{
		ID: uuid.UUID(r.ID.Bytes).String(), StartedAt: r.StartedAt.Time, EndsAt: r.EndsAt.Time, EndedAt: timeOf(r.EndedAt), Active: r.Active,
	}
	var err error
	if out.AllowedBy, err = grn.Parse(r.AllowedBy); err != nil {
		return out, errorx.Wrap(err, "read who allowed garam's staff to read", errorx.KindInternal)
	}
	if r.EndedBy.Valid {
		if out.EndedBy, err = grn.Parse(r.EndedBy.String); err != nil {
			return out, errorx.Wrap(err, "read who ended what garam's staff read", errorx.KindInternal)
		}
	}
	out.Reason, err = reasonOf(ctx, keys, org, out.ID, r.KeyVersion, r.Reason)
	if err != nil && ctx.Err() == nil && !errors.Is(err, sealpg.ErrNotFetched) {
		// Its key is not had, and the grant is seen and ended without.
		slog.ErrorContext(ctx, "the key of a grant to garam's staff does not open", slog.String("org", org.String()),
			slog.String("grant", out.ID), slog.String("error", err.Error()))
		err = nil
	}
	return out, err
}

// reasonOf opens the sealed reason of the grant id. One that does not
// open is logged and answered empty, so that it keeps no grant from
// being seen and ended.
func reasonOf(ctx context.Context, keys seal.PageKeys, org grn.GRN, id string, version int32, sealed []byte) (string, error) {
	page, err := keys.Version(ctx, seal.Owner{GRN: org.String()}, version, id)
	if err != nil {
		return "", err
	}
	reason, err := page.Open(reasonAt(org, id), sealed)
	if errors.Is(err, seal.ErrSealed) {
		slog.ErrorContext(ctx, "the reason of a grant to garam's staff does not open", slog.String("org", org.String()), slog.String("grant", id))
		return "", nil
	}
	return string(reason), err
}

// reasonAt is where the sealed reason of the grant id stands.
func reasonAt(org grn.GRN, id string) seal.Place {
	return seal.Place{Column: staffaccess.ColumnReason, Row: org.String() + " " + id}
}

func grantID(id string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, staffaccess.ErrNotFound
	}
	return uid(parsed), nil
}

func uid(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func timeOf(at pgtype.Timestamptz) *time.Time {
	if !at.Valid {
		return nil
	}
	return &at.Time
}
