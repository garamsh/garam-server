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
		var shut []orgexport.Item
		err := s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
			q := s.q.WithTx(tx)
			rows, err := q.ExportSeats(ctx, db.ExportSeatsParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
			if err != nil {
				return pgxerr.Classify(err, op, nil, nil)
			}
			out = orgexport.AsRows(rows)
			shut, err = withTerms(ctx, q, keys, org, out)
			return err
		})
		if err != nil {
			return nil, err
		}
		for _, item := range shut {
			w.Pass(item)
		}
		return out, nil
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

// withTerms gives each of seats every version of its terms, and answers
// the seats of which one tells what does not open.
func withTerms(ctx context.Context, q *db.Queries, keys seal.Keys, org grn.GRN, seats []orgexport.Row) ([]orgexport.Item, error) {
	addresses := make([]string, len(seats))
	for i, s := range seats {
		addresses[i] = s.Key
	}
	rows, err := q.ExportSeatTerms(ctx, addresses)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the terms of an organization's seats for its file", nil, nil)
	}
	kept := make([]sealedtext.Kept, len(rows))
	for i, r := range rows {
		kept[i] = keptTerms(org, db.BotSeatTerm{
			SeatGrn: r.SeatGrn, Version: r.Version, Instructions: r.Instructions,
			InstructionsSealed: r.InstructionsSealed, SealedFor: r.SealedFor, KeyVersion: r.KeyVersion,
		})
	}
	told, err := sealedtext.Open(ctx, keys, kept...)
	if err != nil {
		return nil, err
	}
	var shut []orgexport.Item
	terms := map[string][]json.RawMessage{}
	for i, r := range rows {
		t := orgexport.Row{Value: r.Value}
		if told[i].Unreadable {
			shut = append(shut, orgexport.Item{Kind: orgexport.KindSeat, ID: r.SeatGrn})
		} else if t, err = t.With("instructions", told[i].Text); err != nil {
			return nil, err
		}
		terms[r.SeatGrn] = append(terms[r.SeatGrn], t.Value)
	}
	for i, s := range seats {
		if seats[i], err = s.With("terms", terms[s.Key]); err != nil {
			return nil, err
		}
	}
	return shut, nil
}
