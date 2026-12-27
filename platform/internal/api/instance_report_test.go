package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// TestInstanceReport_AnswersTheKeptReportAndTheLatestContact holds the
// browser's read of what an instance reported (ADR-0188): null for each
// where there is none, then what was kept, a cluster-owned object's
// spec and every status answered as the instance sent them, and a
// report naming no access to its cluster's TrustPolicy as none
// (REP-13).
func TestInstanceReport_AnswersTheKeptReportAndTheLatestContact(t *testing.T) {
	f := newFixture(t)
	owner, slug, instanceGRN, declarations := unreportedOrg(t, f)
	path := declarations[:len(declarations)-len("/declarations")] + "/report"
	delete(f.reports.kept, instanceGRN)

	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"instance":"`+instanceGRN+`","lastContactAt":null,"report":null}`, rec.Body.String())

	g, err := grn.Parse(instanceGRN)
	require.NoError(t, err)
	contact := time.Date(2026, 11, 24, 12, 0, 1, 0, time.UTC)
	f.apps.contact(g, contact)
	f.reports.kept[instanceGRN] = bot.KeptReport{Instance: g, Report: &bot.Report{
		ObservedAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
		Connector:  bot.ReportConnector{Version: "0.1.0", Mode: "apply", Namespaces: []string{"team-a"}},
		Declarations: []bot.DeclarationOutcome{
			{ID: "decl-a", Generation: 2, Outcome: "conflict", Message: "<b>held</b>"},
		},
		Objects: []bot.ReportedObject{{APIVersion: "bot.garam.sh/v1alpha1", Kind: "Bot", Namespace: "team-a",
			Name: "mira", UID: "u2", Owner: bot.OwnerCluster, Generation: 3,
			Spec: json.RawMessage(`{"persona":{"role":"Lead"}}`), Status: json.RawMessage(`{"phase":"Ready"}`)}},
	}}
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"instance":"`+instanceGRN+`","lastContactAt":"2026-11-24T12:00:01Z","report":{
		"observedAt":"2026-11-24T12:00:00Z",
		"connector":{"version":"0.1.0","mode":"apply","namespaces":["team-a"],"trustPolicyAccess":"none"},
		"declarations":[{"id":"decl-a","generation":2,"outcome":"conflict","message":"<b>held</b>"}],
		"objects":[{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","namespace":"team-a","name":"mira","uid":"u2",
			"owner":"cluster","generation":3,"spec":{"persona":{"role":"Lead"}},"status":{"phase":"Ready"}}]}}`,
		rec.Body.String())

	f.reports.kept[instanceGRN] = bot.KeptReport{Instance: g, Report: &bot.Report{
		ObservedAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
		Connector: bot.ReportConnector{Version: "0.2.0", Mode: "apply", Namespaces: []string{},
			Definitions:       &bot.ReportDefinitions{Release: "0.15.0"},
			TrustPolicyAccess: bot.TrustPolicyAccessRead,
			TrustPolicy:       json.RawMessage(`{"requireSignature":true,"notation":{"identities":["*"]}}`)},
		Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{},
	}}
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"instance":"`+instanceGRN+`","lastContactAt":"2026-11-24T12:00:01Z","report":{
		"observedAt":"2026-11-24T12:00:00Z",
		"connector":{"version":"0.2.0","mode":"apply","namespaces":[],"definitions":{"release":"0.15.0"},"trustPolicyAccess":"read",
			"trustPolicy":{"requireSignature":true,"notation":{"identities":["*"]}}},
		"declarations":[],"objects":[]}}`, rec.Body.String(), "REP-12 and REP-13: the release, the access and the cluster's policy")

	f.reports.kept[instanceGRN] = bot.KeptReport{Instance: g, Report: &bot.Report{
		ObservedAt:   time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
		Connector:    bot.ReportConnector{Version: "0.3.0", Mode: "apply", Namespaces: []string{}, Hub: true},
		Declarations: []bot.DeclarationOutcome{}, Objects: []bot.ReportedObject{},
	}}
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"instance":"`+instanceGRN+`","lastContactAt":"2026-11-24T12:00:01Z","report":{
		"observedAt":"2026-11-24T12:00:00Z",
		"connector":{"version":"0.3.0","mode":"apply","namespaces":[],"trustPolicyAccess":"none","hub":true},
		"declarations":[],"objects":[]}}`, rec.Body.String(), "REP-17: the connector serves every bot the garam tools")

	rec = f.do(t, "GET", connectorPath(slug)+"/instances/0000000000000000/report", "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a record the organization does not hold")
}
