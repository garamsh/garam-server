package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateInvitation persists a new pending Invitation, and deletes the
// pending Invitations that have expired. An accepted one is kept: it
// records where a membership came from.
func (s *Store) CreateInvitation(ctx context.Context, inv *org.Invitation) error {
	err := s.q.CreateInvitation(ctx, db.CreateInvitationParams{
		ID:        invitationID(inv.ID),
		Token:     inv.Token,
		OrgGrn:    inv.Organization.String(),
		Role:      string(inv.Role),
		CreatedBy: inv.CreatedBy.String(),
		CreatedAt: pgxtype.Timestamptz(inv.CreatedAt),
		ExpiresAt: pgxtype.Timestamptz(inv.ExpiresAt),
		EmailHash: hashBytes(inv.Email),
	})
	return pgxerr.Classify(err, "create invitation", nil, nil)
}

// GetInvitation returns the Invitation with the given token, or
// ErrInvitationNotFound.
func (s *Store) GetInvitation(ctx context.Context, token string) (*org.Invitation, error) {
	row, err := s.q.GetInvitation(ctx, token)
	if err != nil {
		return nil, pgxerr.Classify(err, "get invitation", org.ErrInvitationNotFound, nil)
	}
	return rowToInvitation(row)
}

// ListPendingInvitations returns the org's Invitations that can still
// be accepted, newest first.
func (s *Store) ListPendingInvitations(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*org.Invitation, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	id, err := pgxtype.AfterUUID(f.After)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListPendingInvitations(ctx, db.ListPendingInvitationsParams{
		OrgGrn:   orgGRN.String(),
		AfterAt:  at,
		AfterID:  id,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list pending invitations", nil, nil)
	}
	invitations := make([]*org.Invitation, 0, len(rows))
	for _, row := range rows {
		inv, err := rowToInvitation(row)
		if err != nil {
			return nil, err
		}
		invitations = append(invitations, inv)
	}
	return invitations, nil
}

// RevokeInvitation deletes an unspent Invitation of the org. A row that
// survives the delete was spent, or never the org's: the second read
// tells the two apart and changes nothing.
func (s *Store) RevokeInvitation(ctx context.Context, orgGRN grn.GRN, id org.InvitationID) error {
	n, err := s.q.RevokeInvitation(ctx, db.RevokeInvitationParams{
		OrgGrn: orgGRN.String(),
		ID:     invitationID(id),
	})
	if err != nil {
		return pgxerr.Classify(err, "revoke invitation", nil, nil)
	}
	if n > 0 {
		return nil
	}
	spent, err := s.q.InvitationExists(ctx, db.InvitationExistsParams{
		OrgGrn: orgGRN.String(),
		ID:     invitationID(id),
	})
	if err != nil {
		return pgxerr.Classify(err, "revoke invitation", nil, nil)
	}
	if spent {
		return org.ErrInvitationAccepted
	}
	return org.ErrInvitationNotFound
}

// AcceptInvitation spends a pending, unexpired Invitation and adds the
// user to its org with its role, in one transaction. A mailed one also
// binds its address to the user, and one whose address another account
// holds is refused ErrInvitationOtherAccount and stays unspent
// (ADR-0359). The conditional
// update is the claim: of two concurrent accepts one matches the row
// and the other waits on it and then matches nothing, so it adds no
// member. A membership the user already holds rolls the claim back,
// leaving the invitation unspent.
//
// An unknown token yields ErrInvitationNotFound, an accepted one
// ErrInvitationAccepted, and an expired one ErrInvitationExpired.
func (s *Store) AcceptInvitation(ctx context.Context, token string, userGRN grn.GRN) (*org.Membership, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.q.WithTx(tx)
	now := time.Now().UTC()
	row, err := q.AcceptInvitation(ctx, db.AcceptInvitationParams{
		Token:      token,
		AcceptedBy: pgtype.Text{String: userGRN.String(), Valid: true},
		AcceptedAt: pgxtype.Timestamptz(now),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, unclaimable(ctx, q, "accept invitation", token, now)
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "accept invitation", nil, nil)
	}
	inv, err := rowToInvitation(row)
	if err != nil {
		return nil, err
	}
	if err := bindEmail(ctx, q, inv, userGRN, now); err != nil {
		return nil, err
	}
	m := org.NewMembership(inv.Organization, userGRN, inv.Role)
	if err := q.AddOrgMember(ctx, db.AddOrgMemberParams{
		OrgGrn:    m.Organization.String(),
		UserGrn:   m.User.String(),
		Role:      string(m.Role),
		CreatedAt: pgxtype.Timestamptz(m.CreatedAt),
	}); err != nil {
		return nil, pgxerr.Classify(err, "add member", nil, org.ErrMemberAlreadyExists)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, errorx.Wrap(err, "commit")
	}
	return m, nil
}

// ClaimInvitation spends a pending, unexpired Invitation for an
// account that does not exist yet. The returned Invitation's
// AcceptedAt is the claim's mark, which CompleteInvitationClaim and
// ReleaseInvitationClaim match on. Errors as AcceptInvitation's.
//
// A mailed invitation whose address an account already holds is for
// that account, never for one not made yet, so the claim is refused
// ErrInvitationOtherAccount and leaves it unspent (ADR-0359).
func (s *Store) ClaimInvitation(ctx context.Context, token string) (*org.Invitation, error) {
	// Read before the claim, so a refused one leaves the invitation as
	// it was; an address bound between the read and the claim is caught
	// when the claim completes.
	if row, err := s.q.GetInvitation(ctx, token); err == nil && row.EmailHash != nil {
		_, err := s.q.EmailBinding(ctx, row.EmailHash)
		if err == nil {
			return nil, org.ErrInvitationOtherAccount
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, pgxerr.Classify(err, "claim invitation", nil, nil)
		}
	}
	now := time.Now().UTC()
	row, err := s.q.ClaimInvitation(ctx, db.ClaimInvitationParams{
		ClaimedAt: pgxtype.Timestamptz(now),
		Token:     token,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, unclaimable(ctx, s.q, "claim invitation", token, now)
	}
	if err != nil {
		return nil, pgxerr.Classify(err, "claim invitation", nil, nil)
	}
	return rowToInvitation(row)
}

// CompleteInvitationClaim records userGRN as the claimed Invitation's
// acceptor, once that user exists, and binds a mailed one's address to
// it; an address another account took since the claim is refused
// ErrInvitationOtherAccount and leaves the claim held (ADR-0359).
func (s *Store) CompleteInvitationClaim(ctx context.Context, inv *org.Invitation, userGRN grn.GRN) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.q.WithTx(tx)
	n, err := q.CompleteInvitationClaim(ctx, db.CompleteInvitationClaimParams{
		AcceptedBy: pgtype.Text{String: userGRN.String(), Valid: true},
		Token:      inv.Token,
		ClaimedAt:  pgxtype.Timestamptz(inv.AcceptedAt),
	})
	if err := claimRows(n, err, "complete invitation claim"); err != nil {
		return err
	}
	if err := bindEmail(ctx, q, inv, userGRN, time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(err, "commit")
	}
	return nil
}

// bindEmail binds a mailed invitation's address to userGRN, or refuses
// ErrInvitationOtherAccount where another account holds it. A link
// invitation binds nothing.
func bindEmail(ctx context.Context, q *db.Queries, inv *org.Invitation, userGRN grn.GRN, now time.Time) error {
	if inv.Email == nil {
		return nil
	}
	holder, err := q.BindEmail(ctx, db.BindEmailParams{
		AddressHash: inv.Email[:],
		UserGrn:     userGRN.String(),
		BoundAt:     pgxtype.Timestamptz(now),
	})
	if err != nil {
		return pgxerr.Classify(err, "bind email", nil, nil)
	}
	if holder != userGRN.String() {
		return org.ErrInvitationOtherAccount
	}
	return nil
}

// hashBytes is h as the column holds it, NULL for none.
func hashBytes(h *mail.Hash) []byte {
	if h == nil {
		return nil
	}
	return h[:]
}

// ReleaseInvitationClaim returns a claimed Invitation to pending.
func (s *Store) ReleaseInvitationClaim(ctx context.Context, inv *org.Invitation) error {
	n, err := s.q.ReleaseInvitationClaim(ctx, db.ReleaseInvitationClaimParams{
		Token:     inv.Token,
		ClaimedAt: pgxtype.Timestamptz(inv.AcceptedAt),
	})
	return claimRows(n, err, "release invitation claim")
}

func invitationID(id org.InvitationID) pgtype.UUID {
	return pgtype.UUID{Bytes: uuid.UUID(id), Valid: true}
}

// claimRows refuses a claim update that matched no row: the claim it
// names is not held.
func claimRows(n int64, err error, op string) error {
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if n == 0 {
		return errorx.New(errorx.KindInternal, op+": the claim is not held")
	}
	return nil
}

// unclaimable names why the claim op took on token matched no row: the
// token is unknown, already spent, or expired, in that order. A row
// that is live again by the time it is read was spent when the claim
// ran and released since, by a holder whose own request failed: the
// claim lost that race and is refused as spent, which is what it met.
func unclaimable(ctx context.Context, q *db.Queries, op, token string, now time.Time) error {
	row, err := q.GetInvitation(ctx, token)
	if err != nil {
		return pgxerr.Classify(err, op, org.ErrInvitationNotFound, nil)
	}
	inv, err := rowToInvitation(row)
	if err != nil {
		return err
	}
	if inv.Expired(now) && !inv.Accepted() {
		return org.ErrInvitationExpired
	}
	return org.ErrInvitationAccepted
}

func rowToInvitation(row db.Invitation) (*org.Invitation, error) {
	role, err := org.ParseRole(row.Role)
	if err != nil {
		return nil, errorx.Wrap(err, "invitation row role", errorx.KindInternal)
	}
	og, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "invitation row org grn", errorx.KindInternal)
	}
	cb, err := grn.Parse(row.CreatedBy)
	if err != nil {
		return nil, errorx.Wrap(err, "invitation row creator grn", errorx.KindInternal)
	}
	inv := &org.Invitation{
		ID:           org.InvitationID(row.ID.Bytes),
		Token:        row.Token,
		Organization: og,
		Role:         role,
		CreatedBy:    cb,
		CreatedAt:    row.CreatedAt.Time,
		ExpiresAt:    row.ExpiresAt.Time,
	}
	if row.AcceptedBy.Valid {
		ab, err := grn.Parse(row.AcceptedBy.String)
		if err != nil {
			return nil, errorx.Wrap(err, "invitation row acceptor grn", errorx.KindInternal)
		}
		inv.AcceptedBy = ab
	}
	if row.AcceptedAt.Valid {
		inv.AcceptedAt = row.AcceptedAt.Time
	}
	if row.EmailHash != nil {
		if len(row.EmailHash) != len(mail.Hash{}) {
			return nil, errorx.New(errorx.KindInternal, "invitation row email hash is not a hash")
		}
		h := mail.Hash(row.EmailHash)
		inv.Email = &h
	}
	return inv, nil
}
