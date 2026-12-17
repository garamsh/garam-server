package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// changeMembers runs fn in a transaction that holds the org row's lock,
// so two changes to one org's members line up and the owner count fn
// reads cannot move under it (ADR-0241 item 4). A missing org is
// ErrMemberNotFound, as it is for the pair the caller named. The marks
// the member triggers raise are recorded before the commit.
func (s *Store) changeMembers(ctx context.Context, op string, orgGRN grn.GRN, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var locked string
	if err := tx.QueryRow(ctx, `SELECT grn FROM orgs WHERE grn = $1 FOR UPDATE`, orgGRN.String()).Scan(&locked); err != nil {
		return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := policyfeedpg.Record(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errorx.Wrap(pgxerr.Classify(err, op, org.ErrMemberNotFound, nil), op)
	}
	return nil
}

// roleOf reads a member's role inside the transaction, or
// ErrMemberNotFound.
func roleOf(ctx context.Context, tx pgx.Tx, op string, orgGRN, user grn.GRN) (org.Role, error) {
	var raw string
	err := tx.QueryRow(ctx, `SELECT role FROM org_members WHERE org_grn = $1 AND user_grn = $2`,
		orgGRN.String(), user.String()).Scan(&raw)
	if err != nil {
		return "", pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
	}
	return org.ParseRole(raw)
}

// ownerCount counts the org's owners inside the transaction.
func ownerCount(ctx context.Context, tx pgx.Tx, op string, orgGRN grn.GRN) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM org_members WHERE org_grn = $1 AND role = $2`,
		orgGRN.String(), string(org.RoleOwner)).Scan(&n)
	if err != nil {
		return 0, pgxerr.Classify(err, op, nil, nil)
	}
	return n, nil
}

// SetMemberRole changes a user's role in an org.
func (s *Store) SetMemberRole(ctx context.Context, orgGRN, userGRN grn.GRN, role, authorizedAs org.Role) (*org.Membership, error) {
	const op = "set member role"
	var out *org.Membership
	err := s.changeMembers(ctx, op, orgGRN, func(tx pgx.Tx) error {
		cur, err := roleOf(ctx, tx, op, orgGRN, userGRN)
		if err != nil {
			return err
		}
		if authorizedAs != "" && cur != authorizedAs {
			return org.ErrRoleChanged
		}
		if cur == org.RoleOwner && role != org.RoleOwner {
			n, err := ownerCount(ctx, tx, op, orgGRN)
			if err != nil {
				return err
			}
			if n <= 1 {
				return org.ErrLastOwner
			}
		}
		row, err := db.New(tx).SetOrgMemberRole(ctx, db.SetOrgMemberRoleParams{
			OrgGrn: orgGRN.String(), UserGrn: userGRN.String(), Role: string(role),
		})
		if err != nil {
			return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
		}
		out, err = rowToMembership(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveMember ends a user's membership in an org with its group and
// project memberships there.
func (s *Store) RemoveMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) error {
	const op = "remove member"
	return s.changeMembers(ctx, op, orgGRN, func(tx pgx.Tx) error {
		cur, err := roleOf(ctx, tx, op, orgGRN, userGRN)
		if err != nil {
			return err
		}
		if authorizedAs != "" && cur != authorizedAs {
			return org.ErrRoleChanged
		}
		if cur == org.RoleOwner {
			n, err := ownerCount(ctx, tx, op, orgGRN)
			if err != nil {
				return err
			}
			if n <= 1 {
				return org.ErrLastOwner
			}
		}
		q := db.New(tx)
		if err := q.RemoveGroupMembershipsInOrg(ctx, db.RemoveGroupMembershipsInOrgParams{
			OrgGrn: orgGRN.String(), MemberGrn: userGRN.String(),
		}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := q.RemoveProjectMembershipsInOrg(ctx, db.RemoveProjectMembershipsInOrgParams{
			OrgGrn: orgGRN.String(), MemberGrn: userGRN.String(),
		}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		n, err := q.RemoveOrgMember(ctx, db.RemoveOrgMemberParams{
			OrgGrn: orgGRN.String(), UserGrn: userGRN.String(),
		})
		return classifyRows(n, err, op, org.ErrMemberNotFound)
	})
}

// TransferOwnership swaps the roles of from and to.
func (s *Store) TransferOwnership(ctx context.Context, orgGRN, from, to grn.GRN) error {
	const op = "transfer ownership"
	return s.changeMembers(ctx, op, orgGRN, func(tx pgx.Tx) error {
		fromRole, err := roleOf(ctx, tx, op, orgGRN, from)
		if err != nil {
			return err
		}
		if fromRole != org.RoleOwner {
			return org.ErrNotOwner
		}
		toRole, err := roleOf(ctx, tx, op, orgGRN, to)
		if err != nil {
			return err
		}
		if toRole == org.RoleOwner {
			return org.ErrAlreadyOwner
		}
		q := db.New(tx)
		for _, c := range []struct {
			user grn.GRN
			role org.Role
		}{{to, org.RoleOwner}, {from, toRole}} {
			if _, err := q.SetOrgMemberRole(ctx, db.SetOrgMemberRoleParams{
				OrgGrn: orgGRN.String(), UserGrn: c.user.String(), Role: string(c.role),
			}); err != nil {
				return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
			}
		}
		return nil
	})
}
