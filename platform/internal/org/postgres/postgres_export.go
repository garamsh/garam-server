package postgres

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the organization, who is in
// it, its teams and its projects.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization for its file"
	var o []byte
	err := w.Read(ctx, func(ctx context.Context) (err error) {
		o, err = s.q.ExportOrg(ctx, org.String())
		return pgxerr.Classify(err, op, nil, nil)
	})
	if err != nil {
		return err
	}
	if err := orgexport.WriteObject(w, orgexport.FolderOrganization+"/organization.json", json.RawMessage(o)); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/members.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportMembers(ctx, db.ExportMembersParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/teams.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportGroups(ctx, db.ExportGroupsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/projects.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportProjects(ctx, db.ExportProjectsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
