package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/botplugin/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the plugins an organization's
// bots are given.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's plugins for its file"
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/plugins.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := db.New(s.pool).ExportReferences(ctx, db.ExportReferencesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
