package presence_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/presence"
)

func TestParseDoing(t *testing.T) {
	page := "3f1c2a9e-8f0d-4d55-9d0e-6a1b7c2d4e5f"
	for _, status := range []string{"online", "away", "working", "offline"} {
		d, err := presence.ParseDoing(status, nil)
		require.NoError(t, err)
		assert.Equal(t, presence.Status(status), d.Status)
	}
	_, err := presence.ParseDoing("busy", nil)
	assert.ErrorIs(t, err, presence.ErrBotStatus)

	d, err := presence.ParseDoing("working", &page)
	require.NoError(t, err)
	assert.Equal(t, page, d.Page)
	_, err = presence.ParseDoing("online", &page)
	assert.ErrorIs(t, err, presence.ErrPage, "a page is in hand only at work")
	notAnID := "the page"
	_, err = presence.ParseDoing("working", &notAnID)
	assert.ErrorIs(t, err, presence.ErrPage)
}

// Where several runners say one of a participant the strongest holds,
// and a runner that is silent past TTL says nothing but offline
// (ADR-0395 decision 1).
func TestHolding(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	said := func(who string, status presence.Status, since, heard time.Duration) presence.Said {
		return presence.Said{Who: who, Since: now.Add(-since), Heard: now.Add(-heard), Doing: presence.Doing{Status: status}}
	}

	got := presence.Holding([]presence.Said{
		said("b", presence.Away, time.Hour, time.Second),
		said("b", presence.AtWork, time.Minute, 2*time.Second),
		said("a", presence.Online, time.Hour, presence.TTL+time.Minute),
		said("c", presence.Online, time.Hour, time.Second),
		said("c", presence.Online, time.Minute, time.Second),
		said("d", presence.Offline, time.Hour, time.Second),
		said("d", presence.Online, time.Hour, presence.TTL),
	}, now)

	require.Len(t, got, 4)
	a, b, c, d := got[0], got[1], got[2], got[3]
	assert.Equal(t, "a", a.Who)
	assert.Equal(t, presence.Offline, a.Status)
	assert.True(t, a.Since.Equal(now.Add(-time.Minute)), "offline since its word ended")
	assert.True(t, a.Until.IsZero())

	assert.Equal(t, presence.AtWork, b.Status)
	assert.True(t, b.Since.Equal(now.Add(-time.Minute)))
	assert.True(t, b.SeenAt.Equal(now.Add(-time.Second)), "seen when last heard by any")

	assert.True(t, c.Since.Equal(now.Add(-time.Hour)), "the same word holds since the first said it")
	assert.Equal(t, presence.Online, d.Status, "a word holds up to TTL and not past it")
}
