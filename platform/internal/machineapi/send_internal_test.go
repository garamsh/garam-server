package machineapi

import (
	"context"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

type oneAsker struct{ who grn.GRN }

func (o oneAsker) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	return []botrun.Asker{{Who: o.who.String(), Subject: o.who.String()}}, nil
}

type allBut struct {
	policydecision.Service
	refused grn.GRN
}

func (a allBut) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	return policydecision.Decision{Allowed: q.Subject != a.refused}, nil
}

func (a allBut) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	out := make([]policydecision.Decision, len(qs))
	for i, q := range qs {
		out[i].Allowed = q.Subject != a.refused
	}
	return out, nil
}

// A send of a run is decided for who asked in it too, whatever policy
// client the server is given.
func TestWithSendPolicy_AsksWhoAskedInTheRun(t *testing.T) {
	theBot, asker := grn.New("acme", "bot", "parcels"), grn.New(grn.RootOwner, "user", "bob")
	s := (&Server{}).WithSendPolicy(allBut{refused: asker}, nil, nil)
	ctx := asking.With(t.Context())
	require.NoError(t, asking.Resolver{Runs: oneAsker{asker}}.
		Enter(ctx, theBot, botrun.Standing{ID: "r", Kind: botrun.KindGiven}))

	d, err := s.decisions.Evaluate(ctx, policydecision.Question{Subject: theBot, Action: "iam:message.send", Resource: theBot})

	require.NoError(t, err)
	assert.False(t, d.Allowed)
}
