package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document/seal"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	teammailpg "github.com/garamsh/garam-server/platform/internal/teammail/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateGroup persists a new Group. One under a parent is placed under
// the lock every change of the tree takes (LockPages), so the parent is
// neither moved nor deleted between the check and the write.
func (s *Store) CreateGroup(ctx context.Context, g *org.Group) error {
	const op = "create group"
	if g.Parent.IsZero() {
		return pgxerr.Classify(createGroup(ctx, s.q, g), op, nil, nil)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockPages(ctx, g.Organization.String()); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if err := checkPlace(ctx, q, op, g.Organization, g.GRN, g.Parent); err != nil {
			return err
		}
		return pgxerr.Classify(createGroup(ctx, q, g), op, nil, nil)
	})
}

// checkPlace refuses a place of the group under parent that
// org.GroupPlace refuses. The caller holds LockPages.
func checkPlace(ctx context.Context, q *db.Queries, op string, orgGRN, group, parent grn.GRN) error {
	row, err := q.GroupPlace(ctx, db.GroupPlaceParams{
		OrgGrn: orgGRN.String(), ParentGrn: parent.String(), Grn: group.String(),
	})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	return org.GroupPlace{
		ParentLevel: int(row.ParentLevel), Height: int(row.Height), ParentBeneath: row.ParentBeneath,
	}.Check()
}

func createGroup(ctx context.Context, q *db.Queries, g *org.Group) error {
	return q.CreateGroup(ctx, db.CreateGroupParams{
		Grn:       g.GRN.String(),
		OrgGrn:    g.Organization.String(),
		ParentGrn: grnText(g.Parent),
		Name:      g.Name,
		Roles:     strs(g.Roles),
		Policies:  strs(g.Policies),
		CreatedAt: pgxtype.Timestamptz(g.CreatedAt),
		UpdatedAt: pgxtype.Timestamptz(g.UpdatedAt),
	})
}

// grnText is a GRN as a nullable text, null where it is zero.
func grnText(g grn.GRN) pgtype.Text {
	if g.IsZero() {
		return pgtype.Text{}
	}
	return pgtype.Text{String: g.String(), Valid: true}
}

// GetGroup returns the Group with the given GRN, or ErrGroupNotFound.
func (s *Store) GetGroup(ctx context.Context, g grn.GRN) (*org.Group, error) {
	row, err := s.q.GetGroup(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get group", org.ErrGroupNotFound, nil)
	}
	return rowToGroup(row)
}

