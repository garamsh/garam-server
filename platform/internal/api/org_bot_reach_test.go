package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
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
