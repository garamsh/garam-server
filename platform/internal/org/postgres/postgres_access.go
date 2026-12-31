package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PutGroupGrant gives the Group its role on the resource, or replaces
// the one it holds there.
func (s *Store) PutGroupGrant(ctx context.Context, g *org.GroupGrant) error {
	const op = "put group grant"
	return s.holding(ctx, op, grn.Org(g.Group.Organization), func(q *db.Queries) error {
		n, err := q.PutGroupGrant(ctx, db.PutGroupGrantParams{
			GroupGrn:    g.Group.String(),
			ResourceGrn: g.Resource.String(),
			Role:        string(g.Role),
			GrantedBy:   g.GrantedBy.String(),
			GrantedAt:   pgxtype.Timestamptz(g.GrantedAt),
		})
		return classifyRows(n, err, op, org.ErrGrantResource)
	})
}

// DeleteGroupGrant removes the Group's grant on the resource.
func (s *Store) DeleteGroupGrant(ctx context.Context, groupGRN, resource grn.GRN) error {
	const op = "delete group grant"
	return s.holding(ctx, op, grn.Org(groupGRN.Organization), func(q *db.Queries) error {
		n, err := q.DeleteGroupGrant(ctx, db.DeleteGroupGrantParams{
			GroupGrn: groupGRN.String(), ResourceGrn: resource.String(),
		})
		return classifyRows(n, err, op, org.ErrGroupGrantNotFound)
	})
}

// ListGroupGrants answers the grants of the Groups named.
func (s *Store) ListGroupGrants(ctx context.Context, groups ...grn.GRN) ([]*org.GroupGrant, error) {
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g.String()
	}
	rows, err := s.q.ListGroupGrants(ctx, names)
	if err != nil {
		return nil, pgxerr.Classify(err, "list group grants", nil, nil)
	}
	grants := make([]*org.GroupGrant, 0, len(rows))
	for _, row := range rows {
		group, err := grn.Parse(row.GroupGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "group grant row group", errorx.KindInternal)
		}
		resource, err := grn.Parse(row.ResourceGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "group grant row resource", errorx.KindInternal)
		}
		by, err := grn.Parse(row.GrantedBy)
		if err != nil {
			return nil, errorx.Wrap(err, "group grant row granted by", errorx.KindInternal)
		}
		grants = append(grants, &org.GroupGrant{
			Group:        group,
			Resource:     resource,
			ResourceName: row.ResourceName,
			Role:         org.Role(row.Role),
			GrantedBy:    by,
			GrantedAt:    row.GrantedAt.Time,
		})
	}
	return grants, nil
}

// ListMemberAccess answers every role the member holds in the
// Organization, or is held back from, with its source.
func (s *Store) ListMemberAccess(ctx context.Context, orgGRN, member grn.GRN) ([]org.AccessEntry, error) {
	rows, err := s.q.ListMemberAccess(ctx, db.ListMemberAccessParams{
		OrgGrn: orgGRN.String(), MemberGrn: member.String(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list member access", nil, nil)
	}
	entries := make([]org.AccessEntry, 0, len(rows))
	for _, row := range rows {
		resource, err := grn.Parse(row.ResourceGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "member access row resource", errorx.KindInternal)
		}
		source, err := grn.Parse(row.SourceGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "member access row source", errorx.KindInternal)
		}
		entries = append(entries, org.AccessEntry{
			Resource:     resource,
			ResourceName: row.ResourceName,
			Role:         org.Role(row.Role),
			Source:       org.AccessSource(row.SourceKind),
			SourceGRN:    source,
			SourceName:   row.SourceName,
			Standing:     org.AccessStanding(row.Standing),
		})
	}
	return entries, nil
}
