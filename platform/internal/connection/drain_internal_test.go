// Internal test package: what counts the calls under way, and hand, are
// reached by no exported surface without a database and a service.
package connection

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDrain_WaitsForEveryCallUnderWayAndNoLonger(t *testing.T) {
	a := &Asks{}
	ctx := context.Background()
	require.NoError(t, a.Drain(ctx), "nothing under way")

	first, second := a.flying.begin(), a.flying.begin()
	drained := make(chan error, 1)
	go func() { drained <- a.Drain(ctx) }()
	first()
	select {
	case <-drained:
		t.Fatal("drained with a call under way")
	case <-time.After(50 * time.Millisecond):
	}
	second()
	require.NoError(t, <-drained)

	end := a.flying.begin()
	defer end()
	short, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	assert.ErrorIs(t, a.Drain(short), context.DeadlineExceeded)
}

// TestHand_SendsNothingWhereWhatWasAskedIsGone: the asks below hold no
// service, so a call handed to one would panic.
func TestHand_SendsNothingWhereWhatWasAskedIsGone(t *testing.T) {
	c := Call{State: CallHanding, Handovers: 1}
	assert.Equal(t, c, (&Asks{}).hand(context.Background(), c, c.work()))
}
