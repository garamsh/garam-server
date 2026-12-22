package pglisten

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAside_APayloadNobodyWaitsForTakesNoPlace holds that what a channel
// does not want never holds up the connection, however much of it there
// is, and that what it wants is handled.
func TestAside_APayloadNobodyWaitsForTakesNoPlace(t *testing.T) {
	ctx, end := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer running.Wait()
	defer end()
	busy, got := make(chan struct{}), make(chan string, 1)
	hand := aside(ctx, &running, Channel{
		Wanted: func(p string) bool { return p == "wanted" },
		Notified: func(_ context.Context, p string) error {
			<-busy
			got <- p
			return nil
		},
	})
	require.NoError(t, hand(ctx, "wanted"))
	for n := range 2 * asideQueue {
		require.NoError(t, hand(ctx, strconv.Itoa(n)))
	}
	close(busy)
	assert.Equal(t, "wanted", <-got)
}
