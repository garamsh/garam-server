package postgres

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestAgainWaitsBetweenTheRunsOfADeadlock(t *testing.T) {
	deadlock := &pgconn.PgError{Code: "40P01"}
	synctest.Test(t, func(t *testing.T) {
		var at []time.Time
		err := again(context.Background(), func() error {
			at = append(at, time.Now())
			return deadlock
		})
		assert.ErrorIs(t, err, deadlock)
		assert.Len(t, at, deadlockTries)
		for i := 1; i < len(at); i++ {
			assert.GreaterOrEqual(t, at[i].Sub(at[i-1]), retryAfter)
			assert.Less(t, at[i].Sub(at[i-1]), retryBy)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		runs := 0
		began := time.Now()
		err := again(ctx, func() error {
			runs++
			cancel()
			return deadlock
		})
		assert.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 1, runs)
		assert.Zero(t, time.Since(began))
	})
	synctest.Test(t, func(t *testing.T) {
		other, runs := errors.New("another"), 0
		assert.ErrorIs(t, again(context.Background(), func() error { runs++; return other }), other)
		assert.Equal(t, 1, runs)
	})
}
