package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// changeMembers runs fn in a transaction that holds the lock on the org's
// pages (LockPages), taken before any row, and the org row's lock,
// so two changes to one org's members line up and the owner count fn
// reads cannot move under it (ADR-0241 item 4). A missing org is
// ErrMemberNotFound, as it is for the pair the caller named. The marks
// the member triggers raise are recorded before the commit.
//
// A suspension or a removal stops runs, whose turns a bot's answer and a
// person's stop lock the other way round. Where Postgres ends this
// transaction for that, fn runs again from the start.
func (s *Store) changeMembers(ctx context.Context, op string, orgGRN grn.GRN, fn func(tx pgx.Tx) error) error {
	held := orgfencepg.Holding(orgGRN)
	var err error
	for range changeTries {
		if err = s.tryChangeMembers(ctx, op, orgGRN, held, fn); !pgxerr.IsDeadlock(err) {
			break
		}
	}
	return err
}

// changeTries is how often a change of members that deadlocked is run.
const changeTries = 3

func (s *Store) tryChangeMembers(ctx context.Context, op string, orgGRN grn.GRN,
	held func(context.Context, pgx.Tx) error, fn func(tx pgx.Tx) error,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := held(ctx, tx); err != nil {
		return err
	}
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

// otherActiveOwners counts the org's owners other than user who are not
// suspended, inside the transaction: an org keeps one of them, so a
// change that takes an owner away may go only while this is above zero.
func otherActiveOwners(ctx context.Context, tx pgx.Tx, op string, orgGRN, user grn.GRN) (int, error) {
	n, err := db.New(tx).CountOtherActiveOwners(ctx, db.CountOtherActiveOwnersParams{
		OrgGrn: orgGRN.String(), UserGrn: user.String(),
	})
	if err != nil {
		return 0, pgxerr.Classify(err, op, nil, nil)
	}
	return int(n), nil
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
			n, err := otherActiveOwners(ctx, tx, op, orgGRN, userGRN)
			if err != nil {
				return err
			}
			if n == 0 {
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
	return out, s.setInviters(ctx, orgGRN, &userGRN, []*org.Membership{out})
}

// SuspendMember sets a user's access in an org aside. The row keeps its
// role and the user their teams and projects, and the policy marks the
// change raises take the user's role link, their place under the org's
// members and their teams, and their registered bots' links away.
func (s *Store) SuspendMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) (*org.Membership, error) {
	const op = "suspend member"
	var out *org.Membership
	err := s.changeMembers(ctx, op, orgGRN, func(tx pgx.Tx) error {
		cur, err := roleOf(ctx, tx, op, orgGRN, userGRN)
		if err != nil {
			return err
		}
		if authorizedAs != "" && cur != authorizedAs {
			return org.ErrRoleChanged
		}
		if cur == org.RoleOwner {
			n, err := otherActiveOwners(ctx, tx, op, orgGRN, userGRN)
			if err != nil {
				return err
			}
			if n == 0 {
				return org.ErrLastOwner
			}
		}
		row, err := db.New(tx).SuspendOrgMember(ctx, db.SuspendOrgMemberParams{
			At: pgxtype.Timestamptz(time.Now().UTC()), OrgGrn: orgGRN.String(), UserGrn: userGRN.String(),
		})
		if err != nil {
			return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
		}
		if err := botrunpg.StopAskedBy(ctx, tx, orgGRN, userGRN); err != nil {
			return err
		}
		out, err = rowToMembership(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, s.setInviters(ctx, orgGRN, &userGRN, []*org.Membership{out})
}

// ResumeMember gives a suspended user their access in an org back.
func (s *Store) ResumeMember(ctx context.Context, orgGRN, userGRN grn.GRN, authorizedAs org.Role) (*org.Membership, error) {
	const op = "resume member"
	var out *org.Membership
	err := s.changeMembers(ctx, op, orgGRN, func(tx pgx.Tx) error {
		cur, err := roleOf(ctx, tx, op, orgGRN, userGRN)
		if err != nil {
			return err
		}
		if authorizedAs != "" && cur != authorizedAs {
			return org.ErrRoleChanged
		}
		closing, err := db.New(tx).MemberIsClosing(ctx, userGRN.String())
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if closing {
			return org.ErrMemberStaysSuspended
		}
		row, err := db.New(tx).ResumeOrgMember(ctx, db.ResumeOrgMemberParams{
			OrgGrn: orgGRN.String(), UserGrn: userGRN.String(),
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
	return out, s.setInviters(ctx, orgGRN, &userGRN, []*org.Membership{out})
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
			n, err := otherActiveOwners(ctx, tx, op, orgGRN, userGRN)
			if err != nil {
				return err
			}
			if n == 0 {
				return org.ErrLastOwner
			}
		}
		q := db.New(tx)
		// The membership goes first: what follows it reads the teams the
		// member is in to tell the pages they managed through one
		// (cowork_keep_a_manager).
		n, err := q.RemoveOrgMember(ctx, db.RemoveOrgMemberParams{
			OrgGrn: orgGRN.String(), UserGrn: userGRN.String(),
		})
		if err := classifyRows(n, err, op, org.ErrMemberNotFound); err != nil {
			return err
		}
		if err := botrunpg.StopAskedBy(ctx, tx, orgGRN, userGRN); err != nil {
			return err
		}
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
		return nil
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
		// A suspended member made an owner would leave the org with no
		// owner who can act, as demoting its last one does.
		var suspended bool
		if err := tx.QueryRow(ctx, `SELECT suspended_at IS NOT NULL FROM org_members WHERE org_grn = $1 AND user_grn = $2`,
			orgGRN.String(), to.String()).Scan(&suspended); err != nil {
			return pgxerr.Classify(err, op, org.ErrMemberNotFound, nil)
		}
		if suspended {
			return org.ErrLastOwner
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
