package webhook_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/webhook"
)

func TestParseID_ReadsTheOneFormAnAddressHas(t *testing.T) {
	id := webhook.NewID()
	got, ok := webhook.ParseID(id.Address())
	require.True(t, ok)
	assert.Equal(t, id, got)
	assert.Len(t, id.Address(), 32)
	assert.NotEqual(t, id, webhook.NewID())

	hex := strings.Repeat("ab", 16)
	_, ok = webhook.ParseID(hex)
	require.True(t, ok)
	for _, other := range []string{"", strings.ToUpper(hex), hex + "ab", hex[:30], hex[:30] + "zz", "abababab-abab-abab-abab-abababababab"} {
		_, ok := webhook.ParseID(other)
		assert.False(t, ok, other)
	}
}

func TestLimit_SaysWhenTheNextMayBeSent(t *testing.T) {
	const day = webhook.Day
	require.NoError(t, webhook.Limit(webhook.MaxWaiting-1, webhook.MaxInDay-1, time.Hour))
	for name, c := range map[string]struct {
		waiting, inDay int
		oldest, want   time.Duration
	}{
		"as many wait as may":        {webhook.MaxWaiting, 1, time.Hour, time.Minute},
		"the day is full":            {0, webhook.MaxInDay, time.Hour, day - time.Hour},
		"both, and the day is later": {webhook.MaxWaiting, webhook.MaxInDay, time.Hour, day - time.Hour},
		"the oldest leaves now":      {0, webhook.MaxInDay, day, time.Second},
	} {
		var full *webhook.Full
		require.ErrorAs(t, webhook.Limit(c.waiting, c.inDay, c.oldest), &full, name)
		assert.Equal(t, c.want, full.Retry, name)
	}
}
