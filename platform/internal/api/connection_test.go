package api_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// memConnections keeps connections and flows in memory, as the Postgres
// store keeps them, and the issuances recorded, without the audit
// record of changes or a cluster's placements.
type memConnections struct {
	// The bots' connections and answerers are the Postgres store's to
	// test; a route here that reached one would panic.
	connection.Store
	mu      sync.Mutex
	flows   map[string]connection.Flow
	records map[string]connection.Record
	sealed  map[string]connection.Sealed
	issued  []connection.IssueEvent
	// toolReads are the connections a reading of tools was claimed for.
	toolReads []string
	// given are the bots given each connection, and told who was told
	// that one reaches more.
	given map[string][]connection.GivenBot
	told  []connection.Told
	// unanswered are who was told that nobody answers, and telling what
	// telling them fails with.
	unanswered []connection.Told
	telling    error
	// read is what was read in or before whatever is asked about, and
	// askedOf what was asked about.
	read    []connection.Read
	askedOf []uuid.UUID
}

func (m *memConnections) ContentRead(_ context.Context, _ grn.GRN, ids []uuid.UUID,
	_ []string) (map[uuid.UUID][]connection.Read, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.askedOf = append(m.askedOf, ids...)
	out := map[uuid.UUID][]connection.Read{}
	for _, id := range ids {
		if len(m.read) > 0 {
			out[id] = m.read
		}
	}
	return out, nil
}

func newMemConnections() *memConnections {
	return &memConnections{flows: map[string]connection.Flow{}, records: map[string]connection.Record{},
		sealed: map[string]connection.Sealed{}}
}

func (m *memConnections) GivenBots(context.Context, grn.GRN) (map[string][]connection.GivenBot, error) {
	return m.given, nil
}

// Given answers as though every listed bot was given the connection, as
// the migration leaves those there were.
func (m *memConnections) Given(context.Context, grn.GRN, string, grn.GRN) (bool, error) {
	return true, nil
}

func connectionKey(org grn.GRN, name string) string { return org.String() + "/" + name }

func (m *memConnections) PutFlow(_ context.Context, hash []byte, f connection.Flow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flows[string(hash)] = f
	return nil
}

func (m *memConnections) TakeFlow(_ context.Context, hash []byte, user grn.GRN) (connection.Flow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flows[string(hash)]
	if !ok || f.User != user {
		return connection.Flow{}, connection.ErrFlowNotLive
	}
	delete(m.flows, string(hash))
	return f, nil
}

func (m *memConnections) Connect(_ context.Context, r connection.Record, s connection.Sealed, told ...connection.Told) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.told = append(m.told, told...)
	held, ok := m.records[connectionKey(r.Org, r.Name)]
	if ok {
		if held.Provider != r.Provider {
			return false, connection.ErrProviderMismatch
		}
		r.AllowList = held.AllowList
	}
	m.records[connectionKey(r.Org, r.Name)], m.sealed[connectionKey(r.Org, r.Name)] = r, s
	return ok, nil
}

func (m *memConnections) NobodyAnswersTold(_ context.Context, _, bot grn.GRN) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.unanswered, func(t connection.Told) bool { return t.Bot == bot }), nil
}

func (m *memConnections) NobodyAnswers(_ context.Context, _ grn.GRN, _ string, told []connection.Told) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unanswered = append(m.unanswered, told...)
	return m.telling
}