// ListGroups returns the Organization's Groups ordered by GRN.
func (s *Store) ListGroups(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*org.Group, error) {
	rows, err := s.q.ListGroups(ctx, db.ListGroupsParams{
		OrgGrn:   orgGRN.String(),
		AfterGrn: f.After.ID,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list groups", nil, nil)
	}
	groups := make([]*org.Group, 0, len(rows))
	for _, row := range rows {
		gr, err := rowToGroup(row)
		if err != nil {
			return nil, err
		}
		groups = append(groups, gr)
	}
	return groups, nil
}

// SearchGroups returns the org's groups whose name or identifier holds
// n, ordered by GRN.
func (s *Store) SearchGroups(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*org.Group, error) {
	rows, err := s.q.SearchGroups(ctx, db.SearchGroupsParams{
		OrgGrn:    orgGRN.String(),
		Pattern:   pgxtype.Contains(n.Text()),
		IDPattern: grn.New(orgGRN.Identifier, org.ServiceTypeGroup, pgxtype.Contains(n.Text())).String(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "search groups", nil, nil)
	}
	groups := make([]*org.Group, 0, len(rows))
	for _, row := range rows {
		gr, err := rowToGroup(row)
		if err != nil {
			return nil, err
		}
		groups = append(groups, gr)
	}
	return groups, nil
}

// UpdateGroup applies a GroupPatch and returns the updated Group.
func (s *Store) UpdateGroup(ctx context.Context, g grn.GRN, p org.GroupPatch) (*org.Group, error) {
	if p.Parent == nil && p.Contact == nil && p.About == nil {
		return updateGroup(ctx, s.q, g, p)
	}
	var out *org.Group
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockGroupPages(ctx, g.String()); err != nil {
			return pgxerr.Classify(err, "update group", nil, nil)
		}
		row, err := q.GetGroup(ctx, g.String())
		if err != nil {
			return pgxerr.Classify(err, "update group", org.ErrGroupNotFound, nil)
		}
		if out, err = rowToGroup(row); err != nil {
			return err
		}
		if p.Name != nil || p.Roles != nil || p.Policies != nil {
			if out, err = updateGroup(ctx, q, g, p); err != nil {
				return err
			}
		}
		if p.Parent != nil && *p.Parent != out.Parent {
			if p.Readers != nil {
				return p.Readers
			}
			if out, err = moveGroup(ctx, q, out, *p.Parent); err != nil {
				return err
			}
		}
		if p.Contact != nil {
			if err := setContact(ctx, q, g, *p.Contact, p.Readers); err != nil {
				return err
			}
		}
		if p.About != nil {
			return setGroupIntro(ctx, q, g, *p.About, p.By)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// setContact names who receives the group's mail, nobody where contact
// is empty. Where that is another than the one named, readers is the
// answer, unless it is nil (ADR-0412 decision 1). The caller holds
// LockGroupPages.
func setContact(ctx context.Context, q *db.Queries, g grn.GRN, contact string, readers error) error {
	const op = "set group contact"
	faces, err := q.ListGroupFaces(ctx, []string{g.String()})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	named := ""
	if len(faces) > 0 {
		named = faces[0].ContactGrn
	}
	// Before whether they can receive, which one who may not name them is
	// not told.
	if contact != named && readers != nil {
		return readers
	}
	if contact != "" {
		receives, err := q.TeamContactReceives(ctx, db.TeamContactReceivesParams{GroupGrn: g.String(), ContactGrn: contact})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		if !receives {
			return org.ErrGroupContact
		}
	}
	return pgxerr.Classify(q.SetGroupContact(ctx, db.SetGroupContactParams{
		Grn: g.String(), ContactGrn: pgtype.Text{String: contact, Valid: contact != ""},
		UpdatedAt: pgxtype.Timestamptz(time.Now().UTC()),
	}), op, nil, nil)
}

// setGroupIntro writes the group's introduction, or takes it away where
// about is empty.
func setGroupIntro(ctx context.Context, q *db.Queries, g grn.GRN, about string, by grn.GRN) error {
	const op = "set group introduction"
	if about == "" {
		return pgxerr.Classify(q.DeleteGroupIntro(ctx, g.String()), op, nil, nil)
	}
	return pgxerr.Classify(q.SetGroupIntro(ctx, db.SetGroupIntroParams{
		Grn: g.String(), About: about, WrittenBy: by.String(), WrittenAt: pgxtype.Timestamptz(time.Now().UTC()),
	}), op, nil, nil)
}

// GroupFaces implements org.Store.
func (s *Store) GroupFaces(ctx context.Context, groups ...grn.GRN) (map[grn.GRN]org.GroupFace, error) {
	rows, err := s.q.ListGroupFaces(ctx, grnStrings(groups))
	if err != nil {
		return nil, pgxerr.Classify(err, "list group faces", nil, nil)
	}
	out := make(map[grn.GRN]org.GroupFace, len(rows))
	for _, row := range rows {
		g, err := grn.Parse(row.Grn)
		if err != nil {
			return nil, errorx.Wrap(err, "group row grn", errorx.KindInternal)
		}
		face := org.GroupFace{About: row.About}
		if row.ContactGrn != "" {
			face.Contact = &org.GroupContact{ID: row.ContactGrn, Name: naming.OfPerson(row.PersonName), Receives: row.Receives}
			if row.BotName != "" {
				face.Contact.Name = naming.Shown(row.BotName)
			}
		}
		out[g] = face
	}
	return out, nil
}

// moveGroup puts the group under parent, or at the top for a zero one.
// The caller holds LockGroupPages. It writes the group's own row alone
// and no role of it, so the policy feed is told nothing (ADR-0394
// decision 17).
func moveGroup(ctx context.Context, q *db.Queries, g *org.Group, parent grn.GRN) (*org.Group, error) {
	const op = "move group"
	if !parent.IsZero() {
		if err := checkPlace(ctx, q, op, g.Organization, g.GRN, parent); err != nil {
			return nil, err
		}
	}
	row, err := q.MoveGroup(ctx, db.MoveGroupParams{
		Grn: g.GRN.String(), ParentGrn: grnText(parent), UpdatedAt: pgxtype.Timestamptz(time.Now().UTC()),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, op, org.ErrGroupNotFound, nil)
	}
	return rowToGroup(row)
}

func updateGroup(ctx context.Context, q *db.Queries, g grn.GRN, p org.GroupPatch) (*org.Group, error) {
	row, err := q.UpdateGroup(ctx, db.UpdateGroupParams{
		Grn:       g.String(),
		Name:      text(p.Name),
		Roles:     p.Roles,
		Policies:  p.Policies,
		UpdatedAt: pgxtype.Timestamptz(time.Now().UTC()),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "update group", org.ErrGroupNotFound, nil)
	}
	return rowToGroup(row)
}

// GroupsAbove returns the Groups each of those named stands under, the
// nearest first.
func (s *Store) GroupsAbove(ctx context.Context, groups ...grn.GRN) (map[grn.GRN][]org.GroupRef, error) {
	rows, err := s.q.GroupsAbove(ctx, grnStrings(groups))
	if err != nil {
		return nil, pgxerr.Classify(err, "list groups above", nil, nil)
	}
	out := map[grn.GRN][]org.GroupRef{}
	for _, row := range rows {
		of, ref, err := groupRef(row.OfGrn, row.Grn, row.Name)
		if err != nil {
			return nil, err
		}
		out[of] = append(out[of], ref)
	}
	return out, nil
}

// GroupsNear returns the Groups directly above, beneath and beside each
// of those named.
func (s *Store) GroupsNear(ctx context.Context, groups ...grn.GRN) (map[grn.GRN]org.NearGroups, error) {
	rows, err := s.q.GroupsNear(ctx, grnStrings(groups))
	if err != nil {
		return nil, pgxerr.Classify(err, "list groups near", nil, nil)
	}
	out := map[grn.GRN]org.NearGroups{}
	for _, row := range rows {
		of, ref, err := groupRef(row.OfGrn, row.Grn, row.Name)
		if err != nil {
			return nil, err
		}
		near := out[of]
		switch row.Side {
		case "above":
			near.Above = &ref
		case "beneath":
			near.Beneath = append(near.Beneath, ref)
		default:
			near.Beside = append(near.Beside, ref)
		}
		out[of] = near
	}
	return out, nil
}

// groupRef reads a row that names one Group as standing near another.
func groupRef(ofGRN, groupGRN, name string) (grn.GRN, org.GroupRef, error) {
	of, err := grn.Parse(ofGRN)
	if err != nil {
		return grn.GRN{}, org.GroupRef{}, errorx.Wrap(err, "group row grn", errorx.KindInternal)
	}
	g, err := grn.Parse(groupGRN)
	if err != nil {
		return grn.GRN{}, org.GroupRef{}, errorx.Wrap(err, "group row grn", errorx.KindInternal)
	}
	return of, org.GroupRef{GRN: g, Name: name}, nil
}

func grnStrings(gs []grn.GRN) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = g.String()
	}
	return out
}

// teamDeleted is what garam answers mail that waited for a team when it
// was deleted. It names nobody to write to instead: who may be told of
// whom is the policy service's to say, and it is not asked here.
const teamDeleted = "The team this was written to was deleted, and nobody had answered it. " +
	"Look for who does its work now, or write to an owner or an administrator of the organization."

// DeleteGroup removes the Group with the given GRN and puts those
// directly under it where it stood. Whoever wrote mail to it that nobody
// answered is told.
func (s *Store) DeleteGroup(ctx context.Context, g grn.GRN) error {
	const op = "delete group"
	return s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		return deleteRecordingIn(ctx, tx, s.q.WithTx(tx), op, org.ErrGroupNotFound, func(q *db.Queries) (int64, error) {
			// The pages the team is named on lose it with it, and a page
			// shared only to those listed is not left without a person to
			// manage it by that: the team is not deleted while its members
			// are the ones (ADR-0373, cowork.no_manager).
			if err := q.LockGroupPages(ctx, g.String()); err != nil {
				return 0, err
			}
			alone, err := q.GroupAloneIsListed(ctx, g.String())
			if err != nil {
				return 0, err
			}
			if alone {
				return 0, org.ErrGroupManagesPage
			}
			before, err := q.UnmanagedPages(ctx, g.String())
			if err != nil {
				return 0, err
			}
			if err := q.DeleteGroupShares(ctx, g.String()); err != nil {
				return 0, err
			}
			after, err := q.UnmanagedPages(ctx, g.String())
			if err != nil {
				return 0, err
			}
			if slices.ContainsFunc(after, func(id pgtype.UUID) bool { return !slices.Contains(before, id) }) {
				return 0, org.ErrGroupManagesPage
			}
			err = q.LiftGroupsBeneath(ctx, db.LiftGroupsBeneathParams{Grn: g.String(), UpdatedAt: pgxtype.Timestamptz(time.Now().UTC())})
			if err != nil {
				return 0, err
			}
			if err := answerTeamMail(ctx, q, keys, g); err != nil {
				return 0, err
			}
			if err := q.DeleteTeamMail(ctx, g.String()); err != nil {
				return 0, err
			}
			return q.DeleteGroup(ctx, g.String())
		})
	})
}

