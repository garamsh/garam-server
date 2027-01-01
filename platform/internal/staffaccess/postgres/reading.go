package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam-server/platform/internal/staffaccess/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Readings implements staffaccess.Readings.
type Readings struct{ q *db.Queries }

var _ staffaccess.Readings = (*Readings)(nil)

// NewReadings constructs it over pool, which writes the lines.
func NewReadings(pool *pgxpool.Pool) *Readings { return &Readings{q: db.New(pool)} }

const (
	// readingConns is how many connections staff read by.
	readingConns = 4
	// readingWithin is the longest that one statement of theirs runs.
	readingWithin = "30s"
)

// PoolToRead answers a pool on the database of cfg whose every
// transaction the database holds to reading, for what staff read
// (ADR-0479 decision 11), and which ends a statement that runs on.
func PoolToRead(ctx context.Context, cfg *pgxpool.Config) (*pgxpool.Pool, error) {
	cfg = cfg.Copy()
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = readingWithin
	cfg.MaxConns, cfg.MinConns = readingConns, 0
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errorx.Wrap(err, "the connections garam's staff read by", errorx.KindUnavailable)
	}
	return pool, nil
}

// Opened implements staffaccess.Readings.
func (r *Readings) Opened(ctx context.Context, org grn.GRN) ([]staffaccess.Opened, error) {
	const op = "read what garam's staff may read"
	rows, err := r.q.Opened(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]staffaccess.Opened, len(rows))
	for i, row := range rows {
		thing, err := grn.Parse(row.ThingGrn)
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
		out[i] = staffaccess.Opened{
			Scope: staffaccess.Scope{Thing: thing, Opens: staffaccess.Opens(row.Opens)}, Name: row.Name, Grant: uuid.UUID(row.ID.Bytes).String(), EndsAt: row.EndsAt.Time,
		}
	}
	return out, nil
}

// BotsOf implements staffaccess.Readings.
func (r *Readings) BotsOf(ctx context.Context, org, thing grn.GRN, after string, most int) ([]staffaccess.StandingBot, error) {
	const op = "list the bots of a team"
	rows, err := r.q.BotsOf(ctx, db.BotsOfParams{OrgGrn: org.String(), Things: []string{thing.String()}, After: after, Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]staffaccess.StandingBot, len(rows))
	for i, row := range rows {
		g, err := grn.Parse(row.Grn)
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
		out[i] = staffaccess.StandingBot{GRN: g, Name: row.Name}
	}
	return out, nil
}

// BotStandsIn implements staffaccess.Readings.
func (r *Readings) BotStandsIn(ctx context.Context, org, bot grn.GRN, things []string) ([]string, error) {
	rows, err := r.q.BotsOf(ctx, db.BotsOfParams{OrgGrn: org.String(), Things: things, Only: bot.String(), Most: int32(len(things))})
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.OfGrn
	}
	return out, pgxerr.Classify(err, "read which teams a bot stands in", nil, nil)
}

// Keep implements staffaccess.Readings.
func (r *Readings) Keep(ctx context.Context, l staffaccess.Line) error {
	grant, err := grantID(l.Grant)
	if err != nil {
		return err
	}
	p := db.KeepParams{
		OrgGrn: l.Org.String(), GrantID: grant, StaffGrn: l.Staff.String(), StaffName: l.Name, ItemGrn: l.Item.String(), Kind: l.Kind,
	}
	if l.Listed != nil {
		p.Listed = pgtype.Int4{Int32: int32(*l.Listed), Valid: true}
	}
	kept, err := r.q.Keep(ctx, p)
	if err == nil && kept == 0 {
		return staffaccess.ErrNotFound
	}
	return pgxerr.Classify(err, "keep what garam's staff were answered", nil, nil)
}
