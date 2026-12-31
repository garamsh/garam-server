package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/contact/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: what is written about who is
// in an organization.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's introductions for its file"
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/introductions.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportIntros(ctx, db.ExportIntrosParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
