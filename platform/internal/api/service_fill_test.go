package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// fixtureInstallations reads liveness from the fixture's app store,
// which exists only after the server's configuration is taken.
type fixtureInstallations struct{ apps *fakeAppStore }

func (i *fixtureInstallations) IsInstallationLive(ctx context.Context, g grn.GRN) (bool, error) {
	_, err := i.apps.GetInstallation(ctx, g)
	if err != nil {
		return false, nil
	}
	return true, nil
}

// codehubFixture is a server deploying codehub with one action, and the
// organization declaring on it, which has codehub installed where
// installed is set.
func codehubFixture(t *testing.T, installed bool) (f *fixture, owner *http.Cookie, path string) {
	t.Helper()
	deployments, err := app.ParseDeployments([]byte(`{"codehub":{"server":"https://codehub.example",`+
		`"audience":"codehub","level":2,"scope":["codehub:repo.read","codehub:repo.write"]}}`), "policy")
	require.NoError(t, err)
	installations := &fixtureInstallations{}
	f = newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		Deployments: deployments, Installations: installations})
	installations.apps = f.apps
	owner, slug, _, path := declaringOrg(t, f)
	if installed {
		installCodehub(t, f, slug, owner)
	}
	return f, owner, path
}

func installCodehub(t *testing.T, f *fixture, slug string, owner *http.Cookie) {
	t.Helper()
	codehub, err := app.AppGRN(grn.RootOwner, "codehub")
	require.NoError(t, err)
	f.apps.addApp(&app.App{GRN: codehub, Slug: "codehub", Name: "Codehub",
		Visibility: app.VisibilityPublic})
	rec := f.do(t, "POST", "/orgs/"+slug+"/installations", `{"app":"codehub"}`, owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

// declaringService is a declaration write naming one service, entry.
func declaringService(entry string) string {
	return strings.Replace(declarationWrite("reviewer"), `"permissions":{`,
		`"permissions":{"services":[`+entry+`],`, 1)
}

const filledService = `"services":[{"audience":"codehub","name":"codehub",` +
	`"scope":["codehub:repo.read","codehub:repo.write"],"server":"https://codehub.example"}]`

func TestInstanceDeclaration_ANamedServiceIsFilledFromItsDeployment(t *testing.T) {
	f, owner, path := codehubFixture(t, true)

	rec := f.do(t, "POST", path, declaringService(`{"name":"codehub"}`), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.Declaration](t, rec)
	assert.Contains(t, string(created.Object), filledService)

	rec = f.do(t, "PUT", path+"/"+created.Id, `{"object":`+string(created.Object)+`}`, owner)
	assert.Equal(t, http.StatusOK, rec.Code, "what garam filled is taken back: "+rec.Body.String())
}

func TestInstanceDeclaration_AServiceValueThatIsNotTheDeploymentsIsRefused(t *testing.T) {
	f, owner, path := codehubFixture(t, true)

	for field, value := range map[string]string{
		"server":   `"https://elsewhere.example"`,
		"audience": `"elsewhere"`,
		"scope":    `["codehub:repo.delete"]`,
	} {
		rec := f.do(t, "POST", path, declaringService(`{"name":"codehub","`+field+`":`+value+`}`), owner)
		assert.Equal(t, http.StatusBadRequest, rec.Code, field+": "+rec.Body.String())
	}
	rec := f.do(t, "GET", path, "", owner)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "nothing was placed")
}

func TestInstanceDeclaration_AStoredServiceIsNotChangedToAnotherValue(t *testing.T) {
	f, owner, path := codehubFixture(t, true)
	rec := f.do(t, "POST", path, declaringService(`{"name":"codehub"}`), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.Declaration](t, rec)

	changed := strings.Replace(string(created.Object), "https://codehub.example", "https://elsewhere.example", 1)
	rec = f.do(t, "PUT", path+"/"+created.Id, `{"object":`+changed+`}`, owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = f.do(t, "GET", path, "", owner)
	held := decodeBody[apigen.DeclarationList](t, rec).Declarations
	require.Len(t, held, 1)
	assert.Contains(t, string(held[0].Object), filledService, "the stored value stands")
}

// What was written before the deployment changed is handed back by a
// client that edits the declaration, and takes the deployment's values.
func TestInstanceDeclaration_AValueStoredBeforeTheDeploymentChangedIsTakenBack(t *testing.T) {
	deployments, err := app.ParseDeployments([]byte(`{"codehub":{"server":"https://codehub.example",`+
		`"audience":"codehub","level":2,"scope":["codehub:repo.read","codehub:repo.write"]}}`), "policy")
	require.NoError(t, err)
	installations := &fixtureInstallations{}
	f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		Deployments: deployments, Installations: installations})
	installations.apps = f.apps
	owner, slug, instance, path := declaringOrg(t, f)
	installCodehub(t, f, slug, owner)

	old := `{"name":"codehub","server":"https://old.example","audience":"codehub","scope":["codehub:repo.read"]}`
	var write struct {
		Object json.RawMessage `json:"object"`
	}
	require.NoError(t, json.Unmarshal([]byte(declaringService(old)), &write))
	object, err := bot.ParseDeclaredObject(write.Object)
	require.NoError(t, err)
	g, err := grn.Parse(instance)
	require.NoError(t, err)
	_, _, err = f.declared.Declare(testCtx(t), g, "stored-before", object)
	require.NoError(t, err)

	rec := f.do(t, "PUT", path+"/stored-before", declaringService(old), owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, string(decodeBody[apigen.Declaration](t, rec).Object), filledService)
}

func TestInstanceDeclaration_AServiceOfAnAppNotInstalledIsRefused(t *testing.T) {
	f, owner, path := codehubFixture(t, false)

	rec := f.do(t, "POST", path, declaringService(`{"name":"codehub"}`), owner)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "service_not_installed")

	rec = f.do(t, "POST", path, declarationWrite("reviewer"), owner)
	assert.Equal(t, http.StatusCreated, rec.Code, "the control: naming no service is placed")
}
