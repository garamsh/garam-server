package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// queuedCount is how many sessions wait behind the transactions held:
// on a lock one of them holds or queues for ahead, or behind a session
// that does. A test waits on its own locks and counts no other wait:
// one that has nothing to do with it would let its next step run before
// the call under test has reached its place.
func queuedCount(t *testing.T, p *pgxpool.Pool, held ...pgx.Tx) int {
	t.Helper()
	pids := make([]int32, len(held))
	for i, tx := range held {
		pids[i] = int32(tx.Conn().PgConn().PID())
	}
	return countRows(t, p, `WITH RECURSIVE waiting AS MATERIALIZED (
			SELECT pid, pg_blocking_pids(pid) AS blockers FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'),
		queued (pid) AS (
			SELECT pid FROM waiting WHERE blockers && $1::int[]
			UNION
			SELECT w.pid FROM waiting w JOIN queued q ON q.pid = ANY (w.blockers))
		SELECT count(*) FROM queued`, pids)
}

// awaitLockWaiters returns once n sessions queue behind held.
func awaitLockWaiters(t *testing.T, p *pgxpool.Pool, held pgx.Tx, n int) {
	t.Helper()
	require.Eventually(t, func() bool { return queuedCount(t, p, held) >= n },
		10*time.Second, 10*time.Millisecond)
}

// TestLockWaits_AWaitBehindAnothersLockIsNotCounted holds the count the
// lock order tests step by to the waits of their own.
func TestLockWaits_AWaitBehindAnothersLockIsNotCounted(t *testing.T) {
	ctx := context.Background()
	p := pool(t)
	hold := func(key int) pgx.Tx {
		tx, err := p.Begin(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, key)
		require.NoError(t, err)
		return tx
	}
	done := make(chan error, 2)
	queue := func(key int) {
		go func() {
			_, err := p.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, key)
			done <- err
		}()
	}

	ours, another := hold(1), hold(2)
	queue(2)
	awaitLockWaiters(t, p, another, 1)
	require.Equal(t, 0, queuedCount(t, p, ours), "another's wait is not ours")

	queue(1)
	awaitLockWaiters(t, p, ours, 1)
	require.Equal(t, 1, queuedCount(t, p, ours))
	require.Equal(t, 2, queuedCount(t, p, ours, another))

	require.NoError(t, ours.Rollback(ctx))
	require.NoError(t, another.Rollback(ctx))
	require.NoError(t, <-done)
	require.NoError(t, <-done)
}
