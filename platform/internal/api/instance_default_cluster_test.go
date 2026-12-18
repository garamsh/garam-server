package api_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/garamsh/mvmd/lib/machineapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/modelkey"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// newDefaultClusterFixture is newFixture with the default cluster on,
// as a deployment that set GARAM_DEFAULT_CLUSTER runs it.
func newDefaultClusterFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL, DefaultCluster: true})
}

// defaultClusterOrg is an organization written with its default-cluster
// installation and instance, as the organization's creation writes them
// (ADR-0246, #2711), and the instance's path. Its owner may do every
// instance action, so the refusals below are the cluster's and not the
// policy's.
func defaultClusterOrg(t *testing.T, f *fixture) (owner *http.Cookie, slug, instancePath string) {
	t.Helper()
	owner = f.sessionCookieFor(t, "owner-sub", "Owner")
	slug = createOrg(t, f, owner, "acme")
	cluster := connectorApp()
	cluster.GRN = grn.New(grn.RootOwner, app.AppType, app.DefaultClusterSlug)
	cluster.Slug = app.DefaultClusterSlug
	cluster.Name = "garam default cluster"
	cluster.AutomaticInstall = true
	cluster.Instances = app.InstancesOne
	f.apps.addApp(cluster)
	installation := grn.New(slug, app.InstallationType, app.DefaultClusterSlug)
	_, err := f.apps.CreateInstallation(testCtx(t), &app.Installation{
		GRN: installation, Organization: orgGRNOf(slug), App: cluster.GRN, CreatedBy: userGRNOf("owner-sub")})
	require.NoError(t, err)
	instance, err := app.NewInstance(&app.Installation{GRN: installation, Organization: orgGRNOf(slug)},
		userGRNOf("owner-sub"), app.DetailsPatch{})
	require.NoError(t, err)
	_, err = f.apps.CreateInstance(testCtx(t), instance)
	require.NoError(t, err)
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
		permission{installation, bot.ActionHost},
		permission{userGRNOf("owner-sub"), org.ActionBotRead},
		permission{userGRNOf("owner-sub"), org.ActionOrgRead},
		permission{userGRNOf("owner-sub"), org.ActionOrgUpdate},
		hosting(slug),
	)
	return owner, slug, "/orgs/" + slug + "/installations/" + app.DefaultClusterSlug +
		"/instances/" + instance.GRN.Identifier
}

