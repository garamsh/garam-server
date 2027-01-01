package postgres

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/pgxerr"
)

// looking is the advisory lock of the look at every domain.
const looking = `hashtextextended('email domains look', 0)`

// Looking runs look unless another server of the deployment is looking,
// so that each domain that is due is looked at once (ADR-0476 decision
// 4).
func (s *Store) Looking(ctx context.Context, look func(context.Context) error) (err error) {
	const op = "hold the look at the email domains"
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	defer conn.Release()
	var held bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+looking+`)`).Scan(&held); err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if !held {
		return nil
	}
	defer func() {
		// A connection that may still hold the lock does not go back to
		// the pool.
		if _, unlocked := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(`+looking+`)`); unlocked != nil {
			err = errors.Join(err, pgxerr.Classify(unlocked, op, nil, nil), conn.Conn().Close(context.WithoutCancel(ctx)))
		}
	}()
	return look(ctx)
}
