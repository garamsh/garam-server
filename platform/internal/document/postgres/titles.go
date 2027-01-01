package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// PageTitles implements document.NodeStore.
func (s *Store) PageTitles(ctx context.Context, org grn.GRN, ids []string) (map[string]string, error) {
	params := db.HeldPageTitlesParams{OrgGrn: org.String(), Memory: string(document.ReservedMemory)}
	// Each title is answered under the spelling it was asked by.
	asked := make(map[string]string, len(ids))
	for _, id := range ids {
		pid, err := nodeID(id)
		if err != nil {
			continue
		}
		params.Ids = append(params.Ids, pgtype.UUID(pid))
		asked[uuidString(pid)] = id
	}
	q := s.reads()
	rows, err := q.HeldPageTitles(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "read page titles", nil, nil)
	}
	titles := make(map[string]string, len(rows))
	for _, r := range rows {
		title, err := q.nodeTitle(ctx, org, r.ID, r.KeyVersion, r.Title, r.TitleSealed)
		// One title that does not open costs that page its title and no
		// other.
		if err != nil {
			slog.WarnContext(ctx, "a page's title is not read",
				slog.String("node", uuidString(r.ID)), slog.String("error", err.Error()))
			continue
		}
		titles[asked[uuidString(r.ID)]] = title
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
