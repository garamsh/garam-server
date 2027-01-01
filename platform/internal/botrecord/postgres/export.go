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
	return s.writeBots(ctx, org, "", w)
}

// WriteBot writes what the file has of one bot of org alone.
func (s *Store) WriteBot(ctx context.Context, org, bot grn.GRN, w orgexport.Writer) error {
	return s.writeBots(ctx, org, bot.String(), w)
}

// writeBots writes the switches of every bot of org, or of only where it is named.
func (s *Store) writeBots(ctx context.Context, org grn.GRN, only string, w orgexport.Writer) error {
	const op = "read which bots are off for an organization's file"
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-switch-offs.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportSwitchOffs(ctx, db.ExportSwitchOffsParams{OrgGrn: org.String(), After: after, Only: only, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
