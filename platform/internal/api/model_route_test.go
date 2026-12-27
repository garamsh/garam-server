package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	connection "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha1"
	"github.com/garamsh/garam/lib/grn"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
)

// reportsRoute keeps a report of instance whose cluster holds one model
// route, name, of provider allowing model, and a route to an API that is
// no model's, as its connector reports them (REP-15).
func reportsRoute(t *testing.T, f *fixture, instance grn.GRN, name, provider, model string) {
	t.Helper()
	f.reports.kept[instance.String()] = bot.KeptReport{Instance: instance, Report: &bot.Report{
		ObservedAt: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
		Connector: bot.ReportConnector{Version: "0.13.0", Mode: "apply", Namespaces: []string{},
			Definitions: &bot.ReportDefinitions{Release: bot.DeclarationsRelease}},
		Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{},
		Routes: []connection.Route{
			{Name: "github", Hosts: []string{"api.github.com"},
				Ready: connection.RouteReady{Status: connection.RouteReadyTrue, Reason: "Accepted"}},
			{Name: name, Hosts: []string{"api." + provider + ".com"},
				LLM:   &connection.RouteLLM{Provider: provider, AllowedModels: []string{model}},
				Ready: connection.RouteReady{Status: connection.RouteReadyFalse, Reason: "KeyMissing", Message: "no Secret"}},
		},
	}}
}

func botNaming(agent string) string {
	return `{"object":{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a","name":"reviewer"},` +
		`"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `}}}`
}

// A bot that reaches its model by a key names a model route the cluster
// it is placed on reported, for its harness and a model the route allows,
// and is not made where the cluster reported none (garam ADR-0341).
func TestDeclaration_ABotNamesAModelRouteItsClusterReported(t *testing.T) {
	f := newFixture(t)
	owner, _, instanceGRN, path := unreportedOrg(t, f)
	instance, err := grn.Parse(instanceGRN)
	require.NoError(t, err)

	rec := f.do(t, "POST", path, botNaming(`{"harness":"claude-code","model":"claude-sonnet-4-5"}`), owner)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	problem := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, problem.Reason)
	assert.Equal(t, bot.ReasonNoModelRoute, *problem.Reason, "no route reported, so none to name")

	reportsRoute(t, f, instance, "claude", "anthropic", "claude-sonnet-4-5")
	for agent, why := range map[string]string{
		`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["github"]}`: "a route that reaches no model",
		`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["absent"]}`: "a route the cluster did not report",
		`{"harness":"claude-code","model":"claude-opus-5-5","accounts":["claude"]}`:   "a model the route does not allow",
		`{"harness":"codex","model":"claude-sonnet-4-5","accounts":["claude"]}`:       "a route of another provider than its harness calls",
		`{"harness":"claude-code","accounts":["claude"]}`:                             "no model named",
	} {
		rec = f.do(t, "PUT", path+"/reviewer", botNaming(agent), owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", why, rec.Body.String())
	}
	rec = f.do(t, "PUT", path+"/reviewer",
		botNaming(`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["claude"]}`), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

// A bot of one organization never names a route of another's cluster:
// the routes it may name are those of the instance it is placed on.
func TestDeclaration_ABotCannotNameARouteOfAnotherOrganizationsCluster(t *testing.T) {
	f := newFixture(t)
	owner, _, instanceGRN, path := declaringOrg(t, f)
	instance, err := grn.Parse(instanceGRN)
	require.NoError(t, err)
	reportsRoute(t, f, instance, "own", "anthropic", "claude-sonnet-4-5")
	theirs := grn.New("other-org", "instance", "0000000000000001")
	reportsRoute(t, f, theirs, "claude", "anthropic", "claude-sonnet-4-5")

	rec := f.do(t, "PUT", path+"/reviewer",
		botNaming(`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["claude"]}`), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", path+"/reviewer",
		botNaming(`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["own"]}`), owner)
	assert.Equal(t, http.StatusCreated, rec.Code, "control: its own cluster's route: %s", rec.Body.String())
}

// The organization's model routes are those its instances' latest
// reports carry, with their state; a route that reaches no model is not
// one, and an instance whose registration was deleted takes its routes
// with it (garam ADR-0341).
func TestListModelRoutes_AnswersEachInstancesReportedModelRoutesUntilItsRegistrationGoes(t *testing.T) {
	f := newFixture(t)
	owner, slug, instanceGRN, path := unreportedOrg(t, f)
	instance, err := grn.Parse(instanceGRN)
	require.NoError(t, err)

	rec := f.do(t, "GET", "/orgs/"+slug+"/model-routes", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"routes":[],"defaultEngine":"claude-code"}`, rec.Body.String(), "no report, no route")

	reportsRoute(t, f, instance, "claude", "anthropic", "claude-sonnet-4-5")
	rec = f.do(t, "GET", "/orgs/"+slug+"/model-routes", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	routes := decodeBody[apigen.ModelRouteList](t, rec).Routes
	require.Len(t, routes, 1, "the model route alone")
	assert.Equal(t, "claude", routes[0].Name)
	assert.Equal(t, instanceGRN, routes[0].InstanceGrn)
	assert.Equal(t, apigen.RouteReadyStatusFalse, routes[0].Ready.Status)
	require.NotNil(t, routes[0].Ready.Reason)
	assert.Equal(t, "KeyMissing", *routes[0].Ready.Reason, "why it cannot be used, as the cluster said")

	rec = f.do(t, "GET", path[:len(path)-len("/declarations")]+"/report", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	report := decodeBody[apigen.InstanceReportView](t, rec).Report
	require.NotNil(t, report)
	require.NotNil(t, report.Routes)
	assert.Len(t, *report.Routes, 2, "the instance's report shows every route it reported")

	rec = f.do(t, "DELETE", path[:len(path)-len("/declarations")], "", owner)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", "/orgs/"+slug+"/model-routes", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"routes":[],"defaultEngine":"claude-code"}`, rec.Body.String(), "the deleted registration's routes are gone")
}
