package message_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/grn"
)

// empty is a queue that holds nothing and keeps when it was read.
type empty struct {
	queue
	read []time.Time
	// reading runs while the queue is read, before it answers.
	reading func(reads int)
}

func (e *empty) ClaimHeld(context.Context, grn.GRN, string, time.Duration, int, func(*message.Claim) error) (*message.Claim, error) {
	e.read = append(e.read, time.Now())
	if e.reading != nil {
		e.reading(len(e.read))
	}
	return nil, message.ErrNoMessageReady
}

// polled has a bot poll e to the end of its wait, and answers how long
// after the poll began each read was.
func polled(t *testing.T, e *empty, cfg message.Config) []time.Duration {
	t.Helper()
	s, err := message.NewService(e, cfg)
	require.NoError(t, err)
	began := time.Now()
	_, _, err = s.Poll(t.Context(), recipientGRN(), recipientGRN(), "key", nil, nil)
	require.ErrorIs(t, err, message.ErrNoMessageReady)
	assert.Equal(t, message.DefaultWait, time.Since(began), "the poll holds its whole wait and no longer")
	after := make([]time.Duration, len(e.read))
	for i, at := range e.read {
		after[i] = at.Sub(began)
	}
	return after
}

// TestService_AnIdlePollReadsSeldom holds a poll with nothing to do: it
// reads no less often than the interval, so what nobody announced is
// found within it, and no two polls read at the same instants.
func TestService_AnIdlePollReadsSeldom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		one, other := polled(t, &empty{}, message.Config{}), polled(t, &empty{}, message.Config{})
		for _, after := range [][]time.Duration{one, other} {
			assert.LessOrEqual(t, len(after), 9)
			for i := 1; i < len(after); i++ {
				assert.LessOrEqual(t, after[i]-after[i-1], message.DefaultPollInterval)
			}
			assert.Equal(t, message.DefaultWait, after[len(after)-1], "it reads once more as its wait ends")
		}
		assert.NotEqual(t, one, other)
	})
}

// TestService_AWakeHasAPollReadAtOnce wakes the recipient, and another
// bot, whose wake is none of the poll's.
func TestService_AWakeHasAPollReadAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wakes := bot.NewWakes()
		time.AfterFunc(700*time.Millisecond, func() { wakes.Wake(grn.New("acme", "bot", "another")) })
		time.AfterFunc(time.Second, func() { wakes.Wake(recipientGRN()) })
		time.AfterFunc(1500*time.Millisecond, wakes.WakeAll)
		after := polled(t, &empty{}, message.Config{Wakes: wakes, PollInterval: time.Hour})
		assert.Equal(t, []time.Duration{0, time.Second, 1500 * time.Millisecond, message.DefaultWait}, after)
	})
}

// TestService_AMessageStoredAsThePollReadsIsNotMissed wakes the
// recipient while the first read, which did not see the message, is
// under way.
func TestService_AMessageStoredAsThePollReadsIsNotMissed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wakes := bot.NewWakes()
		e := &empty{reading: func(reads int) {
			if reads == 1 {
				wakes.Wake(recipientGRN())
			}
		}}
		after := polled(t, e, message.Config{Wakes: wakes, PollInterval: time.Hour})
		assert.Equal(t, []time.Duration{0, 0, message.DefaultWait}, after)
	})
}
