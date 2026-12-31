package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// What an organization, a person in it, a team and a project are in the
// file. Programs read these names (orgexport.FormatVersion).
type (
	orgExported struct {
		ID                 string    `json:"id"`
		Name               string    `json:"name"`
		CreatedAt          time.Time `json:"createdAt"`
		UpdatedAt          time.Time `json:"updatedAt"`
		OrdersPerMonth     *int32    `json:"ordersPerMonth,omitempty"`
		OrdersPerPersonDay *int32    `json:"ordersPerPersonDay,omitempty"`
		BotHoursPerMonth   *int32    `json:"botHoursPerMonth,omitempty"`
		DocumentsRole      string    `json:"documentsDefaultRole"`
		Errands            bool      `json:"errands"`
		BotInternet        string    `json:"botInternet"`
		BotHosts           []string  `json:"botHosts"`
	}
	memberExported struct {
		ID          string     `json:"id"`
		Name        string     `json:"name"`
		Role        string     `json:"role"`
		JoinedAt    time.Time  `json:"joinedAt"`
		SuspendedAt *time.Time `json:"suspendedAt,omitempty"`
	}
	teamExported struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Parent    string          `json:"parent,omitempty"`
		Contact   string          `json:"contact,omitempty"`
		Roles     []string        `json:"roles"`
		Policies  []string        `json:"policies"`
		CreatedAt time.Time       `json:"createdAt"`
		UpdatedAt time.Time       `json:"updatedAt"`
		Members   json.RawMessage `json:"members"`
		Grants    json.RawMessage `json:"grants"`
	}
	projectExported struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		Roles     []string  `json:"roles"`
		Policies  []string  `json:"policies"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`
		Members   []string  `json:"members"`
	}
)

// WriteExport implements orgexport.Part: the organization, who is in it,
// its teams and its projects.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization for its file"
	at := func(name string) string { return orgexport.FolderOrganization + "/" + name }

	var o db.ExportOrgRow
	err := w.Read(ctx, func(ctx context.Context) (err error) {
		o, err = s.q.ExportOrg(ctx, org.String())
		return pgxerr.Classify(err, op, nil, nil)
	})
	if err != nil {
		return err
	}
	err = orgexport.WriteObject(w, at("organization.json"), orgExported{
		ID: org.String(), Name: o.Name, CreatedAt: o.CreatedAt.Time.UTC(), UpdatedAt: o.UpdatedAt.Time.UTC(),
		OrdersPerMonth: number(o.OrdersPerMonth), OrdersPerPersonDay: number(o.OrdersPerPersonDay), BotHoursPerMonth: number(o.BotHoursPerMonth),
		DocumentsRole: o.CoworkDefaultRole, Errands: o.Errands, BotInternet: o.BotInternet, BotHosts: o.BotHosts,
	})
	if err != nil {
		return err
	}

	err = orgexport.ListRows(ctx, w, at("members.json"),
		func(ctx context.Context, after string) ([]db.ExportMembersRow, error) {
			rows, err := s.q.ExportMembers(ctx, db.ExportMembersParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			return rows, pgxerr.Classify(err, op, nil, nil)
		},
		func(m db.ExportMembersRow) string { return m.UserGrn },
		func(m db.ExportMembersRow) any {
			return memberExported{ID: m.UserGrn, Name: m.Nickname, Role: m.Role, JoinedAt: m.CreatedAt.Time.UTC(), SuspendedAt: moment(m.SuspendedAt)}
		})
	if err != nil {
		return err
	}

	err = orgexport.ListRows(ctx, w, at("teams.json"),
		func(ctx context.Context, after string) ([]db.ExportGroupsRow, error) {
			rows, err := s.q.ExportGroups(ctx, db.ExportGroupsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			return rows, pgxerr.Classify(err, op, nil, nil)
		},
		func(g db.ExportGroupsRow) string { return g.Grn },
		func(g db.ExportGroupsRow) any {
			return teamExported{
				ID: g.Grn, Name: g.Name, Parent: g.ParentGrn.String, Contact: g.ContactGrn.String, Roles: g.Roles, Policies: g.Policies,
				CreatedAt: g.CreatedAt.Time.UTC(), UpdatedAt: g.UpdatedAt.Time.UTC(), Members: g.Members, Grants: g.Grants,
			}
		})
	if err != nil {
		return err
	}

	return orgexport.ListRows(ctx, w, at("projects.json"),
		func(ctx context.Context, after string) ([]db.ExportProjectsRow, error) {
			rows, err := s.q.ExportProjects(ctx, db.ExportProjectsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			return rows, pgxerr.Classify(err, op, nil, nil)
		},
		func(p db.ExportProjectsRow) string { return p.Grn },
		func(p db.ExportProjectsRow) any {
			return projectExported{
				ID: p.Grn, Name: p.Name, Roles: p.Roles, Policies: p.Policies,
				CreatedAt: p.CreatedAt.Time.UTC(), UpdatedAt: p.UpdatedAt.Time.UTC(), Members: p.Members,
			}
		})
}

func number(n pgtype.Int4) *int32 {
	if !n.Valid {
		return nil
	}
	return &n.Int32
}

func moment(at pgtype.Timestamptz) *time.Time {
	if !at.Valid {
		return nil
	}
	utc := at.Time.UTC()
	return &utc
}
