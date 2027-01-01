package cli

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Internal: the taker is the composition root's, and no exported surface
// reaches it without a queue.
func TestNewTaker_TakesSeveralAtOnceAndBoundsEachLookup(t *testing.T) {
	var left time.Duration
	taker := newTaker(t.Context(), func(ctx context.Context, _ string) ([]string, error) {
		until, bounded := ctx.Deadline()
		require.True(t, bounded)
		left = time.Until(until)
		return nil, nil
	})

	_, err := taker.Lookup("s._domainkey.elsewhere.test")
	require.NoError(t, err)

	assert.Equal(t, 4, taker.Takers)
	assert.LessOrEqual(t, left, 3*time.Second)
}
