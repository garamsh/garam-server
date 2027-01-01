package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: the bots of an organization,
// how they look and what is declared for them.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return s.writeBots(ctx, org, "", w)
}

// WriteBot writes what the file has of one bot of org alone.
func (s *Store) WriteBot(ctx context.Context, org, bot grn.GRN, w orgexport.Writer) error {
	return s.writeBots(ctx, org, bot.String(), w)
}

// writeBots writes the records, looks and declarations of every bot of org, or of only where it is named.
func (s *Store) writeBots(ctx context.Context, org grn.GRN, only string, w orgexport.Writer) error {
	const op = "read an organization's bots for its file"
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bots.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportBots(ctx, db.ExportBotsParams{OrgGrn: org.String(), After: after, Only: only, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	}); err != nil {
		return err
	}
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/bot-looks.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.q.ExportLooks(ctx, db.ExportLooksParams{OrgGrn: org.String(), After: after, Only: only, Most: orgexport.PageSize})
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
		var out []orgexport.Row
		var shut []orgexport.Item
		err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
			rows, err := s.q.WithTx(tx).ExportDeclarations(ctx, db.ExportDeclarationsParams{OrgGrn: org.String(), After: after, Only: only, Most: orgexport.PageSize})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			kept := make([]KeptObject, len(rows))
			for i, r := range rows {
				kept[i] = KeptObject{Instance: r.InstanceGrn, ID: r.Key, Plain: r.Object, Sealed: r.ObjectSealed, Version: r.KeyVersion}
			}
			objects, err := Opened(ctx, keys, kept...)
			if err != nil {
				return err
			}
			out, shut = make([]orgexport.Row, len(rows)), nil
			for i, r := range rows {
				out[i] = orgexport.Row{Key: r.Key, Value: r.Value}
				if objects[i].Unreadable {
					shut = append(shut, orgexport.Item{Kind: orgexport.KindDeclaration, ID: r.Key})
				} else if out[i], err = out[i].With("object", objects[i].JSON); err != nil {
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
