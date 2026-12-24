package seat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/seat"
)

// TestAfter_OnlyAnAcceptanceFillsASeat holds ADR-0393 decisions 2 and 3
// for every step from every state: a step the table does not have is
// refused, and one that is not listed here is none.
func TestAfter_OnlyAnAcceptanceFillsASeat(t *testing.T) {
	states := []seat.State{seat.Open, seat.Asked, seat.Applied, seat.Filled}
	want := map[seat.Step]struct{ from, to, provisional seat.State }{
		seat.Ask:                {seat.Open, seat.Asked, seat.Asked},
		seat.Apply:              {seat.Open, seat.Applied, seat.Applied},
		seat.Approve:            {seat.Applied, seat.Asked, seat.Asked},
		seat.DeclineApplication: {seat.Applied, seat.Open, seat.Gone},
		seat.Withdraw:           {seat.Applied, seat.Open, seat.Gone},
		seat.Accept:             {seat.Asked, seat.Filled, seat.Filled},
		seat.Decline:            {seat.Asked, seat.Open, seat.Gone},
		seat.TakeBack:           {seat.Asked, seat.Open, seat.Gone},
		seat.AnswerTerms:        {seat.Filled, seat.Filled, seat.Filled},
		seat.MovePC:             {seat.Filled, seat.Filled, seat.Filled},
		seat.Remove:             {seat.Filled, seat.Open, seat.Gone},
		seat.Step("fill"):       {},
	}
	for step, w := range want {
		for _, from := range states {
			t.Run(string(step)+" from "+string(from), func(t *testing.T) {
				to, err := seat.After(from, false, step)
				gone, errGone := seat.After(from, true, step)
				if from != w.from {
					assert.ErrorIs(t, err, seat.ErrState)
					assert.ErrorIs(t, errGone, seat.ErrState)
					assert.Equal(t, from, to, "a refused step changes nothing")
					return
				}
				assert.NoError(t, err)
				assert.NoError(t, errGone)
				assert.Equal(t, w.to, to)
				assert.Equal(t, w.provisional, gone)
				if to == seat.Filled {
					assert.True(t, step == seat.Accept || from == seat.Filled, "nothing but an acceptance fills a seat")
				}
			})
		}
	}
}
