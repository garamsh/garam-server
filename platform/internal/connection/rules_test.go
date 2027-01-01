package connection_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// questions keeps what it was asked and allows it all.
type questions struct{ asked []policydecision.Question }

func (q *questions) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	q.asked = append(q.asked, qs...)
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

// TestPolicyRules_AProbeIsAskedAsOne holds that what a screen shows is
// recorded as no refusal.
func TestPolicyRules_AProbeIsAskedAsOne(t *testing.T) {
	var policy questions
	rules := connection.PolicyRules{Policy: &policy}
	bot := grn.New("acme", "bot", "b1")

	_, err := rules.Each(policydecision.AsProbe(context.Background()), bot, grn.GRN{}, []string{"drive"})
	require.NoError(t, err)
	_, err = rules.Allowed(context.Background(), bot, grn.GRN{}, []string{"drive"})
	require.NoError(t, err)

	require.Len(t, policy.asked, 2)
	assert.True(t, policy.asked[0].Probe)
	assert.False(t, policy.asked[1].Probe)
}
