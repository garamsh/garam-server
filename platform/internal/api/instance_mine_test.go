package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam/lib/grn"
)

const mineInstallations = "/me/installations"

// registerCluster has the person install the connector and create an
// instance of it, and answers the instance's path and its creation.
func registerCluster(t *testing.T, f *fixture, who *http.Cookie) (string, apigen.CreatedInstance) {
	t.Helper()
	rec := f.do(t, "POST", mineInstallations, `{"app":"garam-bot-connector"}`, who)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = f.do(t, "POST", mineInstallations+"/garam-bot-connector/instances", `{"name":"home lab"}`, who)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	return mineInstallations + "/garam-bot-connector/instances/" + identifierOf(t, created.Instance.Grn), created
}

// TestMyCluster_APersonRegistersAClusterOfTheirOwnAndPlacesABotOnIt holds
// ADR-0254 decisions 1, 3 and 4: the person's installation and instance
// are named for them, the instance answers a registration token, and a
// declaration is placed on it in any namespace and read, replaced and
// tombstoned there.
func TestMyCluster_APersonRegistersAClusterOfTheirOwnAndPlacesABotOnIt(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	adaGRN := userGRNOf("ada")

	rec := f.do(t, "POST", mineInstallations, `{"app":"garam-bot-connector"}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	installation := decodeBody[apigen.Installation](t, rec)
	segment, err := grn.OwnerSegment(adaGRN.String())
	require.NoError(t, err)
	assert.Equal(t, "grn:"+segment+"/iam/installation/garam-bot-connector", installation.Grn)
	assert.Empty(t, installation.OrgGrn)
	require.NotNil(t, installation.UserGrn)
	assert.Equal(t, adaGRN.String(), *installation.UserGrn)
	assert.True(t, installation.BotHosting, "the connector asks to host bots, and that is all a person's installation needs")

	rec = f.do(t, "POST", mineInstallations, `{"app":"garam-bot-connector"}`, ada)
	assert.Equal(t, http.StatusConflict, rec.Code, "one installation of an app at most: "+rec.Body.String())

	path, created := registerCluster2(t, f, ada)
	_, _ = registerCluster2(t, f, ada)
	assert.Contains(t, created.Instance.Grn, "grn:"+segment+"/iam/instance/")
	assert.Empty(t, created.Instance.OrgGrn)
	require.NotNil(t, created.Instance.UserGrn)
	assert.Equal(t, adaGRN.String(), *created.Instance.UserGrn)
	assert.NotEmpty(t, created.Registration.RegistrationToken)

	rec = f.do(t, "POST", path+"/registration-token", "", ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.NotEqual(t, created.Registration.RegistrationToken,
		decodeBody[apigen.InstanceRegistrationToken](t, rec).RegistrationToken)

	rec = f.do(t, "GET", mineInstallations, "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[[]apigen.Installation](t, rec), 1)
	rec = f.do(t, "GET", mineInstallations+"/garam-bot-connector/instances", "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[[]apigen.Instance](t, rec), 2, "a person's cluster holds as many instances as its app admits")

	// Any namespace: the cluster is the person's whole.
	for _, namespace := range []string{"user-ada", "garden"} {
		rec = f.do(t, "POST", path+"/declarations", `{"object":`+declaredBotIn(namespace, "reviewer-"+namespace)+`}`, ada)
		require.Equal(t, http.StatusCreated, rec.Code, namespace+": "+rec.Body.String())
	}
	rec = f.do(t, "GET", path+"/declarations", "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	list := decodeBody[apigen.DeclarationList](t, rec).Declarations
	require.Len(t, list, 2)

	id := list[0].Id
	rec = f.do(t, "GET", path+"/declarations/"+id, "", ada)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", path+"/declarations/placed", `{"object":`+declaredBotIn("garden", "placed")+`}`, ada)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", path+"/declarations/placed", `{"object":`+declaredBotIn("garden", "placed")+`}`, ada)
	assert.Equal(t, http.StatusOK, rec.Code, "the same identifier is the next generation: "+rec.Body.String())
	rec = f.do(t, "POST", path+"/declarations", `{"object":{"kind":"Bot"}}`, ada)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "the object is checked as an organization's is: "+rec.Body.String())
	rec = f.do(t, "DELETE", path+"/declarations/"+id, "", ada)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", path+"/declarations/"+id, "", ada)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// identifierOf is the last segment of a GRN, an instance's path segment.
func identifierOf(t *testing.T, raw string) string {
	t.Helper()
	g, err := grn.Parse(raw)
	require.NoError(t, err)
	return g.Identifier
}

func registerCluster2(t *testing.T, f *fixture, who *http.Cookie) (string, apigen.CreatedInstance) {
	t.Helper()
	rec := f.do(t, "POST", mineInstallations+"/garam-bot-connector/instances", `{"name":"home lab"}`, who)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	return mineInstallations + "/garam-bot-connector/instances/" + identifierOf(t, created.Instance.Grn), created
}

// TestMyCluster_NoOtherPersonReachesIt holds that the person's GRNs are
// derived from the session, so another person addresses their own and
// reads 404 for every route on the first one's.
func TestMyCluster_NoOtherPersonReachesIt(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bob := f.sessionCookieFor(t, "bob", "Bob")
	path, _ := registerCluster(t, f, ada)

	for _, call := range []struct{ method, path, body string }{
		{"GET", mineInstallations + "/garam-bot-connector", ""},
		{"GET", mineInstallations + "/garam-bot-connector/instances", ""},
		{"GET", path, ""},
		{"POST", path + "/registration-token", ""},
		{"GET", path + "/declarations", ""},
		{"POST", path + "/declarations", `{"object":` + declaredBotIn("garden", "x") + `}`},
		{"DELETE", path, ""},
		{"DELETE", mineInstallations + "/garam-bot-connector", ""},
	} {
		rec := f.do(t, call.method, call.path, call.body, bob)
		assert.Equal(t, http.StatusNotFound, rec.Code, call.method+" "+call.path+": "+rec.Body.String())
	}
	rec := f.do(t, "GET", mineInstallations, "", bob)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[[]apigen.Installation](t, rec))
	rec = f.do(t, "GET", path, "", ada)
	assert.Equal(t, http.StatusOK, rec.Code, "the first person's own cluster stays")
}

// TestMyCluster_RefusesWhatNoPolicyCouldDecide holds ADR-0254 decision
// 2: a private app, one that requests actions and the platform's own
// are refused, and a session is required.
func TestMyCluster_RefusesWhatNoPolicyCouldDecide(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")

	rec := f.do(t, "POST", mineInstallations, `{"app":"garam-bot-connector"}`)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	private := connectorApp()
	private.GRN, private.Slug, private.Visibility = grn.New("acme", app.AppType, "private-app"), "private-app", app.VisibilityPrivate
	f.apps.addApp(private)
	rec = f.do(t, "POST", mineInstallations, `{"app":"private-app"}`, ada)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a private app is not a person's to install: "+rec.Body.String())

	asking := connectorApp()
	asking.GRN, asking.Slug = grn.New(grn.RootOwner, app.AppType, "asking-app"), "asking-app"
	asking.RequestedActions = []string{"iam:org.read"}
	f.apps.addApp(asking)
	rec = f.do(t, "POST", mineInstallations, `{"app":"asking-app"}`, ada)
	assert.Equal(t, http.StatusConflict, rec.Code, "no permit can be written for a person: "+rec.Body.String())

	rec = f.do(t, "POST", mineInstallations, `{"app":"no-such-app"}`, ada)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestMyCluster_AnAppThatDoesNotHostBotsTakesNoDeclaration holds that a
// person's installation hosts bots only where its app asks to.
func TestMyCluster_AnAppThatDoesNotHostBotsTakesNoDeclaration(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	plain := connectorApp()
	plain.GRN, plain.Slug, plain.RequestsBotHosting = grn.New(grn.RootOwner, app.AppType, "plain-app"), "plain-app", false
	f.apps.addApp(plain)

	rec := f.do(t, "POST", mineInstallations, `{"app":"plain-app"}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = f.do(t, "POST", mineInstallations+"/plain-app/instances", `{}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	created := decodeBody[apigen.CreatedInstance](t, rec)
	path := mineInstallations + "/plain-app/instances/" + identifierOf(t, created.Instance.Grn)

	rec = f.do(t, "POST", path+"/declarations", `{"object":`+declaredBotIn("garden", "x")+`}`, ada)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

// TestMyCluster_TheDefaultClusterIsGarams holds that the routes of a
// registered cluster do not change the person's default-cluster
// instance, and that a declaration placed there through them is held to
// the person's namespace as /me/default-cluster is.
func TestMyCluster_TheDefaultClusterIsGarams(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	cluster := connectorApp()
	cluster.GRN = grn.New(grn.RootOwner, app.AppType, app.DefaultClusterSlug)
	cluster.Slug, cluster.AutomaticInstall, cluster.Instances = app.DefaultClusterSlug, true, app.InstancesOne
	f.apps.addApp(cluster)
	rec := f.do(t, "POST", "/me/default-cluster/declarations", `{"object":`+declaredBotIn("user-ada", "reviewer")+`}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	rec = f.do(t, "GET", mineInstallations+"/"+app.DefaultClusterSlug+"/instances", "", ada)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	instances := decodeBody[[]apigen.Instance](t, rec)
	require.Len(t, instances, 1)
	assert.True(t, instances[0].DefaultCluster)
	path := mineInstallations + "/" + app.DefaultClusterSlug + "/instances/" + identifierOf(t, instances[0].Grn)

	rec = f.do(t, "DELETE", path, "", ada)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "POST", path+"/registration-token", "", ada)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "POST", mineInstallations+"/"+app.DefaultClusterSlug+"/instances", `{}`, ada)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "DELETE", mineInstallations+"/"+app.DefaultClusterSlug, "", ada)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = f.do(t, "POST", path+"/declarations", `{"object":`+declaredBotIn("org-acme", "x")+`}`, ada)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "another's namespace is refused here too: "+rec.Body.String())
}

