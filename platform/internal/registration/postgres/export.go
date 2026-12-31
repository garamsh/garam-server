package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots its members registered, and when their owners
// opened what others wrote to them.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's registered bots for its file"
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/registered-bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportRegistered(ctx, db.ExportRegisteredParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	return orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/bot-openings.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportOpenings(ctx, db.ExportOpeningsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
