package device_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
)

// swept is a store whose first sweep fails.
type swept struct {
	device.Store
	calls chan int
	count int
}

func (s *swept) Sweep(context.Context) error {
	s.count++
	s.calls <- s.count
	if s.count == 1 {
		return errors.New("no database")
	}
	return nil
}

func TestDeviceSweep_GoesOnPastAFailureUntilItIsEnded(t *testing.T) {
	store := &swept{calls: make(chan int, 1)}
	ctx, end := context.WithCancel(t.Context())
	warned, done := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(done)
		device.NewService(store, time.Now).SweepEvery(ctx, time.Millisecond, func(err error) {
			warned <- err
		})
	}()
	await := func() {
		select {
		case <-store.calls:
		case <-time.After(5 * time.Second):
			require.FailNow(t, "no sweep")
		}
	}

	await()
	await()
	assert.EqualError(t, <-warned, "no database")
	end()
	for {
		select {
		case <-store.calls:
		case <-done:
			return
		case <-time.After(5 * time.Second):
			require.FailNow(t, "the sweeping did not end")
		}
	}
}
