package chat_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam/lib/grn"
)

// noTurns is a bot's chat with no turn in it, keeping when it was read.
type noTurns struct {
	chat.Turns
	arrivals *bot.Wakes
	read     []time.Time
	// reading runs while the turns are read, before they are answered.
	reading func(reads int)
}

func (n *noTurns) Arrivals(of grn.GRN) (<-chan struct{}, func())       { return n.arrivals.Subscribe(of) }
func (n *noTurns) EndSpentTurns(context.Context, grn.GRN) error        { return nil }
func (n *noTurns) ReleaseTurns(context.Context, grn.GRN, string) error { return nil }

func (n *noTurns) ClaimTurn(context.Context, grn.GRN, string) (chat.Turn, error) {
	n.read = append(n.read, time.Now())
	if n.reading != nil {
		n.reading(len(n.read))
	}
	return chat.Turn{}, chat.ErrNoTurn
}

// polled has of poll n to the end of its wait, and answers how long after
// the poll began each read was.
func polled(t *testing.T, n *noTurns, of grn.GRN, interval time.Duration) []time.Duration {
	t.Helper()
	began := time.Now()
	_, err := chat.PollTurn(t.Context(), n, of, "key", "", chat.TurnWait, interval, nil)
	require.ErrorIs(t, err, chat.ErrNoTurn)
	assert.Equal(t, chat.TurnWait, time.Since(began), "the poll holds its whole wait and no longer")
	after := make([]time.Duration, len(n.read))
	for i, at := range n.read {
		after[i] = at.Sub(began)
	}
	return after
}

// TestPollTurn_ReadsOnAnArrivalAndSeldomOtherwise holds a poll of a bot
// nobody writes to, one whose turn is written while it waits, and one
// whose turn is written while its first read, which did not see it, is
// under way.
func TestPollTurn_ReadsOnAnArrivalAndSeldomOtherwise(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		of, another := grn.New("acme", "bot", "helper"), grn.New("acme", "bot", "another")

		after := polled(t, &noTurns{arrivals: bot.NewWakes()}, of, chat.TurnPollInterval)
		assert.LessOrEqual(t, len(after), 9)
		for i := 1; i < len(after); i++ {
			assert.LessOrEqual(t, after[i]-after[i-1], chat.TurnPollInterval)
		}

		arrivals := bot.NewWakes()
		time.AfterFunc(700*time.Millisecond, func() { arrivals.Wake(another) })
		time.AfterFunc(time.Second, func() { arrivals.Wake(of) })
		after = polled(t, &noTurns{arrivals: arrivals}, of, time.Hour)
		assert.Equal(t, []time.Duration{0, time.Second, chat.TurnWait}, after)

		after = polled(t, &noTurns{arrivals: arrivals, reading: func(reads int) {
			if reads == 1 {
				arrivals.Wake(of)
			}
		}}, of, time.Hour)
		assert.Equal(t, []time.Duration{0, 0, chat.TurnWait}, after)
	})
}
