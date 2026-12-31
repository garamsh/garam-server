package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: an organization's seats, the roles their bots were given
// and what happened to each.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's seats for its file"
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/seats.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportSeats(ctx, db.ExportSeatsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/seat-roles.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportSeatRoles(ctx, db.ExportSeatRolesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	return orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/seat-moves.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportSeatMoves(ctx, db.ExportSeatMovesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
