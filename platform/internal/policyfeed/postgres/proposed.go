package postgres

import (
	"context"
	"reflect"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
)

// The rows each change writes, and no more of it than what an entity is
// read from.
var memberships = map[string]struct{ add, remove, empty string }{
	policyfeed.TeamType: {
		add:    `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		remove: `DELETE FROM group_members WHERE group_grn = $1 AND member_grn = $2`,
		empty:  `DELETE FROM group_members WHERE group_grn = $1`,
	},
	policyfeed.ProjectType: {
		add:    `INSERT INTO project_members (project_grn, member_grn) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		remove: `DELETE FROM project_members WHERE project_grn = $1 AND member_grn = $2`,
		empty:  `DELETE FROM project_members WHERE project_grn = $1`,
	},
}

// Proposed answers what each of the entities named would be once change
// was made, leaving out those it changes nothing of. It writes the rows
// in a transaction it rolls back, so that an entity is read by what
// reads it for delivery, and nothing is stored.
func (s *Store) Proposed(
	ctx context.Context, change policyfeed.Membership, of []policyfeed.Entity,
) ([]policyfeed.Entry, error) {
	sql, ok := memberships[change.In.Type]
	if !ok {
		return nil, errorx.New(errorx.KindInternal, "no membership of "+change.In.Type)
	}
	statement, args := sql.empty, []any{change.In.ID}
	if change.Member != "" {
		statement, args = sql.remove, []any{change.In.ID, change.Member}
		if change.Adds {
			statement = sql.add
		}
	}
	marks := make([]mark, len(of))
	for i, e := range of {
		marks[i] = mark{entity: e}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	before, err := readEntries(ctx, tx, marks)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, statement, args...); err != nil {
		return nil, pgxerr.Classify(err, "propose a membership", nil, nil)
	}
	after, err := readEntries(ctx, tx, marks)
	if err != nil {
		return nil, err
	}
	var changed []policyfeed.Entry
	for i, entry := range after {
		if !reflect.DeepEqual(entry, before[i]) {
			changed = append(changed, entry)
		}
	}
	return changed, nil
}
