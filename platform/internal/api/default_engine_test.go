package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
)

// declaredEngine is the engine of the only declaration path lists.
func declaredEngine(t *testing.T, f *fixture, path string, owner *http.Cookie) string {
	t.Helper()
	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	listed := decodeBody[apigen.DeclarationList](t, rec).Declarations
	require.Len(t, listed, 1)
	var object struct {
		Spec struct {
			Agent struct {
				Harness string `json:"harness"`
			} `json:"agent"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(listed[0].Object, &object))
	return object.Spec.Agent.Harness
}

// A new bot that names no engine is made with the server's, which is
// answered beside the model routes; the next generation of a bot that
// exists is given none, and one that names another keeps it
// (garam-server ADR-0437).
func TestDeclaration_ANewBotThatNamesNoEngineIsMadeWithTheServers(t *testing.T) {
	f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		DefaultEngine: "another-engine"})
	owner, slug, instanceGRN, path := declaringOrg(t, f)
	instance, err := grn.Parse(instanceGRN)
	require.NoError(t, err)
	reportsRoute(t, f, instance, "claude", "anthropic", "claude-sonnet-4-5")

	rec := f.do(t, "GET", "/orgs/"+slug+"/model-routes", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	answered := decodeBody[apigen.ModelRouteList](t, rec).DefaultEngine
	require.NotNil(t, answered)
	assert.Equal(t, "another-engine", *answered)

	agent := `{"model":"claude-sonnet-4-5","accounts":["claude"]}`
	rec = f.do(t, "PUT", path+"/reviewer", botNaming(agent), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, "another-engine", declaredEngine(t, f, path, owner))

	rec = f.do(t, "PUT", path+"/reviewer", botNaming(agent), owner)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "an existing bot is given no engine: %s", rec.Body.String())
	assert.Equal(t, "another-engine", declaredEngine(t, f, path, owner))

	rec = f.do(t, "PUT", path+"/reviewer",
		botNaming(`{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["claude"]}`), owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "claude-code", declaredEngine(t, f, path, owner))
}
