package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/audit/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*EventStore)(nil)

// WriteExport implements orgexport.Part: what was changed in an
// organization, what its connections were used for, what its bots called
// of them and what its bots were given to sign in with.
func (s *EventStore) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's records for its file"
	if err := orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/changes.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportChanges(ctx, db.ExportChangesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/connection-calls.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportConnectionCalls(ctx, db.ExportConnectionCallsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/bot-connection-calls.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportBotConnectionCalls(ctx, db.ExportBotConnectionCallsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	return orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/credentials.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportCredentials(ctx, db.ExportCredentialsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
