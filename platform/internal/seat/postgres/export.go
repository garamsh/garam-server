package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgexport.Part = (*Store)(nil)

// WriteExport implements orgexport.Part: an organization's seats, the
// roles their bots were given and what happened to each.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read an organization's seats for its file"
	if err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/seats.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		var out []orgexport.Row
		err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
			q := s.q.WithTx(tx)
			rows, err := q.ExportSeats(ctx, db.ExportSeatsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			out = orgexport.AsRows(rows)
			return withTerms(ctx, q, keys, org, out)
		})
		return out, err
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

// withTerms gives each of seats every version of its terms.
func withTerms(ctx context.Context, q *db.Queries, keys seal.Keys, org grn.GRN, seats []orgexport.Row) error {
	addresses := make([]string, len(seats))
	for i, s := range seats {
		addresses[i] = s.Key
	}
	rows, err := q.ExportSeatTerms(ctx, addresses)
	if err != nil {
		return pgxerr.Classify(err, "read the terms of an organization's seats for its file", nil, nil)
	}
	kept := make([]sealedtext.Kept, len(rows))
	for i, r := range rows {
		kept[i] = keptTerms(org, db.BotSeatTerm{
			SeatGrn: r.SeatGrn, Version: r.Version, Instructions: r.Instructions,
			InstructionsSealed: r.InstructionsSealed, SealedFor: r.SealedFor, KeyVersion: r.KeyVersion,
		})
	}
	told, err := sealedtext.Read(ctx, keys, kept...)
	if err != nil {
		return err
	}
	terms := map[string][]json.RawMessage{}
	for i, r := range rows {
		t, err := orgexport.Row{Value: r.Value}.With("instructions", told[i])
		if err != nil {
			return err
		}
		terms[r.SeatGrn] = append(terms[r.SeatGrn], t.Value)
	}
	for i, s := range seats {
		if seats[i], err = s.With("terms", terms[s.Key]); err != nil {
			return err
		}
	}
	return nil
}
