package givenwork_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// questions keeps what the policy service was asked.
type questions struct {
	policydecision.Service
	asked []policydecision.Question
}

func (q *questions) Evaluate(_ context.Context, one policydecision.Question) (policydecision.Decision, error) {
	q.asked = append(q.asked, one)
	return policydecision.Decision{}, nil
}

// What garam asks again by itself is no attempt of the person's.
func TestMayStill_AsksAsAProbe(t *testing.T) {
	q := &questions{}
	ada, bot := grn.New("acme", "user", "ada"), grn.New("acme", "bot", "triage")
	for _, may := range []givenwork.May{givenwork.MayStill(q), givenwork.MayGive(q)} {
		_, err := may(t.Context(), ada, bot)
		require.NoError(t, err)
	}
	assert.True(t, q.asked[0].Probe)
	assert.False(t, q.asked[1].Probe, "the control: an attempt at a hand-out")
}
