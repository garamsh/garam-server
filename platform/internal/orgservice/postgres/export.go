package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/orgservice/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the services somebody turned
// off or on again.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/services.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportOrgServices(ctx, db.ExportOrgServicesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, "read an organization's services for its file", nil, nil)
	})
}
