package bot_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"
)

// routed is report carrying a route to an API that is no model's and a
// model route, as REP-15 has a connector name them.
var routed = strings.Replace(report, `"declarations":`, `"routes":[
	{"name":"github","hosts":["api.github.com"],"ready":{"status":"True"}},
	{"name":"claude","hosts":["api.anthropic.com"],"llm":{"provider":"anthropic","allowedModels":["claude-sonnet-4-5"]},
	 "ready":{"status":"False","reason":"KeyMissing"}}],
	"declarations":`, 1)

func TestParseReport_KeepsTheRoutesREP15NamesAndRefusesAMalformedOne(t *testing.T) {
	r, err := bot.ParseReport([]byte(routed))
	require.NoError(t, err)
	require.Len(t, r.Routes, 2)
	models := bot.ModelRoutes(&r)
	require.Len(t, models, 1, "a route that reaches no model is not a model route")
	assert.Equal(t, "claude", models[0].Name)
	assert.Equal(t, connection.RouteReadyFalse, models[0].Ready.Status)

	for _, tc := range []struct{ name, from, to string }{
		{"a route with no name", `"name":"github"`, `"name":""`},
		{"two routes of one name", `"name":"github"`, `"name":"claude"`},
		{"an unknown ready status", `"status":"True"`, `"status":"Maybe"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := bot.ParseReport([]byte(strings.Replace(routed, tc.from, tc.to, 1)))
			assert.Error(t, err)
		})
	}
}

// aBotReaching is a Bot that reaches its model as agent says.
func aBotReaching(agent string) []byte {
	return []byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},` +
		`"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `}}`)
}

func TestCheckBotRoutes_ABotByAKeyNamesARouteItsPlaceReportedForItsHarnessAndModel(t *testing.T) {
	r, err := bot.ParseReport([]byte(routed))
	require.NoError(t, err)
	none, err := bot.ParseReport([]byte(report))
	require.NoError(t, err)

	for _, tc := range []struct {
		name, agent string
		report      *bot.Report
		creating    bool
		want        error
	}{
		{"a route the place reported", `{"harness":"claude-code","auth":"apiKey","model":"claude-sonnet-4-5","accounts":["claude"]}`, &r, true, nil},
		{"none named where one serves its harness", `{"harness":"claude-code","auth":"apiKey"}`, &r, true, nil},
		{"none named where none serves its harness", `{"harness":"codex","auth":"apiKey"}`, &r, true, bot.ErrNoModelRoute},
		{"none named where nothing was reported", `{"harness":"claude-code","auth":"apiKey"}`, nil, true, bot.ErrNoModelRoute},
		{"none named on a report with no route", `{"harness":"claude-code","auth":"apiKey"}`, &none, true, bot.ErrNoModelRoute},
		{"none named, written again", `{"harness":"claude-code","auth":"apiKey"}`, nil, false, nil},
		{"a route not reported", `{"harness":"claude-code","auth":"apiKey","model":"claude-sonnet-4-5","accounts":["absent"]}`, &r, true, bot.ErrBotRoute},
		{"a route to no model", `{"harness":"claude-code","auth":"apiKey","model":"claude-sonnet-4-5","accounts":["github"]}`, &r, true, bot.ErrBotRoute},
		{"another provider's route", `{"harness":"codex","auth":"apiKey","model":"claude-sonnet-4-5","accounts":["claude"]}`, &r, true, bot.ErrBotRoute},
		{"no model named", `{"harness":"claude-code","auth":"apiKey","accounts":["claude"]}`, &r, true, bot.ErrBotRoute},
		{"a model not allowed", `{"harness":"claude-code","auth":"apiKey","model":"claude-opus-5-5","accounts":["claude"]}`, &r, true, bot.ErrBotRoute},
		{"a worker model not allowed", `{"harness":"claude-code","auth":"apiKey","model":"claude-sonnet-4-5","workerModel":"claude-haiku-5-5","accounts":["claude"]}`, &r, true, bot.ErrBotRoute},
		{"a subscription", `{"harness":"claude-code","auth":"subscription","accounts":["absent"]}`, nil, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := bot.CheckBotRoutes(reporter, tc.report, aBotReaching(tc.agent), tc.creating)
			if tc.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, tc.want)
		})
	}

	person := grn.New("user-alice", app.InstanceType, "5f60710a1b2c3d4e")
	assert.NoError(t, bot.CheckBotRoutes(person, nil, aBotReaching(`{"harness":"claude-code","auth":"apiKey"}`), true),
		"a person's bot runs on its owner's PC, not on a route")
}
