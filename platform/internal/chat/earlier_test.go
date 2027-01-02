package chat_test

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/chat"
)

func TestSaidBefore_IsOldestFirstWithWhoAndWhen(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	got := chat.SaidBefore([]chat.Uttered{
		{Who: "bot", At: at.Add(time.Minute), Body: "second"},
		{Who: "ada", At: at, Body: "first"},
	}, false)
	assert.Equal(t, "[2027-01-02T03:04:05Z] ada\nfirst\n\n[2027-01-02T03:05:05Z] bot\nsecond", got.Text)
	assert.False(t, got.Truncated)
	assert.Equal(t, chat.Earlier{}, chat.SaidBefore(nil, false))
	assert.True(t, chat.SaidBefore(nil, true).Truncated)
}

func TestSaidBefore_KeepsTheNewestThatFit(t *testing.T) {
	long := strings.Repeat("a", chat.EarlierBytes/2)
	got := chat.SaidBefore([]chat.Uttered{
		{Who: "ada", Body: "newest " + long},
		{Who: "ada", Body: "older " + long},
	}, false)
	assert.True(t, got.Truncated)
	assert.Contains(t, got.Text, "newest")
	assert.NotContains(t, got.Text, "older")

	one := chat.SaidBefore([]chat.Uttered{{Who: "ada", Body: strings.Repeat("가", chat.EarlierBytes)}}, false)
	assert.True(t, one.Truncated)
	assert.LessOrEqual(t, len(one.Text), chat.EarlierBytes)
	assert.Greater(t, len(one.Text), chat.EarlierBytes-utf8.UTFMax)
	assert.True(t, utf8.ValidString(one.Text))
}
