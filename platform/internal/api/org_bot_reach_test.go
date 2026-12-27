package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// TestOrgBotReach_IsSetByWhoeverMayChangeTheOrganization holds ADR-0431
// decision 3 at the route: the two members are taken under
// iam:org.update and read back, and nobody else changes them.
func TestOrgBotReach_IsSetByWhoeverMayChangeTheOrganization(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	// The stub answers from granted, which the test widens: a second
	// stub would not replace the first.
	granted := []string{org.ActionOrgRead}
	f.answers(func(q policydecision.Question) (bool, error) {
		return q.Subject == userGRNOf("owner-sub") && slices.Contains(granted, q.Action), nil
	})
	path := "/v1/orgs/" + slug
	body := `{"botInternet":"listed","botHosts":["example.com"]}`

	rec := f.do(t, "PATCH", path, body, owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, "the right to read is not the right to change")

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	before := decodeBody[apigen.Organization](t, rec)
	require.NotNil(t, before.BotInternet)
	assert.Equal(t, apigen.BotInternetOpen, *before.BotInternet, "the default, and the refused change left it")
	require.NotNil(t, before.BotHosts)
	assert.Empty(t, *before.BotHosts)

	granted = append(granted, org.ActionOrgUpdate)
	rec = f.do(t, "PATCH", path, body, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	after := decodeBody[apigen.Organization](t, rec)
	assert.Equal(t, apigen.BotInternetListed, *after.BotInternet)
	assert.Equal(t, []string{"example.com"}, *after.BotHosts)

	for name, bad := range map[string]string{
		"a setting of no name": `{"botInternet":"closed"}`,
		"an address":           `{"botHosts":["10.0.0.1"]}`,
		"a wildcard":           `{"botHosts":["*.example.com"]}`,
		"a url":                `{"botHosts":["https://example.com"]}`,
		"a port":               `{"botHosts":["example.com:443"]}`,
		"the same host twice":  `{"botHosts":["example.com","example.com"]}`,
		"over 64 hosts":        `{"botHosts":["h` + strings.Repeat(`.example.com","h`, 64) + `.a"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, "PATCH", path, bad, owner)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

// TestInstanceDeclaration_ABotDoesNotStateItsInternet holds ADR-0431
// decision 4: the setting is the organization's.
func TestInstanceDeclaration_ABotDoesNotStateItsInternet(t *testing.T) {
	f := newFixture(t)
	owner, _, _, path := declaringOrg(t, f)
	stated := `{"object":` + strings.Replace(declaredBot("a"), `"permissions":{`, `"permissions":{"internet":"Open",`, 1) + `}`
	rec := f.do(t, "POST", path, stated, owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.DeclarationList](t, rec).Declarations)

	rec = f.do(t, "POST", path, `{"object":`+declaredBot("a")+`}`, owner)
	assert.Equal(t, http.StatusCreated, rec.Code, "the same object without it is taken")
}

// TestInstanceDeclaration_AListedOrganizationTakesNoUnlistedServer
// holds ADR-0431 decision 4 at the route: a tool on a server the
// organization's bots do not reach is refused by its host's name, and
// one on a listed host or on garam's own is taken.
func TestInstanceDeclaration_AListedOrganizationTakesNoUnlistedServer(t *testing.T) {
	f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL,
		OwnHosts: []string{"garam.example.org"}})
	// The first stub answers for good, so it holds everything the test
	// needs and declaringOrg's adds nothing.
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner, slug, _, path := declaringOrg(t, f)
	rec := f.do(t, "PATCH", "/v1/orgs/"+slug, `{"botInternet":"listed","botHosts":["a.example.com"]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)

	with := func(name, server string) string {
		return `{"object":` + strings.Replace(declaredBot(name), `"permissions":{`,
			`"permissions":{"tools":[{"name":"t","server":"`+server+`"}],`, 1) + `}`
	}
	rec = f.do(t, "POST", path, with("a", "https://other.example.net/mcp"), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "other.example.net")

	for name, server := range map[string]string{
		"b": "https://a.example.com/mcp", "c": "https://garam.example.org/mcp",
	} {
		rec = f.do(t, "POST", path, with(name, server), owner)
		assert.Equal(t, http.StatusCreated, rec.Code, server)
	}
}

// TestInstanceDeclaration_AListedOrganizationKeepsWhatABotHeld holds
// the route to comparing a write with the declaration it replaces.
func TestInstanceDeclaration_AListedOrganizationKeepsWhatABotHeld(t *testing.T) {
	f := newFixtureConfigured(t, api.Config{SessionTTL: time.Hour, TokenURL: fixtureTokenURL})
	f.answers(func(policydecision.Question) (bool, error) { return true, nil })
	owner, slug, _, path := declaringOrg(t, f)
	with := func(tools string) string {
		return `{"object":` + strings.Replace(declaredBot("a"), `"permissions":{`,
			`"permissions":{"tools":[`+tools+`],`, 1) + `}`
	}
	one := `{"name":"one","server":"https://one.example.net/mcp"}`
	two := `{"name":"two","server":"https://two.example.net/mcp"}`
	rec := f.do(t, "POST", path, with(one+","+two), owner)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var made struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &made))

	rec = f.do(t, "PATCH", "/v1/orgs/"+slug, `{"botInternet":"listed","botHosts":["a.example.com"]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = f.do(t, "PUT", path+"/"+made.ID, with(two), owner)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", path+"/"+made.ID, with(two+","+one), owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "an entry taken out is a new one again")
	assert.Contains(t, rec.Body.String(), "one.example.net")
}
