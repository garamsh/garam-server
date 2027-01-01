package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
)

// ownClusterOrg is an organization whose owner holds the organization's
// own installation of garam-bot-connector and one instance of it, and
// every action the routes on the instance ask, and the instance's path.
func ownClusterOrg(t *testing.T, f *fixture) (owner *http.Cookie, slug, instancePath string) {
	t.Helper()
	owner = f.sessionCookieFor(t, "owner-sub", "Owner")
	slug = createOrg(t, f, owner, "acme")
	f.permit(
		permission{userGRNOf("owner-sub"), org.ActionAppRead},
		permission{userGRNOf("owner-sub"), org.ActionInstallationCreate},
		permission{userGRNOf("owner-sub"), org.ActionInstallationRead},
		permission{userGRNOf("owner-sub"), org.ActionInstallationUpdate},
		permission{userGRNOf("owner-sub"), org.ActionInstanceRegister},
		permission{userGRNOf("owner-sub"), org.ActionInstanceRead},
		permission{userGRNOf("owner-sub"), org.ActionInstanceUpdate},
		permission{userGRNOf("owner-sub"), org.ActionInstanceReissue},
		permission{userGRNOf("owner-sub"), org.ActionInstanceDelete},
		permission{userGRNOf("owner-sub"), org.ActionBotPlace},
		permission{userGRNOf("owner-sub"), org.ActionPolicyCreate},
		permission{userGRNOf("owner-sub"), org.ActionBotRead},
		permission{userGRNOf("owner-sub"), org.ActionOrgRead},
		permission{userGRNOf("owner-sub"), org.ActionPluginManage},
		hosting(slug),
	)
	installConnector(t, f, slug, owner)
	rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	keepUpToDate(t, f, created.Instance.Grn)
	return owner, slug, connectorPath(slug) + "/instances/" + created.Instance.Grn[strings.LastIndex(created.Instance.Grn, "/")+1:]
}

// TestOwnClusterInstance_ANewBotReachesItsModelByARouteItsClusterReported
// holds garam-bot ADR 0097 decision 4 at the declaration route: an
// organization's new bot that names no auth is declared with
// `auth: apiKey`, and where the cluster reported no model route the bot
// is not made, answered 409 `no_model_route` so a
// screen can say to register a route and its key first. A subscription
// named is refused 400 `cluster_subscription`.
func TestOwnClusterInstance_ANewBotReachesItsModelByARouteItsClusterReported(t *testing.T) {
	f := newFixture(t)
	owner, slug, path := ownClusterOrg(t, f)
	instance, err := app.InstanceGRN(orgGRNOf(slug), path[strings.LastIndex(path, "/")+1:])
	require.NoError(t, err)
	botWith := func(name, agent string) string {
		return `{"object":{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"team-a",` +
			`"name":"` + name + `"},"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `}}}`
	}

	rec := f.do(t, "POST", path+"/declarations", botWith("reviewer", `{"harness":"claude-code","model":"claude-sonnet-4-5"}`), owner)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	problem := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, problem.Reason)
	assert.Equal(t, bot.ReasonNoModelRoute, *problem.Reason)
	assert.Contains(t, *problem.Detail, "register a model route and its key on the cluster first")
	rec = f.do(t, "GET", path+"/declarations", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "no bot is made with nothing to reach its model")

	reportsRoute(t, f, instance, "claude", "anthropic", "claude-sonnet-4-5")
	rec = f.do(t, "PUT", path+"/declarations/reviewer",
		botWith("reviewer", `{"harness":"claude-code","model":"claude-sonnet-4-5","accounts":["claude"]}`), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var made struct {
		Spec struct {
			Agent struct {
				Auth string `json:"auth"`
			} `json:"agent"`
		} `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(decodeBody[apigen.Declaration](t, rec).Object, &made))
	assert.Equal(t, "apiKey", made.Spec.Agent.Auth, "the new organization bot's declaration carries auth: apiKey")

	rec = f.do(t, "PUT", path+"/declarations/signed-in",
		botWith("signed-in", `{"harness":"claude-code","auth":"subscription"}`), owner)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	problem = decodeBody[apigen.Error](t, rec)
	require.NotNil(t, problem.Reason)
	assert.Equal(t, bot.ReasonClusterSubscription, *problem.Reason)
}
