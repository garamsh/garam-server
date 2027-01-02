package api_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/grn"
)

// answeredCalls holds one call that a service answered: the one the run
// that asks made.
type answeredCalls struct {
	connection.CallStore
	run uuid.UUID
	bot grn.GRN
}

func (s *answeredCalls) Run(_ context.Context, _, bot grn.GRN, run uuid.UUID, _ bool) (connection.CallRun, error) {
	s.run, s.bot = run, bot
	return connection.CallRun{ID: run}, nil
}

func (s *answeredCalls) call(org, bot grn.GRN) connection.Call {
	return connection.Call{ID: uuid.New(), Org: org, Bot: bot, Connection: "drive", Provider: "drive", Tool: "search",
		Run: s.run, State: connection.CallDid, Revision: 1, Result: connection.Result{Answer: "their words"},
		Contents: &connection.Contents{Arguments: `{}`}}
}

func (s *answeredCalls) ByRequest(_ context.Context, org, bot grn.GRN, _ uuid.UUID) (connection.Call, bool, error) {
	return s.call(org, bot), true, nil
}

func (s *answeredCalls) Get(_ context.Context, org grn.GRN, _ uuid.UUID) (connection.Call, error) {
	return s.call(org, s.bot), nil
}

type noRules struct{ connection.Rules }

func callsOver(store connection.CallStore, marker connection.Marker) *connection.Calls {
	return connection.NewCalls(connection.NewAsks(connection.NewService(nil, connection.Config{}), store, noRules{}), marker)
}
