package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var (
	_ orgservice.Notices = (*Store)(nil)
	_ orgservice.Inbox   = (*Store)(nil)
)

// HoldNotices implements orgservice.Notices. Of an organization it takes
// a lock of its own rather than a row's, since an organization the move
// has not begun on has no row, and shared, so that notices are written
// side by side.
func (s *Store) HoldNotices(ctx context.Context, tx pgx.Tx, org grn.GRN) (bool, error) {
	q := db.New(tx)
	var moved any
	var err error
	if org.IsZero() {
		moved, err = q.HoldNoticeMove(ctx)
	} else {
		if err = q.HoldOrgNotices(ctx, org.String()); err == nil {
			moved, err = q.TasksMoved(ctx, org.String())
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, pgxerr.Classify(err, "read whether notices are moved", nil, nil)
	}
	return moved == true, nil
}

// linkOf reports whether link is a thing the events of org may be about:
// a page of the organization, or a copy where org is zero.
func linkOf(org grn.GRN, link string) bool {
	name := org.Identifier
	if org.IsZero() {
		name = grn.RootOwner
	}
	id, found := strings.CutPrefix(link, grn.New(name, "document", "").String())
	if !found {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// AddEvent implements orgservice.Inbox: the base asks nothing of what the
// event says but that its link is the service's and its reader is of the
// organization, where it has one.
func (s *Store) AddEvent(ctx context.Context, tx pgx.Tx, e orgservice.Event) error {
	q := db.New(tx)
	if !linkOf(e.Org, e.Link) {
		return errorx.New(errorx.KindInternal, "an event's link is not its service's")
	}
	of := ""
	// A gone that names no reader takes its place back from each.
	every := e.Kind == orgservice.Gone && e.Reader == ""
	if !e.Org.IsZero() {
		of = e.Org.String()
	}
	switch {
	case every:
	case e.Org.IsZero():
		there, err := q.ReaderExists(ctx, e.Reader)
		if err != nil || !there.Bool {
			return pgxerr.Classify(err, "read whether a reader is there", nil, nil)
		}
	default:
		there, err := q.ReaderIsOfOrg(ctx, db.ReaderIsOfOrgParams{OrgGrn: of, Who: e.Reader})
		if err != nil || !there {
			return pgxerr.Classify(err, "read who is of an organization", nil, nil)
		}
	}
	if e.Kind == orgservice.Gone {
		return pgxerr.Classify(q.TakeBackEventRows(ctx, db.TakeBackEventRowsParams{
			Who: e.Reader, Link: e.Link, OrgGrn: of, Locator: e.Locator,
		}), "take a row back", nil, nil)
	}
	if e.Locator != "" {
		if err := q.ReplaceEventRows(ctx, db.ReplaceEventRowsParams{
			Who: e.Reader, Link: e.Link, OrgGrn: of, Locator: e.Locator, Service: e.Service, Event: e.Number,
		}); err != nil {
			return pgxerr.Classify(err, "take the row of a place back", nil, nil)
		}
	}
	return pgxerr.Classify(q.AddEventRow(ctx, db.AddEventRowParams{
		Service: pgtype.Text{String: e.Service, Valid: true},
		Who:     e.Reader, OrgGrn: of, Link: e.Link, Event: pgtype.Int8{Int64: e.Number, Valid: true},
		EventKind: pgtype.Text{String: e.Kind, Valid: true}, Locator: pgtype.Text{String: e.Locator, Valid: true}, At: stamp(e.At),
	}), "add a row of the Inbox", nil, nil)
}

// SweepRows implements orgservice.Inbox.
func (s *Store) SweepRows(ctx context.Context) error {
	const op = "sweep the Inbox"
	return s.keys.WithPages(ctx, op, func(tx pgx.Tx, _ seal.PageKeys) error {
		q := db.New(tx)
		if err := q.SweepGoneRows(ctx); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
		return pgxerr.Classify(q.SweepOldRows(ctx), op, nil, nil)
	})
}
