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
	return s.writeBots(ctx, org, "", w)
}

// WriteBot writes what the file has of one bot of org alone.
func (s *Store) WriteBot(ctx context.Context, org, bot grn.GRN, w orgexport.Writer) error {
	return s.writeBots(ctx, org, bot.String(), w)
}

// writeBots writes the registrations of every bot of org, or of only where it is named.
func (s *Store) writeBots(ctx context.Context, org grn.GRN, only string, w orgexport.Writer) error {
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/registered-bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		const op = "read an organization's registered bots for its file"
		var out []orgexport.Row
		var shut []orgexport.Item
		err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
			rows, err := s.q.WithTx(tx).ExportRegistered(ctx, db.ExportRegisteredParams{OrgGrn: org.String(), After: after, Only: only, Most: orgexport.PageSize})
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
			souls, err := sealedtext.Open(ctx, keys, kept...)
			if err != nil {
				return err
			}
			out, shut = make([]orgexport.Row, len(rows)), nil
			for i, r := range rows {
				out[i] = orgexport.Row{Key: r.Key, Value: r.Value}
				switch {
				case !r.Soul.Valid:
					// A registration of before has none.
					continue
				case souls[i].Unreadable:
					shut = append(shut, orgexport.Item{Kind: orgexport.KindBot, ID: r.Key})
					continue
				}
				if out[i], err = out[i].With("soul", souls[i].Text); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for _, item := range shut {
			w.Pass(item)
		}
		return out, nil
	})
}
