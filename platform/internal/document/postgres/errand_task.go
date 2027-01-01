package postgres

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// pageIDs is those of ids that can name a page.
func pageIDs(ids []string) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if page, err := nodeID(id); err == nil {
			out = append(out, page)
		}
	}
	return out
}

// MayReadForTask implements document.ErrandStore.
func (s *Store) MayReadForTask(ctx context.Context, t document.TaskReading, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	held, err := errandPages(ctx, s.reads(), t.Org, pageIDs(t.Linked), pageIDs(ids))
	if err != nil {
		return nil, err
	}
	var may []string
	for id, page := range held {
		if page.Beneath && page.Covers(t.Readers) {
			may = append(may, id)
		}
	}
	slices.Sort(may)
	lets, err := covered(may)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range may {
		if lets[id] {
			out[id] = true
		}
	}
	return out, nil
}

// KeepTaskReads implements document.ErrandStore.
func (s *Store) KeepTaskReads(ctx context.Context, t document.TaskReading, ids []string) (bool, error) {
	pages := pageIDs(ids)
	if len(pages) == 0 {
		return false, nil
	}
	var marked bool
	err := s.plain(ctx, "keep what the bot reads", func(q *queries) error {
		if err := q.PutTaskErrandReads(ctx, db.PutTaskErrandReadsParams{
			Task: mustID(t.Task), OrgGrn: t.Org.String(), BotGrn: t.Bot,
			Conversation: int32(t.Conversation), Pages: pages,
		}); err != nil {
			return pgxerr.Classify(err, "keep what the bot reads", nil, nil)
		}
		var err error
		marked, err = q.AnyPageMarked(ctx, db.AnyPageMarkedParams{OrgGrn: t.Org.String(), Ids: pages})
		return pgxerr.Classify(err, "read the pages", nil, nil)
	})
	return marked, err
}

// ReadersAmong implements document.ErrandStore.
func (s *Store) ReadersAmong(ctx context.Context, org grn.GRN, ids []string) ([]document.ErrandReader, error) {
	rows, err := s.reads().ReadersAmong(ctx, db.ReadersAmongParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the task's readers", nil, nil)
	}
	out := make([]document.ErrandReader, len(rows))
	for i, r := range rows {
		out[i] = document.ErrandReader{ID: r.Grn, Owner: r.Owner}
	}
	return out, nil
}
