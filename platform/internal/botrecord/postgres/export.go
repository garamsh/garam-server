package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/botrecord/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots an organization has
// switched off.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read which bots are off for an organization's file"
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-switch-offs.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportSwitchOffs(ctx, db.ExportSwitchOffsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