// TestMyCluster_UninstallingTakesTheInstances holds that deleting the
// installation removes its instances.
func TestMyCluster_UninstallingTakesTheInstances(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	path, _ := registerCluster(t, f, ada)

	rec := f.do(t, "DELETE", mineInstallations+"/garam-bot-connector", "", ada)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", path, "", ada)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	path, _ = registerCluster(t, f, ada)
	rec = f.do(t, "DELETE", path, "", ada)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "GET", path, "", ada)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestMyCluster_AnInstanceBelongsToItsOwnInstallation holds that an
// instance of one of a person's installations is not reached through
// another of theirs, and that an app admitting one instance refuses
// the second.
func TestMyCluster_AnInstanceBelongsToItsOwnInstallation(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	path, _ := registerCluster(t, f, ada)

	solo := connectorApp()
	solo.GRN, solo.Slug, solo.Name, solo.Instances = grn.New(grn.RootOwner, app.AppType, "solo-connector"), "solo-connector", "solo", app.InstancesOne
	f.apps.addApp(solo)
	rec := f.do(t, "POST", mineInstallations, `{"app":"solo-connector"}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	through := mineInstallations + "/solo-connector/instances/" + path[len(mineInstallations+"/garam-bot-connector/instances/"):]
	for _, call := range []struct{ method, path string }{
		{"GET", through}, {"DELETE", through}, {"POST", through + "/registration-token"}, {"GET", through + "/declarations"},
	} {
		rec = f.do(t, call.method, call.path, "", ada)
		assert.Equal(t, http.StatusNotFound, rec.Code, call.method+" "+call.path+": "+rec.Body.String())
	}

	rec = f.do(t, "POST", mineInstallations+"/solo-connector/instances", `{}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = f.do(t, "POST", mineInstallations+"/solo-connector/instances", `{}`, ada)
	assert.Equal(t, http.StatusConflict, rec.Code, "the app's one instance: "+rec.Body.String())
}

// TestMyCluster_ANamespaceNamingAnotherPrincipalStaysOnTheCluster holds
// that a declaration naming org-<x> or another person's user-<id> on a
// person's own cluster is a placement on that cluster alone: it reaches
// no organization's and no other person's list.
func TestMyCluster_ANamespaceNamingAnotherPrincipalStaysOnTheCluster(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bob := f.sessionCookieFor(t, "bob", "Bob")
	adaPath, _ := registerCluster(t, f, ada)
	bobPath, _ := registerCluster(t, f, bob)

	for _, namespace := range []string{"org-acme", "user-bob"} {
		rec := f.do(t, "POST", adaPath+"/declarations", `{"object":`+declaredBotIn(namespace, "x-"+namespace)+`}`, ada)
		require.Equal(t, http.StatusCreated, rec.Code, namespace+": "+rec.Body.String())
	}
	rec := f.do(t, "GET", adaPath+"/declarations", "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, 2)
	rec = f.do(t, "GET", bobPath+"/declarations", "", bob)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "user-bob on ada's cluster is not on bob's")
}
