package api_test

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// TestRegisteredBotConnectionToken_IssuesOnlyForTheCredentialsOwnBotAndItsAllowList
// holds garam ADR-0346 decisions 3 and 4 at the route: the token is
// answered only to the registered bot's own credential at its own path,
// the allow list decides as for any bot, each answer past the credential
// is recorded with no record or Sandbox, and no answer or record holds
// the refresh token. Each refusal is controlled by the same request with
// only the refused part set right.
func TestRegisteredBotConnectionToken_IssuesOnlyForTheCredentialsOwnBotAndItsAllowList(t *testing.T) {
	f := newRegistrationFixture(t)
	store := connectTracker(t, f)

	bot, token := f.activeBot(t)
	other, otherToken := f.activeBot(t)
	path := f.botPath(bot, "/connections/token")
	ask := `{"connection":"tracker"}`

	assert.Equal(t, http.StatusUnauthorized, f.do(t, "POST", path, ask, f.member).Code, "the owner's session asks nothing")
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "POST", path, ask, otherToken).Code, "another bot's credential is not found")
	assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "POST", path, `{"connection":"Tracker!"}`, token).Code)
	assert.Equal(t, http.StatusNotFound, f.bearerDo(t, "POST", path, `{"connection":"absent"}`, token).Code)
	assert.Equal(t, http.StatusForbidden, f.bearerDo(t, "POST", path, ask, token).Code, "a new connection allows no bot")

	rec := f.do(t, "PUT", f.path("/connections/tracker/allow-list"), `{"allBots":false,"bots":["`+bot.Grn+`"]}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.bearerDo(t, "POST", path, ask, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.ConnectionAccessToken](t, rec)
	assert.Equal(t, "provider-access-token", got.AccessToken)
	assert.Equal(t, []string{"api.tracker.example"}, got.Hosts)
	assert.Equal(t, "Authorization", got.Header.Name)
	assert.Equal(t, "Bearer", got.Header.Scheme)
	assert.False(t, got.ExpiresAt.IsZero())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.NotContains(t, rec.Body.String(), "refresh")
	assert.Equal(t, http.StatusForbidden, f.bearerDo(t, "POST", f.botPath(other, "/connections/token"), ask, otherToken).Code,
		"a bot the allow list leaves out is refused")

	b, err := grn.Parse(bot.Grn)
	require.NoError(t, err)
	o, err := grn.Parse(other.Grn)
	require.NoError(t, err)
	want := []connection.Outcome{connection.OutcomeNotFound, connection.OutcomeNotAllowed, connection.OutcomeIssued, connection.OutcomeNotAllowed}
	require.Len(t, store.issued, len(want))
	for i, e := range store.issued {
		assert.Equal(t, want[i], e.Outcome, "issuance %d", i)
		assert.True(t, e.Cluster.IsZero(), "a PC's issuance names no record")
		assert.Equal(t, connection.Sandbox{}, e.Sandbox, "a PC's issuance names no Sandbox")
		assert.Equal(t, orgGRNOf(f.slug), e.Org)
	}
	assert.Equal(t, b, store.issued[2].Bot)
	assert.Equal(t, o, store.issued[3].Bot)
}

// connectTracker connects the organization to a provider whose token
// endpoint answers "provider-access-token", under the name "tracker",
// and answers the store its issuances are recorded in. No bot is
// allowed it yet.
func connectTracker(t *testing.T, f *registrationFixture) *memConnections {
	t.Helper()
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	provider := tokenProvider(t, "provider-access-token")
	providers := connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
		List: []connection.Provider{{ID: "tracker", DisplayName: "Tracker", Authorization: provider.URL + "/authorize",
			Token: provider.URL + "/token", ClientID: "garam", ClientSecret: "deployment-secret",
			Hosts: []string{"api.tracker.example"}, Header: connection.Header{Name: "Authorization", Scheme: "Bearer"}}}}
	store := newMemConnections()
	f.server.WithConnections(connection.NewService(store,
		connection.Config{Providers: providers, Sealer: sealer, HTTPClient: provider.Client(),
			Switches: noneSwitchedOff{}}))
	f.allowed[permission{userGRNOf("admin-sub"), org.ActionConnectionManage}] = true

	rec := f.do(t, "POST", f.path("/connections"), `{"name":"tracker","provider":"tracker"}`, f.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	location, err := url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
	require.NoError(t, err)
	rec = f.do(t, "GET", "/connections/callback?state="+url.QueryEscape(location.Query().Get("state"))+"&code=c", "", f.admin)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	return store
}

// noneSwitchedOff reads every bot as switched on.
type noneSwitchedOff struct{}

func (noneSwitchedOff) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) {
	return false, nil
}
