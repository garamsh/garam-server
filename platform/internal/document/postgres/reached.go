package postgres

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// What garam's staff read of an organization's pages where an owner
// allowed it: those shared with a team or a project by name (ADR-0479
// decision 11). Who may read them is decided before these are called.

// ReachedBy answers those of things, teams and projects of org, that the
// page id is shared with.
func (s *Store) ReachedBy(ctx context.Context, org grn.GRN, id string, things []string) ([]string, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, err
	}
	out, err := db.New(s.pool).ReachedBy(ctx, db.ReachedByParams{OrgGrn: org.String(), ID: pid, Things: things})
	return out, pgxerr.Classify(err, "read which teams a page is shared with", nil, nil)
}

// ReachedPages answers at most most of the pages that thing, a team or a
// project of org, is shared with, after the page after by ID, and from
// the first where after is empty. The title of one that does not open is
// empty.
func (s *Store) ReachedPages(ctx context.Context, org, thing grn.GRN, after string, most int) ([]document.ReachedPage, error) {
	from, err := exportedAfter(after)
	if err != nil {
		return nil, document.ErrUnknownNode
	}
	q := s.reads()
	rows, err := q.ReachedPages(ctx, db.ReachedPagesParams{OrgGrn: org.String(), Thing: thing.String(), After: from, Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the pages a team is shared with", nil, nil)
	}
	out := make([]document.ReachedPage, len(rows))
	for i, r := range rows {
		id := uuidString(r.ID)
		title, err := q.openText(ctx, ofOrg(org), id, r.KeyVersion, seal.Place{Column: colNodeTitle}, r.Title, r.TitleSealed)
		if err != nil && !shut(err) {
			return nil, err
		}
		out[i] = document.ReachedPage{ID: id, Kind: document.NodeKind(r.Kind), Title: title}
	}
	return out, nil
}

// KeptComments answers at most most of the comments on the page id after
// the one numbered after, the first first, how many did not open, and the
// number to go on after, 0 where none follow.
func (s *Store) KeptComments(ctx context.Context, org grn.GRN, id string, after int64, most int) ([]document.KeptComment, int, int64, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, 0, 0, err
	}
	some, left, next, more, err := s.keptComments(ctx, org, pid, after, most)
	if !more {
		next = 0
	}
	return some, len(left), next, err
}
