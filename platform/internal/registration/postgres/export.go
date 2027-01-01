package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots its members
// registered, and nothing of what the computers they are on told.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/registered-bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		const op = "read an organization's registered bots for its file"
		var out []orgexport.Row
		err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
			rows, err := s.q.WithTx(tx).ExportRegistered(ctx, db.ExportRegisteredParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			kept := make([]sealedtext.Kept, len(rows))
			for i, r := range rows {
				kept[i] = sealedtext.Kept{
					Place: InstructionsAt(org.String(), r.Key),
					Text:  sealedtext.Text{Plain: r.Soul.String, Sealed: r.SoulSealed, Version: r.KeyVersion},
				}
			}
			souls, err := sealedtext.Read(ctx, keys, kept...)
			if err != nil {
				return err
			}
			out = make([]orgexport.Row, len(rows))
			for i, r := range rows {
				out[i] = orgexport.Row{Key: r.Key, Value: r.Value}
				// A registration of before has none.
				if !r.Soul.Valid {
					continue
				}
				if out[i], err = out[i].With("soul", souls[i]); err != nil {
					return err
				}
			}
			return nil
		})
		return out, err
	})
}
