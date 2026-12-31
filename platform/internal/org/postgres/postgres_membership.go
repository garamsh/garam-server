package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AddMember persists a new org Membership.
func (s *Store) AddMember(ctx context.Context, m *org.Membership) error {
	return s.inTx(ctx, "add member", func(tx pgx.Tx) error {
		if err := hold(ctx, tx, m.Organization); err != nil {
			return err
		}
		if err := userpg.HoldOpen(ctx, tx, m.User, m.Organization); err != nil {
			return err
		}
		return addMember(ctx, tx, m)
	})
}

// addMember writes m in tx, which holds m's user open (userpg.HoldOpen).
func addMember(ctx context.Context, tx pgx.Tx, m *org.Membership) error {
	err := db.New(tx).AddOrgMember(ctx, db.AddOrgMemberParams{
		OrgGrn:    m.Organization.String(),
		UserGrn:   m.User.String(),
		Role:      string(m.Role),
		CreatedAt: pgxtype.Timestamptz(m.CreatedAt),
	})
	return pgxerr.Classify(err, "add member", nil, org.ErrMemberAlreadyExists)
}

// GetMember returns the Membership of a user in an org, or
// ErrMemberNotFound.
func (s *Store) GetMember(ctx context.Context, orgGRN, userGRN grn.GRN) (*org.Membership, error) {
	row, err := s.q.GetOrgMember(ctx, db.GetOrgMemberParams{
		OrgGrn:  orgGRN.String(),
		UserGrn: userGRN.String(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "get member", org.ErrMemberNotFound, nil)
	}
	return rowToMembership(row)
}

// setInviters names, on each membership that has one, who invited the
// member: one user's, or the whole org's where user is nil.
func (s *Store) setInviters(ctx context.Context, orgGRN grn.GRN, user *grn.GRN, members []*org.Membership) error {
	arg := db.ListInvitersParams{OrgGrn: orgGRN.String()}
	if user != nil {
		arg.UserGrn = pgtype.Text{String: user.String(), Valid: true}
	}
	rows, err := s.q.ListInviters(ctx, arg)
	if err != nil {
		return pgxerr.Classify(err, "list inviters", nil, nil)
	}
	by := make(map[string]string, len(rows))
	for _, r := range rows {
		by[r.AcceptedBy.String] = r.CreatedBy
	}
	for _, m := range members {
		raw, ok := by[m.User.String()]
		if !ok {
			continue
		}
		g, err := grn.Parse(raw)
		if err != nil {
			return errorx.Wrap(err, "inviter grn", errorx.KindInternal)
		}
		m.InvitedBy = &g
	}
	return nil
}

// ListMembers returns the Memberships of an org ordered by user GRN.
func (s *Store) ListMembers(ctx context.Context, orgGRN grn.GRN) ([]*org.Membership, error) {
	rows, err := s.q.ListOrgMembers(ctx, orgGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list members", nil, nil)
	}
	members := make([]*org.Membership, 0, len(rows))
	for _, row := range rows {
		m, err := rowToMembership(row)
		if err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	if err := s.setInviters(ctx, orgGRN, nil, members); err != nil {
		return nil, err
	}
	return members, nil
}

// ListOrgsByMember returns the Organizations a user belongs to,
// ordered by GRN.
func (s *Store) ListOrgsByMember(ctx context.Context, userGRN grn.GRN, f listfilter.Filter) ([]*org.Organization, error) {
	rows, err := s.q.ListOrgsByMember(ctx, db.ListOrgsByMemberParams{
		UserGrn:  userGRN.String(),
		AfterGrn: f.After.ID,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list orgs by member", nil, nil)
	}
	orgs := make([]*org.Organization, 0, len(rows))
	for _, row := range rows {
		o, err := rowToOrg(row)
		if err != nil {
			return nil, err
		}
		orgs = append(orgs, o)
	}
	return orgs, nil
}

// RolesByMember implements org.Store.
func (s *Store) RolesByMember(ctx context.Context, userGRN grn.GRN, orgGRNs []grn.GRN) (map[grn.GRN]org.Role, error) {
	names := make([]string, len(orgGRNs))
	for i, g := range orgGRNs {
		names[i] = g.String()
	}
	rows, err := s.q.ListRolesByMember(ctx, db.ListRolesByMemberParams{UserGrn: userGRN.String(), OrgGrns: names})
	if err != nil {
		return nil, pgxerr.Classify(err, "list member roles", nil, nil)
	}
	out := make(map[grn.GRN]org.Role, len(rows))
	for _, row := range rows {
		g, err := grn.Parse(row.OrgGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "org_members row org_grn", errorx.KindInternal)
		}
		role, err := org.ParseRole(row.Role)
		if err != nil {
			return nil, errorx.Wrap(err, "org_members row role", errorx.KindInternal)
		}
		out[g] = role
	}
	return out, nil
}

// ListActiveOrgsByMember implements org.Store.
func (s *Store) ListActiveOrgsByMember(ctx context.Context, userGRN grn.GRN) ([]*org.Organization, error) {
	rows, err := s.q.ListActiveOrgsByMember(ctx, userGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list active orgs by member", nil, nil)
	}
	orgs := make([]*org.Organization, 0, len(rows))
	for _, row := range rows {
		o, err := rowToOrg(row)
		if err != nil {
			return nil, err
		}
		orgs = append(orgs, o)
	}
	return orgs, nil
}

func rowToMembership(row db.OrgMember) (*org.Membership, error) {
	role, err := org.ParseRole(row.Role)
	if err != nil {
		return nil, errorx.Wrap(err, "member row role", errorx.KindInternal)
	}
	og, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "member row org grn", errorx.KindInternal)
	}
	ug, err := grn.Parse(row.UserGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "member row user grn", errorx.KindInternal)
	}
	m := &org.Membership{
		Organization: og,
		User:         ug,
		Role:         role,
		CreatedAt:    row.CreatedAt.Time,
	}
	if row.SuspendedAt.Valid {
		at := row.SuspendedAt.Time
		m.SuspendedAt = &at
	}
	return m, nil
}
