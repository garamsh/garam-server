package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/audit/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// EventStore reads the send and change events an organization's
// audit holds (ADR-0201). It writes none: a send is written inside
// its outcome's transaction by RecordSend and a change by the
// database's own triggers.
type EventStore struct {
	q *db.Queries
}

// NewEventStore constructs the store over pool.
func NewEventStore(pool *pgxpool.Pool) *EventStore {
	return &EventStore{q: db.New(pool)}
}

// ListSends pages the send events naming org on either side, newest
// first.
func (s *EventStore) ListSends(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]audit.RecordedSend, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	id, err := pgxtype.AfterInt64(f.After)
	if err != nil {
		return nil, err
	}
	params := db.ListSendsParams{OrgGrn: pgtype.Text{String: org.String(), Valid: true}, AfterAt: at, AfterID: id}
	if f.Limit > 0 {
		params.RowLimit = pgtype.Int4{Int32: int32(f.Limit), Valid: true}
	}
	rows, err := s.q.ListSends(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "list send events", nil, nil)
	}
	out := make([]audit.RecordedSend, 0, len(rows))
	for _, row := range rows {
		sender, err := grn.Parse(row.SenderGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "stored send event sender", errorx.KindInternal)
		}
		recipient, err := grn.Parse(row.RecipientGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "stored send event recipient", errorx.KindInternal)
		}
		var created = pgxtype.Time(row.MessageCreatedAt)
		stored := row.RecordedAt.Time
		if created != nil {
			stored = *created
		}
		e, err := audit.ReconstructSend(sender, recipient, audit.Decision(row.Decision), row.MessageID.String,
			stored, row.RecordedAt.Time)
		if err != nil {
			return nil, err
		}
		e.ID = row.ID
		if row.OwnerGrn.Valid {
			owner, err := grn.Parse(row.OwnerGrn.String)
			if err != nil {
				return nil, errorx.Wrap(err, "send event owner", errorx.KindInternal)
			}
			e.Send = e.Send.ForOwner(owner)
		}
		out = append(out, e)
	}
	return out, nil
}

// ListChanges pages org's change events, newest first.
func (s *EventStore) ListChanges(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]audit.RecordedChange, error) {
	at, err := pgxtype.AfterTime(f.After)
	if err != nil {
		return nil, err
	}
	id, err := pgxtype.AfterInt64(f.After)
	if err != nil {
		return nil, err
	}
	params := db.ListChangesParams{OrgGrn: org.String(), AfterAt: at, AfterID: id}
	if f.Limit > 0 {
		params.RowLimit = pgtype.Int4{Int32: int32(f.Limit), Valid: true}
	}
	rows, err := s.q.ListChanges(ctx, params)
	if err != nil {
		return nil, pgxerr.Classify(err, "list change events", nil, nil)
	}
	out := make([]audit.RecordedChange, 0, len(rows))
	for _, row := range rows {
		subject, err := grn.Parse(row.SubjectGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "stored change event subject", errorx.KindInternal)
		}
		e, err := audit.ReconstructChange(subject, audit.Change(row.Change), row.RoleBefore.String, row.RoleAfter.String,
			row.RecordedAt.Time)
		if err != nil {
			return nil, err
		}
		e.ID = row.ID
		out = append(out, e)
	}
	return out, nil
}