// answerTeamMail answers what waits for a team that is about to be
// deleted.
func answerTeamMail(ctx context.Context, q *db.Queries, keys seal.Keys, g grn.GRN) error {
	waiting, err := q.UnansweredTeamMail(ctx, g.String())
	if err != nil {
		return err
	}
	for _, m := range waiting {
		id := uuid.New()
		said, err := sealedtext.Seal(ctx, keys, teammailpg.BodyAt(m.OrgGrn, id), teamDeleted)
		if err != nil {
			return err
		}
		if err := q.AnswerTeamMail(ctx, db.AnswerTeamMailParams{
			ID: id.String(), Piece: m.ID, Body: said.Plain, BodySealed: said.Sealed, KeyVersion: said.Version,
		}); err != nil {
			return err
		}
	}
	return nil
}

// AddGroupMember adds a member to the Group, or returns
// ErrMemberOfAnotherOrg, or ErrRegistrationNotActive for a registered
// bot not active in the Group's organization, and stores nothing.
func (s *Store) AddGroupMember(ctx context.Context, groupGRN, memberGRN grn.GRN) error {
	if err := org.CheckMemberOrg(groupGRN, memberGRN); err != nil {
		return err
	}
	n, err := s.changeMembership(ctx, "add group member", func(q *db.Queries) (int64, error) {
		if err := q.LockGroupPages(ctx, groupGRN.String()); err != nil {
			return 0, err
		}
		return q.AddGroupMember(ctx, db.AddGroupMemberParams{GroupGrn: groupGRN.String(), MemberGrn: memberGRN.String()})
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return org.ErrRegistrationNotActive
	}
	return nil
}

// RemoveGroupMember removes a member from the Group, or returns
// ErrGroupMemberNotFound.
func (s *Store) RemoveGroupMember(ctx context.Context, groupGRN, memberGRN grn.GRN) error {
	const op = "remove group member"
	n, err := s.changeMembership(ctx, op, func(q *db.Queries) (int64, error) {
		if err := q.LockGroupPages(ctx, groupGRN.String()); err != nil {
			return 0, err
		}
		return q.RemoveGroupMember(ctx, db.RemoveGroupMemberParams{GroupGrn: groupGRN.String(), MemberGrn: memberGRN.String()})
	})
	if err != nil {
		return err
	}
	return classifyRows(n, nil, op, org.ErrGroupMemberNotFound)
}

// ListGroupMembers returns the GRNs of the Group's members.
func (s *Store) ListGroupMembers(ctx context.Context, groupGRN grn.GRN) ([]grn.GRN, error) {
	rows, err := s.q.ListGroupMembers(ctx, groupGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list group members", nil, nil)
	}
	return parseGRNs(rows, "group member row")
}

// ListMemberGroups returns the org's Groups the member belongs to,
// ordered by GRN.
func (s *Store) ListMemberGroups(ctx context.Context, orgGRN, memberGRN grn.GRN, f listfilter.Filter) ([]*org.Group, error) {
	rows, err := s.q.ListMemberGroups(ctx, db.ListMemberGroupsParams{
		OrgGrn:    orgGRN.String(),
		MemberGrn: memberGRN.String(),
		AfterGrn:  f.After.ID,
		RowLimit:  limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list member groups", nil, nil)
	}
	groups := make([]*org.Group, 0, len(rows))
	for _, row := range rows {
		gr, err := rowToGroup(row)
		if err != nil {
			return nil, err
		}
		groups = append(groups, gr)
	}
	return groups, nil
}

func rowToGroup(row db.Group) (*org.Group, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "group row grn", errorx.KindInternal)
	}
	og, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "group row org grn", errorx.KindInternal)
	}
	var parent grn.GRN
	if row.ParentGrn.Valid {
		if parent, err = grn.Parse(row.ParentGrn.String); err != nil {
			return nil, errorx.Wrap(err, "group row parent grn", errorx.KindInternal)
		}
	}
	return &org.Group{
		GRN:          g,
		Name:         row.Name,
		Organization: og,
		Parent:       parent,
		Roles:        row.Roles,
		Policies:     row.Policies,
		CreatedAt:    row.CreatedAt.Time,
		UpdatedAt:    row.UpdatedAt.Time,
	}, nil
}