func (m *memConnections) List(_ context.Context, org grn.GRN) ([]connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []connection.Record
	for _, r := range m.records {
		if r.Org == org {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b connection.Record) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (m *memConnections) Get(_ context.Context, org grn.GRN, name string) (connection.Record, connection.Sealed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[connectionKey(org, name)]
	if !ok {
		return connection.Record{}, connection.Sealed{}, connection.ErrNotFound
	}
	return r, m.sealed[connectionKey(org, name)], nil
}

func (m *memConnections) Delete(_ context.Context, org grn.GRN, name string, _ grn.GRN) (connection.Taken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	taken := connection.Taken{Record: m.records[connectionKey(org, name)], Sealed: m.sealed[connectionKey(org, name)]}
	if _, ok := m.records[connectionKey(org, name)]; !ok {
		return connection.Taken{}, connection.ErrNotFound
	}
	delete(m.records, connectionKey(org, name))
	delete(m.sealed, connectionKey(org, name))
	return taken, nil
}

func (m *memConnections) SetAllowList(_ context.Context, org grn.GRN, name string, list connection.AllowList, _ grn.GRN) (connection.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[connectionKey(org, name)]
	if !ok {
		return connection.Record{}, connection.ErrNotFound
	}
	r.AllowList = list
	m.records[connectionKey(org, name)] = r
	return r, nil
}

func (m *memConnections) Renew(_ context.Context, org grn.GRN, name string,
	decide func(connection.Record, connection.Sealed) (connection.Renewal, error)) (connection.Record, connection.Sealed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[connectionKey(org, name)]
	if !ok {
		return connection.Record{}, connection.Sealed{}, connection.ErrNotFound
	}
	s := m.sealed[connectionKey(org, name)]
	renewal, err := decide(r, s)
	if err != nil {
		return connection.Record{}, connection.Sealed{}, err
	}
	if renewal.ReconnectNeeded {
		r.Status = connection.StatusReconnectNeeded
	}
	if renewal.Sealed != nil {
		s = *renewal.Sealed
	}
	m.records[connectionKey(org, name)], m.sealed[connectionKey(org, name)] = r, s
	return r, s, nil
}

// No claim is granted, so nothing is read from a service.
func (m *memConnections) ToolList(context.Context, grn.GRN, string) (connection.ToolList, error) {
	return connection.ToolList{}, nil
}

func (m *memConnections) ClaimToolRead(_ context.Context, _ grn.GRN, name string, _, _, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toolReads = append(m.toolReads, name)
	return false, nil
}

func (m *memConnections) PutToolList(context.Context, grn.GRN, string, int, connection.ToolList) error {
	return nil
}

func (m *memConnections) ReleaseToolRead(context.Context, grn.GRN, string, time.Time, time.Time) error {
	return nil
}

func (m *memConnections) EndInstallation(context.Context, connection.Record) error { return nil }

func (m *memConnections) WhileUnbound(ctx context.Context, _ string, do func(ctx context.Context) error) error {
	return do(ctx)
}

func (m *memConnections) Forms(context.Context) ([]connection.Form, error) { return nil, nil }

// errNoPlacement answers a cluster's placement, which only the machine
// listener reads.
var errNoPlacement = errors.New("the browser API reads no cluster's placement")

func (m *memConnections) Placement(context.Context, grn.GRN, string) (grn.GRN, bool, error) {
	return grn.GRN{}, false, errNoPlacement
}

func (m *memConnections) RecordIssue(_ context.Context, e connection.IssueEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.issued = append(m.issued, e)
	return nil
}

// tokenProvider answers every code and renewal with the one access
// token it holds.
func tokenProvider(t *testing.T, access string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": access, "expires_in": 3600,
			"refresh_token": access + "-refresh"})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestConnections_AreMadeByAnAdministratorAndNeverAnswerAToken holds
// ADR 0342 at the browser routes: a person without iam:org.update
// starts no connection; an administrator's start answers the provider's
// authorization URL, and the callback spends its state for them alone
// and redirects to the console; the list and the allow list answer no
// token; an allow list naming another organization's bot is refused;
// and a platform with no connection key answers 503.
func TestConnections_AreMadeByAnAdministratorAndNeverAnswerAToken(t *testing.T) {
	f := newFixture(t)
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	provider := tokenProvider(t, "provider-access-token")
	providers := connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
		List: []connection.Provider{{ID: "tracker", DisplayName: "Tracker", Issuer: "https://issuer.example", Authorization: provider.URL + "/authorize",
			Token: provider.URL + "/token", ClientID: "garam", ClientSecret: "deployment-secret",
			Scopes: []string{"issues:read"}, Hosts: []string{"api.tracker.example"},
			Header:     connection.Header{Name: "Authorization", Scheme: "Bearer"},
			EveryScope: true, ChosenThereForEveryone: true}}}
	f.server.WithConnections(connection.NewService(newMemConnections(),
		connection.Config{Providers: providers, Sealer: sealer, HTTPClient: provider.Client()}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionConnectionManage}, permission{userGRNOf("owner-sub"), org.ActionOrgRead})
	path := "/orgs/" + slug + "/connections"

	rec := f.do(t, "GET", "/orgs/"+slug+"/connection-providers", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []apigen.ConnectionProvider{{Id: "tracker", DisplayName: "Tracker",
		Scopes: []string{"issues:read"}, Hosts: []string{"api.tracker.example"},
		EveryScope: new(true), ChosenThereForEveryone: new(true)}},
		decodeBody[apigen.ConnectionProviderList](t, rec).Providers)
	assert.NotContains(t, rec.Body.String(), "deployment-secret")

	other := f.sessionCookieFor(t, "other-sub", "Other")
	start := `{"name":"tracker","provider":"tracker"}`
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", path, start, other).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", path, `{"name":"Tracker!","provider":"tracker"}`, owner).Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "POST", path, `{"name":"tracker","provider":"absent"}`, owner).Code)

	rec = f.do(t, "POST", path, start, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	location, err := url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
	require.NoError(t, err)
	assert.Equal(t, provider.URL+"/authorize", location.Scheme+"://"+location.Host+location.Path)
	assert.Equal(t, "S256", location.Query().Get("code_challenge_method"))
	state := location.Query().Get("state")

	callback := "/connections/callback?state=" + url.QueryEscape(state) + "&code=the-code"
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", callback, "", other).Code, "only the person who started it completes it")
	rec = f.do(t, "GET", callback, "", owner)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	assert.Equal(t, "/console/orgs/"+slug+"/connections?connection=tracker&result=connected", rec.Header().Get("Location"))
	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", callback, "", owner).Code, "a state is spent once")

	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	listed := decodeBody[apigen.ConnectionList](t, rec).Connections
	require.Len(t, listed, 1)
	assert.Equal(t, apigen.ConnectionStatusConnected, listed[0].Status)
	assert.Equal(t, userGRNOf("owner-sub").String(), listed[0].ConnectedBy)
	assert.Equal(t, apigen.ConnectionAllowList{AllBots: false, Bots: []string{}}, listed[0].AllowList)
	assert.NotContains(t, rec.Body.String(), "provider-access-token")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", path+"/tracker/allow-list",
		`{"allBots":false,"bots":["grn:globex/iam/bot/b1"]}`, owner).Code, "another organization's bot")
	rec = f.do(t, "PUT", path+"/tracker/allow-list", `{"allBots":false,"bots":["grn:`+slug+`/iam/bot/b1"]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"grn:" + slug + "/iam/bot/b1"}, decodeBody[apigen.Connection](t, rec).AllowList.Bots)
	assert.Equal(t, http.StatusNotFound, f.do(t, "PUT", path+"/absent/allow-list", `{"allBots":true,"bots":[]}`, owner).Code)

	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", path+"/tracker", "", other).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path+"/tracker", "", owner).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "DELETE", path+"/tracker", "", owner).Code)

	rec = f.do(t, "POST", path, start, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	location, err = url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
	require.NoError(t, err)
	rec = f.do(t, "GET", "/connections/callback?state="+url.QueryEscape(location.Query().Get("state"))+"&error=access_denied", "", owner)
	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/console/orgs/"+slug+"/connections?connection=tracker&result=denied", rec.Header().Get("Location"))

	rec = f.do(t, "POST", path, start, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	location, err = url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
	require.NoError(t, err)
	rec = f.do(t, "GET", "/connections/callback?state="+url.QueryEscape(location.Query().Get("state"))+
		"&code=the-code&iss="+url.QueryEscape("https://another.example"), "", owner)
	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/console/orgs/"+slug+"/connections?connection=tracker&result=failed", rec.Header().Get("Location"),
		"a redirect of another issuer connects nothing")

	f.server.WithConnections(connection.NewService(newMemConnections(), connection.Config{Providers: providers}))
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "POST", path, start, owner).Code)
}

// A deployment with no app connections configured lists none for a
// caller who may read the organization, and still refuses one who may
// not: the list is empty, not unavailable.
func TestConnections_ListNoneWhereTheDeploymentOffersNone(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionOrgRead})
	path := "/orgs/" + slug + "/connections"

	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"connections":[]}`, rec.Body.String())

	other := f.sessionCookieFor(t, "other-sub", "Other")
	assert.Equal(t, http.StatusForbidden, f.do(t, "GET", path, "", other).Code)
	// Making one still needs the deployment to offer connections.
	assert.Equal(t, http.StatusServiceUnavailable,
		f.do(t, "POST", path, `{"name":"tracker","provider":"tracker"}`, owner).Code)
}

