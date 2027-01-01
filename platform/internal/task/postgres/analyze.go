package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
)

// Analyze has the database read the tables the move filled: without
// their statistics a list is read many times slower until the autovacuum
// comes.
func (s *Store) Analyze(ctx context.Context) error {
	return s.keys.WithPages(ctx, "analyze the task tables", func(t pgx.Tx, _ seal.PageKeys) error {
		_, err := t.Exec(ctx, `ANALYZE tasks, task_people, task_links, task_moves, task_comments, task_questions,
			task_answers, task_errands, task_errand_events, inbox_rows`)
		return pgxerr.Classify(err, "analyze the task tables", nil, nil)
	})
}
