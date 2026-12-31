package postgres

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateProject persists a new Project.
func (s *Store) CreateProject(ctx context.Context, p *org.Project) error {
	const op = "create project"
	return s.holding(ctx, op, p.Organization, func(q *db.Queries) error {
		return pgxerr.Classify(q.CreateProject(ctx, db.CreateProjectParams{
			Grn:       p.GRN.String(),
			OrgGrn:    p.Organization.String(),
			Name:      p.Name,
			Roles:     strs(p.Roles),
			Policies:  strs(p.Policies),
			CreatedAt: pgxtype.Timestamptz(p.CreatedAt),
			UpdatedAt: pgxtype.Timestamptz(p.UpdatedAt),
		}), op, nil, nil)
	})
}

// GetProject returns the Project with the given GRN, or
// ErrProjectNotFound.
func (s *Store) GetProject(ctx context.Context, g grn.GRN) (*org.Project, error) {
	row, err := s.q.GetProject(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get project", org.ErrProjectNotFound, nil)
	}
	return rowToProject(row)
}

// ListProjects returns the Organization's Projects ordered by GRN.
func (s *Store) ListProjects(ctx context.Context, orgGRN grn.GRN, f listfilter.Filter) ([]*org.Project, error) {
	rows, err := s.q.ListProjects(ctx, db.ListProjectsParams{
		OrgGrn:   orgGRN.String(),
		AfterGrn: f.After.ID,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list projects", nil, nil)
	}
	projects := make([]*org.Project, 0, len(rows))
	for _, row := range rows {
		pr, err := rowToProject(row)
		if err != nil {
			return nil, err
		}
		projects = append(projects, pr)
	}
	return projects, nil
}

// SearchProjects returns the org's projects whose name or identifier
// holds n, ordered by GRN.
func (s *Store) SearchProjects(ctx context.Context, orgGRN grn.GRN, n listfilter.Needle) ([]*org.Project, error) {
	rows, err := s.q.SearchProjects(ctx, db.SearchProjectsParams{
		OrgGrn:    orgGRN.String(),
		Pattern:   pgxtype.Contains(n.Text()),
		IDPattern: grn.New(orgGRN.Identifier, org.ServiceTypeProject, pgxtype.Contains(n.Text())).String(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "search projects", nil, nil)
	}
	projects := make([]*org.Project, 0, len(rows))
	for _, row := range rows {
		pr, err := rowToProject(row)
		if err != nil {
			return nil, err
		}
		projects = append(projects, pr)
	}
	return projects, nil
}

// UpdateProject applies a ProjectPatch and returns the updated Project.
func (s *Store) UpdateProject(ctx context.Context, g grn.GRN, p org.ProjectPatch) (*org.Project, error) {
	const op = "update project"
	var out *org.Project
	err := s.holding(ctx, op, grn.Org(g.Organization), func(q *db.Queries) error {
		row, err := q.UpdateProject(ctx, db.UpdateProjectParams{
			Grn:       g.String(),
			Name:      text(p.Name),
			Roles:     p.Roles,
			Policies:  p.Policies,
			UpdatedAt: pgxtype.Timestamptz(time.Now().UTC()),
		})
		if err != nil {
			return pgxerr.Classify(err, op, org.ErrProjectNotFound, nil)
		}
		out, err = rowToProject(row)
		return err
	})
	return out, err
}

// DeleteProject removes the Project with the given GRN.
func (s *Store) DeleteProject(ctx context.Context, g grn.GRN) error {
	return s.deleteRecording(ctx, "delete project", org.ErrProjectNotFound,
		func(q *db.Queries) (int64, error) {
			if err := q.LockPages(ctx, grn.Org(g.Organization).String()); err != nil {
				return 0, err
			}
			return q.DeleteProject(ctx, g.String())
		})
}

// AddProjectMember adds a member to the Project, or returns
// ErrMemberOfAnotherOrg, or ErrRegistrationNotActive for a registered
// bot not active in the Project's organization, and stores nothing.
func (s *Store) AddProjectMember(ctx context.Context, projectGRN, memberGRN grn.GRN) error {
	if err := org.CheckMemberOrg(projectGRN, memberGRN); err != nil {
		return err
	}
	n, err := s.changeMembership(ctx, "add project member", grn.Org(projectGRN.Organization), func(q *db.Queries) (int64, error) {
		return q.AddProjectMember(ctx, db.AddProjectMemberParams{ProjectGrn: projectGRN.String(), MemberGrn: memberGRN.String()})
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return org.ErrRegistrationNotActive
	}
	return nil
}

// RemoveProjectMember removes a member from the Project, or returns
// ErrProjectMemberNotFound.
func (s *Store) RemoveProjectMember(ctx context.Context, projectGRN, memberGRN grn.GRN) error {
	const op = "remove project member"
	n, err := s.changeMembership(ctx, op, grn.Org(projectGRN.Organization), func(q *db.Queries) (int64, error) {
		return q.RemoveProjectMember(ctx, db.RemoveProjectMemberParams{ProjectGrn: projectGRN.String(), MemberGrn: memberGRN.String()})
	})
	if err != nil {
		return err
	}
	return classifyRows(n, nil, op, org.ErrProjectMemberNotFound)
}

// ListProjectMembers returns the GRNs of the Project's members.
func (s *Store) ListProjectMembers(ctx context.Context, projectGRN grn.GRN) ([]grn.GRN, error) {
	rows, err := s.q.ListProjectMembers(ctx, projectGRN.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list project members", nil, nil)
	}
	return parseGRNs(rows, "project member row")
}

func rowToProject(row db.Project) (*org.Project, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "project row grn", errorx.KindInternal)
	}
	og, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "project row org grn", errorx.KindInternal)
	}
	return &org.Project{
		GRN:          g,
		Name:         row.Name,
		Organization: og,
		Roles:        row.Roles,
		Policies:     row.Policies,
		CreatedAt:    row.CreatedAt.Time,
		UpdatedAt:    row.UpdatedAt.Time,
	}, nil
}
