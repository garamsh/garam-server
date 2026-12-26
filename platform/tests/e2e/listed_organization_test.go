package e2e_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListedOrganization_BothServersKeepTheAppsHosts holds that both
// serve processes read where the apps run (ADR-0431 decision 4): for a
// Listed organization `serve api` takes a service on an app's host and
// refuses one on another, and `serve machine` hands the taken one to
// the connector.
func TestListedOrganization_BothServersKeepTheAppsHosts(t *testing.T) {
	bin, env, c, tokenURL, slug := startFixtureStack(t,
		`GARAM_APP_DEPLOYMENTS={"codehub":{"server":"https://codehub.example.com","audience":"codehub",`+
			`"level":2,"scope":["codehub:repo.read"]}}`)
	code, minted := clusterFixture(t, bin, env, "mint-token")
	require.Equal(t, 0, code, "%v", minted)
	record := minted["cluster"].(string)
	keptRelease(t, envOf(t, env, "GARAM_FIXTURE_DATABASE_URL"), record)
	status, registered := c.register(minted["registrationToken"].(string))
	require.Equal(t, http.StatusCreated, status, "%v", registered)
	actor, err := c.exchange(record, tokenURL)
	require.NoError(t, err)

	session := envOf(t, env, "GARAM_FIXTURE_SESSION_TOKEN")
	api := consumerClient{t: t, base: envOf(t, env, "GARAM_FIXTURE_API_URL")}
	status, body := api.do(http.MethodPatch, "/v1/orgs/"+slug, session, `{"botInternet":"listed","botHosts":["a.example.com"]}`)
	require.Equal(t, http.StatusOK, status, body)

	declare := func(id, permissions string) (int, map[string]any) {
		return declareBot(t, bin, env, record, id, `"permissions":{`+permissions+`}`)
	}
	// A tool's server is the client's to name, so the host check is what
	// refuses one the organization does not list.
	code, refused := declare("e2e-tool", `"tools":[{"name":"hub","server":"https://other.example.net/mcp"}]`)
	assert.NotEqual(t, 0, code, "%v", refused)
	assert.Contains(t, refused["message"], "other.example.net")
	// A service's server is garam's, refused before the hosts are read.
	code, refused = declare("e2e-other", `"services":[{"name":"codehub","server":"https://other.example.net"}]`)
	assert.NotEqual(t, 0, code, "%v", refused)
	assert.Contains(t, refused["message"], "garam's")
	code, placed := declare("e2e-bot", `"services":[{"name":"codehub"}]`)
	require.Equal(t, 0, code, "%v", placed)

	status, page, _ := c.poll(actor, "", 0)
	require.Equal(t, http.StatusOK, status, "%v", page)
	handed, err := json.Marshal(page["changes"])
	require.NoError(t, err)
	assert.Contains(t, string(handed), `"internet":"Listed"`)
	assert.Contains(t, string(handed), "codehub.example.com")
}

// declareBot places a Bot named id on record through the fixture,
// with field added to its spec.
func declareBot(t *testing.T, bin string, env []string, record, id, field string) (int, map[string]any) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "declaration.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"cluster":"`+record+`","id":"`+id+`","object":{"apiVersion":"bot.garam.sh/v1alpha1",
		"kind":"Bot","metadata":{"namespace":"team-a","name":"`+id+`"},"spec":{"persona":{"role":"Reviewer"},
		"agent":{"harness":"claude-code","auth":"subscription"},`+field+`}}}`), 0o600))
	return clusterFixture(t, bin, env, "declare", file)
}
