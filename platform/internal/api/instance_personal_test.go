package api_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
)

// TestPersonalDeclarations_APersonPlacesBotsOnTheirOwnDefaultInstanceInTheirNamespace
// holds ADR-0250 decision 1: the first placement gives the person
// their instance, the connector's namespace for it is `user-<id>`, and
// no other person reads or changes it.
func TestPersonalDeclarations_APersonPlacesBotsOnTheirOwnDefaultInstanceInTheirNamespace(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	bob := f.sessionCookieFor(t, "bob", "Bob")

	rec := f.do(t, "GET", "/me/default-cluster/declarations", "", ada)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, "no instance is written by a read")

	rec = f.do(t, "POST", "/me/default-cluster/declarations", `{"object":`+declaredBotIn("org-acme", "reviewer")+`}`, ada)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "another's namespace is refused: "+rec.Body.String())

	rec = f.do(t, "POST", "/me/default-cluster/declarations", `{"object":`+declaredBotIn("user-ada", "reviewer")+`}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	placed := decodeBody[apigen.Declaration](t, rec)
	assert.Contains(t, placed.Instance, "grn:user-ada/iam/instance/")

	rec = f.do(t, "POST", "/me/default-cluster/declarations", `{"object":`+declaredBotIn("user-ada", "second")+`}`, ada)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, placed.Instance, decodeBody[apigen.Declaration](t, rec).Instance, "one instance for the person")

	rec = f.do(t, "GET", "/me/default-cluster/declarations", "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, decodeBody[apigen.DeclarationList](t, rec).Declarations, 2)
	rec = f.do(t, "GET", "/me/default-cluster/declarations", "", bob)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations)
	rec = f.do(t, "GET", "/me/default-cluster/declarations/"+placed.Id, "", bob)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	rec = f.do(t, "DELETE", "/me/default-cluster/declarations/"+placed.Id, "", bob)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = f.do(t, "PUT", "/me/default-cluster/declarations/"+placed.Id, `{"object":`+declaredBotIn("user-ada", "reviewer")+`}`, ada)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.EqualValues(t, 2, decodeBody[apigen.Declaration](t, rec).Generation)
	rec = f.do(t, "GET", "/me/default-cluster/declarations/"+placed.Id, "", ada)
	assert.Equal(t, http.StatusOK, rec.Code)
	rec = f.do(t, "DELETE", "/me/default-cluster/declarations/"+placed.Id, "", ada)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = f.do(t, "GET", "/me/default-cluster/declarations/"+placed.Id, "", ada)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestPersonalDeclarations_ASessionIsRequired(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, "POST", "/me/default-cluster/declarations", `{"object":`+declaredBotIn("user-ada", "x")+`}`)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestPersonalDeclarations_APlacementNeverReachesDeclareWithoutAnInstance
// holds that a store which writes no instance makes the placement the
// platform's failure, and leaves no declaration behind.
func TestPersonalDeclarations_APlacementNeverReachesDeclareWithoutAnInstance(t *testing.T) {
	f := newFixture(t)
	ada := f.sessionCookieFor(t, "ada", "Ada")
	f.apps.ensureNothing = true

	for _, call := range []struct{ method, path string }{
		{"POST", "/me/default-cluster/declarations"},
		{"PUT", "/me/default-cluster/declarations/abc"},
	} {
		rec := f.do(t, call.method, call.path, `{"object":`+declaredBotIn("user-ada", "reviewer")+`}`, ada)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, call.method+": "+rec.Body.String())
	}
	f.apps.ensureNothing = false
	rec := f.do(t, "GET", "/me/default-cluster/declarations", "", ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations)
}