// TestBotConnections_AreSetByAPersonWhoMayConfigureTheBot holds
// ADR-0477 decision 4: a person asks, and only one who may configure the
// bot; a bot gives itself nothing, whatever it is permitted.
func TestBotConnections_AreSetByAPersonWhoMayConfigureTheBot(t *testing.T) {
	f := newFixture(t)
	f.server.WithConnections(connection.NewService(newMemConnections(), connection.Config{}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	self := grn.New(slug, "bot", "b1")
	// Stubbed once: the bot is permitted as much as the owner is.
	f.permit(permission{userGRNOf("owner-sub"), org.ActionBotConfigure}, permission{self, org.ActionBotConfigure})
	other := f.sessionCookieFor(t, "other-sub", "Other")

	require.NoError(t, f.users.Create(testCtx(t), user.New(self, "B1")))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, f.sessions.Create(testCtx(t), token, authn.NewSession(self, time.Hour)))
	bot := &http.Cookie{Name: "garam_session", Value: token}

	base := "/orgs/" + slug + "/bots/b1"
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/connections", ""},
		{"PUT", "/connections/tracker", `{"value":"allow"}`},
		{"DELETE", "/connections/tracker", ""},
		{"GET", "/answerer", ""},
		{"PUT", "/answerer", `{"answerer":"grn:root/iam/user/owner-sub"}`},
	} {
		name := route.method + " " + route.path
		assert.Equal(t, http.StatusUnauthorized, f.do(t, route.method, base+route.path, route.body).Code, name)
		assert.Equal(t, http.StatusForbidden, f.do(t, route.method, base+route.path, route.body, other).Code, name)
		rec := f.do(t, route.method, base+route.path, route.body, bot)
		assert.Equal(t, http.StatusForbidden, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "only a person", name)
	}

	rec := f.do(t, "PUT", base+"/connections/tracker", `{"value":"sometimes"}`, owner)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

// TestConnections_MadeAgainWithMoreScopesTellWhoMayConfigureABot holds
// ADR-0477 decision 4 at the callback: who may configure a bot that has
// the connection is told, and of no other bot.
func TestConnections_MadeAgainWithMoreScopesTellWhoMayConfigureABot(t *testing.T) {
	f := newFixture(t)
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	provider := tokenProvider(t, "provider-access-token")
	providers := connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
		List: []connection.Provider{{ID: "tracker", DisplayName: "Tracker", Issuer: "https://issuer.example",
			Authorization: provider.URL + "/authorize", Token: provider.URL + "/token", ClientID: "garam",
			ClientSecret: "deployment-secret", Scopes: []string{"issues:read", "issues:write"}}}}
	store := newMemConnections()
	f.server.WithConnections(connection.NewService(store, connection.Config{Providers: providers, Sealer: sealer,
		HTTPClient: provider.Client()}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	had, other := grn.New(slug, "bot", "b1"), grn.New(slug, "bot", "b2")
	store.given = map[string][]connection.GivenBot{"tracker": {{Bot: had}, {Bot: other}}}
	f.answers(func(q policydecision.Question) (bool, error) {
		return q.Action != org.ActionBotConfigure || q.Resource == had, nil
	})
	connect := func(scopes string) {
		t.Helper()
		rec := f.do(t, "POST", "/orgs/"+slug+"/connections",
			`{"name":"tracker","provider":"tracker","scopes":`+scopes+`}`, owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		location, err := url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
		require.NoError(t, err)
		rec = f.do(t, "GET", "/connections/callback?state="+url.QueryEscape(location.Query().Get("state"))+
			"&code=the-code", "", owner)
		require.Contains(t, rec.Header().Get("Location"), "result=connected")
	}

	connect(`["issues:read"]`)
	rec := f.do(t, "PUT", "/orgs/"+slug+"/connections/tracker/allow-list", `{"allBots":true,"bots":[]}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	connect(`["issues:read"]`)
	assert.Empty(t, store.told, "a new connection and the same reach tell nobody")
	connect(`["issues:read","issues:write"]`)
	assert.Equal(t, []connection.Told{{Person: userGRNOf("owner-sub"), Bot: had}}, store.told)
}

// TestConnections_ReadTheToolsOfAServiceAsTheCallbackConnectsIt holds
// the callback to asking for the tools of a service garam calls, once
// the connection is kept.
func TestConnections_ReadTheToolsOfAServiceAsTheCallbackConnectsIt(t *testing.T) {
	f := newFixture(t)
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	provider := tokenProvider(t, "provider-access-token")
	providers := connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
		List: []connection.Provider{{ID: "tracker", DisplayName: "Tracker", Issuer: "https://issuer.example", Authorization: provider.URL + "/authorize",
			Token: provider.URL + "/token", ClientID: "garam", ClientSecret: "deployment-secret",
			MCP: &connection.MCPServer{URL: "https://mcp.tracker.example/mcp"}}}}
	store := newMemConnections()
	f.server.WithConnections(connection.NewService(store, connection.Config{Providers: providers, Sealer: sealer,
		HTTPClient: provider.Client(), Caller: struct{ connection.Caller }{}}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(permission{userGRNOf("owner-sub"), org.ActionConnectionManage})

	rec := f.do(t, "POST", "/orgs/"+slug+"/connections", `{"name":"tracker","provider":"tracker"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	location, err := url.Parse(decodeBody[apigen.ConnectionAuthorization](t, rec).AuthorizationUrl)
	require.NoError(t, err)
	assert.Empty(t, store.toolReads)
	rec = f.do(t, "GET", "/connections/callback?state="+url.QueryEscape(location.Query().Get("state"))+
		"&code=the-code&iss="+url.QueryEscape("https://issuer.example"), "", owner)
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	assert.Equal(t, "/console/orgs/"+slug+"/connections?connection=tracker&result=connected", rec.Header().Get("Location"))
	assert.Equal(t, []string{"tracker"}, store.toolReads)
}
