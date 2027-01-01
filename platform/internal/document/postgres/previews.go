package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgservice.Service = (*Store)(nil)

// Previews implements orgservice.Service.
func (s *Store) Previews(ctx context.Context, org grn.GRN, ids []string) (map[string]orgservice.Preview, error) {
	asked, wanted := askedNodes(ids)
	q := s.reads()
	rows, err := q.HeldPageTitles(ctx, db.HeldPageTitlesParams{
		OrgGrn: org.String(), Memory: string(document.ReservedMemory), Ids: wanted,
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "read page titles", nil, nil)
	}
	out := make(map[string]orgservice.Preview, len(rows))
	for _, r := range rows {
		title, err := q.nodeTitle(ctx, org, r.ID, r.KeyVersion, r.Title, r.TitleSealed)
		out[asked[uuidString(r.ID)]] = preview(ctx, r.ID, orgservice.Preview{
			Title: title, Kind: r.Kind, ChangedAt: r.ChangedAt.Time,
		}, err)
	}
	return out, nil
}

// CopyPreviews implements orgservice.Service.
func (s *Store) CopyPreviews(ctx context.Context, reader string, ids []string) (map[string]orgservice.Preview, error) {
	asked, wanted := askedNodes(ids)
	q := s.reads()
	rows, err := q.ReadableCopies(ctx, db.ReadableCopiesParams{ReaderGrn: reader, Ids: wanted})
	if err != nil {
		return nil, pgxerr.Classify(err, "read shared page titles", nil, nil)
	}
	out := make(map[string]orgservice.Preview, len(rows))
	for _, r := range rows {
		name, err := q.copyName(ctx, r.OwnerGrn, r.ID, r.KeyVersion, r.Name, r.NameSealed)
		out[asked[uuidString(r.ID)]] = preview(ctx, r.ID, orgservice.Preview{
			Title: name, Kind: "page", ChangedAt: r.ChangedAt.Time,
		}, err)
	}
	return out, nil
}

// askedNodes is the IDs among ids, each answered under the spelling it
// was asked by. What is no ID names nothing.
func askedNodes(ids []string) (map[string]string, []pgtype.UUID) {
	asked := make(map[string]string, len(ids))
	wanted := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		pid, err := nodeID(id)
		if err != nil {
			continue
		}
		wanted = append(wanted, pgtype.UUID(pid))
		asked[uuidString(pid)] = id
	}
	return asked, wanted
}

// preview is p, or one without its words where opening them failed: a
// title that does not open costs that page its title and no other.
func preview(ctx context.Context, id pgtype.UUID, p orgservice.Preview, err error) orgservice.Preview {
	if err == nil {
		return p
	}
	slog.WarnContext(ctx, "a page's title is not read",
		slog.String("node", uuidString(id)), slog.String("error", err.Error()))
	p.Title, p.Unreadable = "", true
	return p
}
