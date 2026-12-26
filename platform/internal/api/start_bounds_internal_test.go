package api

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/operator"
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

// The server's count is of every start a full table refused.
func TestServer_CountsTheStartsAFullTableRefused(t *testing.T) {
	// Internal: filling a table through the routes takes ten thousand
	// requests each.
	s := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, Config{})
	for i := range operator.TrackedClients {
		require.NoError(t, s.deviceStarts.take(authn.Client{Address: strconv.Itoa(i)}))
	}
	assert.Zero(t, s.StartsRefusedFull())
	require.Error(t, s.deviceStarts.take(authn.Client{Address: "one more"}))
	assert.Equal(t, uint64(1), s.StartsRefusedFull())
}
