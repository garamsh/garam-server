package api

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// An address refused because its network is full has counted nothing of
// its own, so it starts again as soon as the network does.
func TestStartBounds_AFullNetworkIsRefusedBeforeItsAddressCounts(t *testing.T) {
	// Internal: the server's bounds read the wall clock.
	now := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	b := newStartBounds(func() time.Time { return now })
	from := func(i int) authn.Client {
		return authn.Client{Address: strconv.Itoa(i), Network: "network"}
	}
	for i := range startsPerNetwork {
		require.NoError(t, b.take(from(1+i/startsPerClient)))
	}

	now = now.Add(startWindow / 2)
	for range startsPerClient {
		require.Error(t, b.take(from(99)))
	}
	now = now.Add(startWindow / 2)
	assert.NoError(t, b.take(from(99)))
}
