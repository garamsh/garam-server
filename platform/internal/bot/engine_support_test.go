package bot_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

const reportHead = `{"observedAt":"2027-01-02T00:00:00Z","connector":{"version":"0.22.0","mode":"apply",` +
	`"namespaces":[]},"declarations":[],"objects":[]`

// A report's engines are kept as they came, an engine that runs no route
// apart from one that names none, and a malformed one refuses the report
// (REP-18).
func TestParseReport_KeepsEnginesAndRefusesMalformedOnes(t *testing.T) {
	r, err := bot.ParseReport([]byte(reportHead + `,"engines":[{"name":"claude-code","skills":true},` +
		`{"name":"adam","skills":false,"routes":[]}]}`))
	require.NoError(t, err)
	kept, err := json.Marshal(r)
	require.NoError(t, err)
	var read bot.Report
	require.NoError(t, json.Unmarshal(kept, &read))
	assert.Equal(t, []connection.Engine{
		{Name: "claude-code", Skills: true},
		{Name: "adam", Routes: []connection.EngineRoute{}},
	}, read.Engines)

	without, err := bot.ParseReport([]byte(reportHead + `}`))
	require.NoError(t, err)
	assert.Nil(t, without.Engines)

	_, err = bot.ParseReport([]byte(reportHead + `,"engines":[{"name":"adam","skills":false},{"name":"adam","skills":true}]}`))
	assert.Error(t, err, "an engine named twice")
}

// Each engine runs of a route what its entry says, and the server's
// default engine is answered for even where the report does not list it
// (garam ADR-0526).
func TestRouteEngines(t *testing.T) {
	route := connection.Route{Name: "claude", LLM: &connection.RouteLLM{
		Provider: "anthropic", AllowedModels: []string{"a", "b"},
	}}
	report := &bot.Report{Engines: []connection.Engine{
		{Name: "claude-code", Skills: true},
		{Name: "some", Routes: []connection.EngineRoute{{Name: "claude", Models: []string{"b", "not-allowed"}}}},
		{Name: "elsewhere", Routes: []connection.EngineRoute{{Name: "other", Models: []string{"a"}}}},
		{Name: "none", Routes: []connection.EngineRoute{}},
	}}

	assert.Equal(t, []bot.RouteEngine{
		{Name: "claude-code", Models: []string{"a", "b"}},
		{Name: "some", Models: []string{"b"}},
		{Name: "elsewhere", Models: []string{}, Reason: bot.ReasonRouteNotServed},
		{Name: "none", Models: []string{}, Reason: bot.ReasonRouteNotServed},
		{Name: "adam", Models: []string{}, Reason: bot.ReasonEngineNotOnCluster},
	}, bot.RouteEngines(report, "adam", route))
	assert.Len(t, bot.RouteEngines(report, "claude-code", route), 4, "a listed default is not said twice")

	unsaid := []bot.RouteEngine{{Name: "adam", Models: []string{}, Reason: bot.ReasonEngineNotKnown}}
	assert.Equal(t, unsaid, bot.RouteEngines(&bot.Report{}, "adam", route))
	assert.Equal(t, unsaid, bot.RouteEngines(nil, "adam", route))
}

// A declared bot takes skills as its engine's entry says, and is not
// known to where no report says which engines run (garam ADR-0526).
func TestSkillSupportOf(t *testing.T) {
	report := &bot.Report{Engines: []connection.Engine{
		{Name: "claude-code", Skills: true}, {Name: "adam"},
	}}
	object := func(agent string) json.RawMessage {
		return json.RawMessage(`{"kind":"Bot","spec":{"agent":` + agent + `}}`)
	}
	tests := []struct {
		name   string
		agent  string
		report *bot.Report
		want   bot.SkillSupport
	}{
		{"the entry takes skills", `{"harness":"claude-code"}`, report, bot.SkillSupport{State: bot.SkillsAvailable}},
		{"no engine named is claude-code", `{}`, report, bot.SkillSupport{State: bot.SkillsAvailable}},
		{"the entry takes none", `{"harness":"adam"}`, report,
			bot.SkillSupport{State: bot.SkillsUnavailable, Reason: bot.ReasonEngineTakesNone}},
		{"the engine is not listed", `{"harness":"codex"}`, report,
			bot.SkillSupport{State: bot.SkillsUnavailable, Reason: bot.ReasonEngineNotOnCluster}},
		{"a report without engines", `{"harness":"adam"}`, &bot.Report{}, bot.SkillSupport{State: bot.SkillsUnknown}},
		{"no report", `{"harness":"adam"}`, nil, bot.SkillSupport{State: bot.SkillsUnknown}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := bot.SkillSupportOf(object(tt.agent), tt.report)
			require.True(t, ok)
			assert.Equal(t, tt.want, got)
		})
	}
	_, ok := bot.SkillSupportOf(json.RawMessage(`{"kind":"Workspace"}`), report)
	assert.False(t, ok, "only a Bot is asked about")
}
