package keptsecret_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/keptsecret"
)

// forgetting counts the calls to Forget and fails each.
type forgetting struct {
	keptsecret.Store
	calls chan struct{}
}

func (f forgetting) Forget(ctx context.Context) error {
	select {
	case f.calls <- struct{}{}:
	case <-ctx.Done():
	}
	return errors.New("no database")
}

func TestSweep_ForgetsNowAndAgainThoughAPassFails(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	store := forgetting{calls: make(chan struct{})}
	warned := make(chan error, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		keptsecret.Sweep(ctx, store, time.Millisecond, func(err error) {
			select {
			case warned <- err:
			default:
			}
		})
	}()

	for range 2 {
		select {
		case <-store.calls:
		case <-time.After(5 * time.Second):
			require.Fail(t, "no pass over what has expired")
		}
	}
	assert.EqualError(t, <-warned, "no database")
	stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "the sweep outlived its context")
	}
}
