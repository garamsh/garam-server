package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// PageTitles implements document.NodeStore.
func (s *Store) PageTitles(ctx context.Context, org grn.GRN, ids []string) (map[string]string, error) {
	held, err := s.heldPages(ctx, org, ids)
	if err != nil {
		return nil, err
	}
	titles := make(map[string]string, len(held))
	for id, p := range held {
		if !p.Unreadable {
			titles[id] = p.Title
		}
	}
	return titles, nil
}

// MarkedPages implements document.NodeStore.
func (s *Store) MarkedPages(ctx context.Context, org grn.GRN, ids []string) (map[string]bool, error) {
	params := db.MarkedPagesParams{OrgGrn: org.String(), Ids: make([]pgtype.UUID, 0, len(ids))}
	for _, id := range ids {
		if pid, err := nodeID(id); err == nil {
			params.Ids = append(params.Ids, pid)
		}
	}
	rows, err := s.reads().MarkedPages(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the marks of pages", nil, nil)
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[uuidString(r.ID)] = r.Outside
	}
	return out, nil
}
