package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/botrun/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// RunsOf answers at most most of the runs of bot after the one after is
// at, the latest first.
func (s *Store) RunsOf(ctx context.Context, org, bot grn.GRN, after listfilter.Cursor, most int) ([]botrun.Ran, error) {
	const op = "list the runs of a bot"
	p := db.RunsOfParams{OrgGrn: org.String(), BotGrn: bot.String(), Most: int32(most)}
	if !after.IsZero() {
		at, err := after.Time()
		if err != nil || p.BeforeID.Scan(after.ID) != nil {
			return nil, listfilter.ErrToken
		}
		p.BeforeAt = pgtype.Timestamptz{Time: at, Valid: true}
	}
	rows, err := s.q.RunsOf(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]botrun.Ran, len(rows))
	for i, r := range rows {
		out[i] = botrun.Ran{
			ID: r.ID.String(), Kind: botrun.Kind(r.Kind), Outside: r.Outside, BegunAt: r.BegunAt.Time, Ended: r.Ended.String, Askers: r.Askers,
		}
		if r.EndedAt.Valid {
			out[i].EndedAt = &r.EndedAt.Time
		}
	}
	return out, nil
}
