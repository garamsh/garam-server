package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots of an organization,
// how they look and what is declared for them.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's bots for its file"
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportBots(ctx, db.ExportBotsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-looks.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportLooks(ctx, db.ExportLooksParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-answerers.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportAnswerers(ctx, db.ExportAnswerersParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-declarations.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportDeclarations(ctx, db.ExportDeclarationsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
