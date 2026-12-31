package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots its members
// registered, and nothing of what the computers they are on told.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/registered-bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportRegistered(ctx, db.ExportRegisteredParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, "read an organization's registered bots for its file", nil, nil)
	})
}
