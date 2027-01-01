package postgres

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ orgservice.Events = (*Store)(nil)

// eventTries is how often an event is tried before it is set aside.
const eventTries = 10

// WithNotices has the notices of what moved be told as events. Without
// it every notice is kept as the release before reads it.
func (s *Store) WithNotices(n orgservice.Notices) *Store {
	s.notices = n
	return s
}

// moved reports whether the notices of org, zero for none, are events,
// and holds the answer until the transaction ends. It is asked before a
// notice is written or taken back.
func (q *queries) moved(ctx context.Context, org grn.GRN) (bool, error) {
	if q.notices == nil {
		return false, nil
	}
	return q.notices.HoldNotices(ctx, q.t, org)
}

// eventLink is the link of a page of org, or of the copy id where org is
// zero.
func eventLink(org grn.GRN, id pgtype.UUID) string {
	name := org.Identifier
	if org.IsZero() {
		name = grn.RootOwner
	}
	return grn.New(name, "document", uuidString(id)).String()
}

// addEvents writes an event of kind for each of whom but by, about the
// place locator of the link, and wakes the taker.
func addEvents(ctx context.Context, q *queries, org grn.GRN, kind, link, locator, by string, whom []string) error {
	if len(whom) == 0 {
		return nil
	}
	of := ""
	if !org.IsZero() {
		of = org.String()
	}
	n, err := q.AddEvents(ctx, db.AddEventsParams{
		OrgGrn: of, Kind: kind, Link: link, Locator: locator, Whom: whom, ByGrn: by,
	})
	if err != nil || n == 0 {
		return pgxerr.Classify(err, "tell an event", nil, nil)
	}
	return pgxerr.Classify(q.NotifyEvents(ctx), "tell an event", nil, nil)
}

// addGone takes the place locator of the link back from whoever holds a
// row of it, and wakes the taker.
func addGone(ctx context.Context, q *queries, org grn.GRN, link, locator string) error {
	of := ""
	if !org.IsZero() {
		of = org.String()
	}
	if err := q.AddGone(ctx, db.AddGoneParams{OrgGrn: of, Link: link, Locator: locator}); err != nil {
		return pgxerr.Classify(err, "take events back", nil, nil)
	}
	return pgxerr.Classify(q.NotifyEvents(ctx), "take events back", nil, nil)
}

// TakeEvent implements orgservice.Events.
func (s *Store) TakeEvent(ctx context.Context, askNobody bool, give func(context.Context, pgx.Tx, orgservice.Event) error) (bool, error) {
	var taken *int64
	var took bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		free, err := q.LockEventTaking(ctx)
		if err != nil || !free {
			return pgxerr.Classify(err, "take an event", nil, nil)
		}
		row, err := q.NextEvent(ctx, askNobody)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return pgxerr.Classify(err, "read an event", nil, nil)
		}
		taken = &row.Number
		e := orgservice.Event{
			Number: row.Number, Kind: row.Kind, Reader: row.ReaderGrn, Link: row.Link, Locator: row.Locator, At: row.At.Time,
		}
		if row.OrgGrn != "" {
			if e.Org, err = grn.Parse(row.OrgGrn); err != nil {
				return errorx.Wrap(err, "stored event", errorx.KindInternal)
			}
		}
		if err := give(ctx, tx, e); err != nil {
			return err
		}
		took = true
		return pgxerr.Classify(q.MarkEventTaken(ctx, row.Number), "take an event", nil, nil)
	})
	if err != nil && taken != nil {
		var failed error
		if errors.Is(err, orgservice.ErrUnanswered) {
			failed = db.New(s.pool).DeferEvent(ctx, *taken)
		} else {
			failed = db.New(s.pool).FailEvent(ctx, db.FailEventParams{Number: *taken, MaxTries: eventTries})
		}
		return failed == nil, errors.Join(err, pgxerr.Classify(failed, "put an event off", nil, nil))
	}
	return took && err == nil, err
}

// EventsWaiting implements orgservice.Events.
func (s *Store) EventsWaiting(ctx context.Context) (orgservice.Waiting, error) {
	row, err := db.New(s.pool).EventsWaiting(ctx)
	if err != nil {
		return orgservice.Waiting{}, pgxerr.Classify(err, "count the events that wait", nil, nil)
	}
	return orgservice.Waiting{Oldest: time.Duration(row.OldestSeconds * float64(time.Second)), SetAside: int(row.SetAside)}, nil
}

// SweepEvents implements orgservice.Events.
func (s *Store) SweepEvents(ctx context.Context) error {
	return pgxerr.Classify(db.New(s.pool).SweepEvents(ctx), "sweep events", nil, nil)
}

var _ orgservice.Sayings = (*Store)(nil)

// SaidComments implements orgservice.Sayings.
func (s *Store) SaidComments(ctx context.Context, org grn.GRN, ids []string) (map[string]orgservice.Comment, error) {
	asked, wanted := askedNodes(ids)
	of := ""
	if !org.IsZero() {
		of = org.String()
	}
	q := s.reads()
	rows, err := q.SaidComments(ctx, db.SaidCommentsParams{Ids: wanted, OrgGrn: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the comments", nil, nil)
	}
	out := make(map[string]orgservice.Comment, len(rows))
	for _, r := range rows {
		owner := ofOrg(org)
		if org.IsZero() {
			owner = ofPerson(r.CopyOwner)
		}
		id := uuidString(r.ID)
		c := orgservice.Comment{
			On: uuidString(r.OnID), By: r.AuthorGrn, Deleted: r.Deleted, Outside: r.Outside,
		}
		if r.EditedAt.Valid {
			c.EditedAt = &r.EditedAt.Time
		}
		held, err := q.open(ctx, owner, c.On, r.KeyVersion, value{seal.Place{Column: colComment, Row: id}, []byte(r.Body), r.BodySealed})
		switch {
		case err == nil:
			c.Body = string(held[0])
		case ctx.Err() != nil:
			return nil, err
		default:
			// A comment that does not open costs its rows their words.
			slog.WarnContext(ctx, "a comment is not read", slog.String("comment", id), slog.String("error", err.Error()))
			c.Unreadable = true
		}
		out[asked[id]] = c
	}
	return out, nil
}

// Sharers implements orgservice.Sayings.
func (s *Store) Sharers(ctx context.Context, reader string, ids []string) (map[string]string, error) {
	asked, wanted := askedNodes(ids)
	rows, err := s.reads().SharedByOf(ctx, db.SharedByOfParams{Reader: reader, Ids: wanted})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who shared the pages", nil, nil)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[asked[uuidString(r.OnID)]] = r.SharedBy
	}
	return out, nil
}

// StillMentions implements orgservice.Sayings.
func (s *Store) StillMentions(ctx context.Context, org grn.GRN, id, who string) (bool, error) {
	page, err := s.Node(ctx, org, id)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.Contains(document.Mentions(page.Body), who), nil
}

// EraseEventsOf takes the erasing of an account into Cowork's events, in
// the transaction that erases it: none is left to tell readers, who are
// the person and their bots, and the rows others hold of the person's
// copies are taken back.
func EraseEventsOf(ctx context.Context, tx pgx.Tx, who grn.GRN, readers []string) error {
	q := db.New(tx)
	if err := q.EraseEventsTo(ctx, readers); err != nil {
		return err
	}
	return q.TakeBackCopiesOf(ctx, who.String())
}