// TestDefaultClusterInstance_IsSeenAndHoldsDeclarationsAndNothingElseChanges
// holds ADR-0246 decision 2: the organization lists its default
// cluster, places and tombstones a declaration on it, and gets 403 on
// update, delete, re-register, key revoke and the installation's hosting
// withdrawal, each leaving the instance as it was.
func TestDefaultClusterInstance_IsSeenAndHoldsDeclarationsAndNothingElseChanges(t *testing.T) {
	f := newDefaultClusterFixture(t)
	owner, slug, path := defaultClusterOrg(t, f)

	rec := f.do(t, "GET", "/orgs/"+slug+"/installations/"+app.DefaultClusterSlug+"/instances", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	listed := decodeBody[[]apigen.Instance](t, rec)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].DefaultCluster)
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, decodeBody[apigen.Instance](t, rec).DefaultCluster)

	rec = f.do(t, "POST", path+"/declarations", `{"object":`+declaredBotIn("org-"+slug, "reviewer")+`}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	id := decodeBody[apigen.Declaration](t, rec).Id
	rec = f.do(t, "DELETE", path+"/declarations/"+id, "", owner)
	assert.Equal(t, http.StatusNoContent, rec.Code, "a declaration is tombstoned")

	rec = f.do(t, "PATCH", path, `{"name":"renamed"}`, owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "update: "+rec.Body.String())
	rec = f.do(t, "POST", path+"/registration-token", "", owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "re-register: "+rec.Body.String())
	instanceGRN := "grn:" + slug + "/iam/instance/" + path[strings.LastIndex(path, "/")+1:]
	f.instanceKeys.place(instanceGRN, app.Key{KID: "held", State: app.KeyStateActive})
	rec = f.do(t, "DELETE", path+"/keys/held", "", owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "key revoke: "+rec.Body.String())
	rec = f.do(t, "GET", path+"/keys", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	keys := decodeBody[apigen.InstanceKeyList](t, rec).Keys
	require.Len(t, keys, 1)
	assert.Equal(t, apigen.InstanceKeyState(app.KeyStateActive), keys[0].State, "the key stands")
	rec = f.do(t, "POST", "/orgs/"+slug+"/installations/"+app.DefaultClusterSlug+"/instances", `{}`, owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "register another: "+rec.Body.String())
	rec = f.do(t, "DELETE", path, "", owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "delete: "+rec.Body.String())
	rec = f.do(t, "DELETE", "/orgs/"+slug+"/installations/"+app.DefaultClusterSlug+"/bot-hosting", "", owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "withdrawing hosting: "+rec.Body.String())
	assert.Empty(t, f.botTokens.revoked, "no token was revoked")

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, "the instance stands")
	assert.NotEqual(t, "renamed", decodeBody[apigen.Instance](t, rec).Name)
}

// TestDefaultClusterInstance_AnOwnConnectorInstanceChangesAsBefore is
// the control: the instance of the organization's own installation of
// garam-bot-connector answers `defaultCluster: false` and is updated,
// re-registered and deleted.
func TestDefaultClusterInstance_AnOwnConnectorInstanceChangesAsBefore(t *testing.T) {
	f := newDefaultClusterFixture(t)
	owner, slug, _ := defaultClusterOrg(t, f)
	installConnector(t, f, slug, owner)
	rec := f.do(t, "POST", connectorPath(slug)+"/instances", `{}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	assert.False(t, created.Instance.DefaultCluster)
	path := connectorPath(slug) + "/instances/" + created.Instance.Grn[len(created.Instance.Grn)-16:]

	rec = f.do(t, "PATCH", path, `{"name":"renamed"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, decodeBody[apigen.Instance](t, rec).DefaultCluster)
	rec = f.do(t, "POST", path+"/registration-token", "", owner)
	assert.Equal(t, http.StatusCreated, rec.Code)
	rec = f.do(t, "DELETE", path, "", owner)
	assert.Equal(t, http.StatusNoContent, rec.Code)
}

// TestDefaultClusterInstance_AForbidOfBotHostStaysWritable holds that the
// organization's one way to stop its default cluster is a policy write,
// which the instance routes' refusals do not reach (ADR-0246 decision 2).
func TestDefaultClusterInstance_AForbidOfBotHostStaysWritable(t *testing.T) {
	f := newDefaultClusterFixture(t)
	owner, slug, path := defaultClusterOrg(t, f)
	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, "the instance is read as before the policy is written")
	forbid := `forbid (principal, action == Iam::Action::"` + bot.ActionHost + `", resource == Iam::Installation::"` +
		grn.New(slug, app.InstallationType, app.DefaultClusterSlug).String() + `");`
	body, err := json.Marshal(map[string]any{"name": "stop-default-cluster",
		"body": map[string]string{"kind": "guardrail", "text": forbid}})
	require.NoError(t, err)

	rec = f.do(t, "POST", "/orgs/"+slug+"/iam-policies", string(body), owner)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Contains(t, f.policies.held(), decodeBody[apigen.IamPolicy](t, rec).Id)
}

// TestDefaultClusterInstance_ABotIsDeclaredInItsOrganizationsNamespace
// holds that a declaration on the default instance names `org-<id>`
// (grn:acme is org-acme), the one namespace the connector applies, and
// that any other is refused 422 and stored nowhere. An instance of the
// organization's own connector takes any namespace, as declaringOrg's
// tests place on it.
func TestDefaultClusterInstance_ABotIsDeclaredInItsOrganizationsNamespace(t *testing.T) {
	f := newDefaultClusterFixture(t)
	owner, slug, path := defaultClusterOrg(t, f)
	want, err := grn.NamespaceOf(orgGRNOf(slug).String())
	require.NoError(t, err)

	for _, write := range []struct{ method, path string }{{"POST", ""}, {"PUT", "/placed"}} {
		rec := f.do(t, write.method, path+"/declarations"+write.path,
			`{"object":`+declaredBotIn("team-a", "reviewer")+`}`, owner)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, write.method+rec.Body.String())
		assert.Contains(t, rec.Body.String(), want)
	}
	rec := f.do(t, "GET", path+"/declarations", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "nothing refused was stored")

	rec = f.do(t, "PUT", path+"/declarations/placed", `{"object":`+declaredBotIn(want, "reviewer")+`}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

// TestDefaultClusterInstance_ANewBotReachesItsModelByAKeyOfItsOrganization
// holds garam-bot ADR 0097 decision 4 at the declaration route: an
// organization's new bot that names no auth is declared with
// `auth: apiKey`, and where the organization holds no model key for the
// cluster the bot is not made, answered 409 `no_model_route` so a
// screen can say to register a route and its key first. A subscription
// named is made as it is.
func TestDefaultClusterInstance_ANewBotReachesItsModelByAKeyOfItsOrganization(t *testing.T) {
	f := newDefaultClusterFixture(t)
	owner, slug, path := defaultClusterOrg(t, f)
	namespace, err := grn.NamespaceOf(orgGRNOf(slug).String())
	require.NoError(t, err)
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	key := machineapi.NewGatewayKey(priv.PublicKey().Bytes())
	keys := modelkey.NewService(&keyStore{keys: map[string]modelkey.Stored{}}, []modelkey.Cluster{{Name: modelkey.DefaultCluster,
		GatewayKeyID: key.ID, Gateway: &keyGateway{keys: []machineapi.GatewayKey{key}, secrets: map[string]machineapi.SecretRequest{}}}})
	f.server.WithModelKeys(keys)
	botWith := func(name, agent string) string {
		return `{"object":{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot","metadata":{"namespace":"` + namespace +
			`","name":"` + name + `"},"spec":{"persona":{"role":"Reviewer"},"agent":` + agent + `}}}`
	}

	rec := f.do(t, "POST", path+"/declarations", botWith("reviewer", `{"harness":"claude-code","model":"claude-sonnet-4-5"}`), owner)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	problem := decodeBody[apigen.Error](t, rec)
	require.NotNil(t, problem.Reason)
	assert.Equal(t, modelkey.ReasonNoModelRoute, *problem.Reason)
	assert.Contains(t, *problem.Detail, "register a model route and its key on the cluster first")
	rec = f.do(t, "GET", path+"/declarations", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "no bot is made with nothing to reach its model")

	_, _, err = keys.Put(testCtx(t), orgGRNOf(slug), "claude", modelkey.Write{Cluster: modelkey.DefaultCluster,
		Value: "sk-ant-secret", Provider: modelkey.ProviderAnthropic, AllowedModels: []string{"claude-sonnet-4-5"}})
	require.NoError(t, err)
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
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(decodeBody[apigen.Declaration](t, rec).Object, &made))
	assert.Equal(t, "subscription", made.Spec.Agent.Auth)
}

// TestDefaultClusterOff_ItsAppInstallationAndInstanceAreNotThere holds
// ADR-0325 decision 1 at the routes: with the default cluster off, an
// installation and instance an earlier deployment wrote are answered as
// not there, so no list offers them and no declaration is placed on
// them. The same organization with it on is the control: every read
// and the placement are answered as before.
func TestDefaultClusterOff_ItsAppInstallationAndInstanceAreNotThere(t *testing.T) {
	for _, on := range []bool{true, false} {
		f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL, DefaultCluster: on})
		owner, slug, path := defaultClusterOrg(t, f)
		namespace, err := grn.NamespaceOf(orgGRNOf(slug).String())
		require.NoError(t, err)

		rec := f.do(t, "GET", "/orgs/"+slug+"/apps", "", owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var apps []string
		for _, a := range decodeBody[[]apigen.App](t, rec) {
			apps = append(apps, a.Slug)
		}
		require.Contains(t, apps, "garam-bot-connector", "the list was answered")
		assert.Equal(t, on, slices.Contains(apps, app.DefaultClusterSlug), "apps, on=%v", on)

		rec = f.do(t, "GET", "/orgs/"+slug+"/installations", "", owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var installed []string
		for _, i := range decodeBody[[]apigen.Installation](t, rec) {
			installed = append(installed, i.AppGrn)
		}
		assert.Equal(t, on, slices.Contains(installed, grn.New(grn.RootOwner, app.AppType, app.DefaultClusterSlug).String()),
			"installations, on=%v", on)

		found := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[on]
		for _, read := range []string{
			"/orgs/" + slug + "/apps/" + app.DefaultClusterSlug,
			"/orgs/" + slug + "/installations/" + app.DefaultClusterSlug,
			"/orgs/" + slug + "/installations/" + app.DefaultClusterSlug + "/instances",
			path,
		} {
			rec = f.do(t, "GET", read, "", owner)
			assert.Equal(t, found, rec.Code, "%s on=%v: %s", read, on, rec.Body.String())
		}

		rec = f.do(t, "PUT", path+"/declarations/placed", `{"object":`+declaredBotIn(namespace, "reviewer")+`}`, owner)
		placed := map[bool]int{true: http.StatusCreated, false: http.StatusNotFound}[on]
		assert.Equal(t, placed, rec.Code, "placement on=%v: %s", on, rec.Body.String())
	}
}
