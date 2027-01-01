package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/orgexport/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// Connections is the Part of an organization's connections and the bots
// that use them, with no secret.
type Connections struct{ pool *pgxpool.Pool }

var _ orgexport.Part = Connections{}

// NewConnections answers the Part whose connections pool reads.
func NewConnections(pool *pgxpool.Pool) Connections { return Connections{pool} }

// WriteExport implements orgexport.Part.
func (c Connections) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's connections for its file"
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/connections.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := db.New(c.pool).ExportConnections(ctx, db.ExportConnectionsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}
