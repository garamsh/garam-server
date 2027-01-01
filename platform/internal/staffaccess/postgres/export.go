package postgres

import (
	"cmp"
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/staffaccess/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: what owners allowed garam's
// staff to read, and what they read.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	if err := orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/staff-grants.jsonl", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, shut, err := s.exportGrants(ctx, org, after)
		if err != nil {
			return nil, err
		}
		for _, id := range shut {
			w.Pass(orgexport.Item{Kind: orgexport.KindStaffGrant, ID: id})
		}
		return rows, nil
	}); err != nil {
		return err
	}
	return orgexport.LineRows(ctx, w, orgexport.FolderRecords+"/staff-reads.jsonl", func(ctx context.Context, after string) (out []orgexport.Row, err error) {
		const op = "read what garam's staff read for an organization's file"
		err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, _ seal.PageKeys) error {
			rows, err := db.New(tx).ExportReads(ctx, db.ExportReadsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			out = orgexport.AsRows(rows)
			return pgxerr.Classify(err, op, nil, nil)
		})
		return out, err
	})
}

// exportGrants answers a page of the grants of org, and the IDs of those
// whose reason does not open.
func (s *Store) exportGrants(ctx context.Context, org grn.GRN, after string) (out []orgexport.Row, shut []string, err error) {
	const op = "read what garam's staff were allowed for an organization's file"
	from, err := uuid.Parse(cmp.Or(after, uuid.Nil.String()))
	if err != nil {
		return nil, nil, errorx.Wrap(err, op, errorx.KindInternal)
	}
	err = s.keys.SnapshotPages(ctx, op, func(tx pgx.Tx, keys seal.PageKeys) error {
		rows, err := db.New(tx).ExportGrants(ctx, db.ExportGrantsParams{OrgGrn: org.String(), After: uid(from), Most: orgexport.PageSize})
		if err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		out, shut = make([]orgexport.Row, len(rows)), nil
		for i, r := range rows {
			id := uuid.UUID(r.ID.Bytes).String()
			out[i] = orgexport.Row{Key: id, Value: r.Value}
			reason, err := reasonOf(ctx, keys, org, id, r.KeyVersion, r.Reason)
			if err != nil {
				return err
			}
			if reason == "" {
				shut = append(shut, id)
				continue
			}
			if out[i], err = out[i].With("reason", reason); err != nil {
				return err
			}
		}
		return nil
	})
	return out, shut, err
}
