package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

// oauthProvider is a fake OAuth provider: it registers clients (RFC
// 7591), takes a code with its PKCE verifier, renews by a refresh token
// it rotates on every use, and revokes. It remembers every secret it
// handed out, so a test can look for them where none may be.
type oauthProvider struct {
	srv *httptest.Server

	mu        sync.Mutex
	clients   map[string]string // client id to secret
	codes     map[string]string // code to its PKCE challenge
	refresh   map[string]bool   // the refresh tokens it renews by now
	renewals  int
	refuse    bool     // refuse every renewal as invalid_grant
	down      bool     // answer every renewal 503
	silent    []string // hold the revocation of these tokens until the caller leaves
	revoked   []string
	secrets   []string
	meanwhile func() // while a token is asked for, where set
	expiresIn int
	resources []string       // the `resource` of each token request
	extra     map[string]any // further members of each token answer
	renewing  func()         // run as a renewal is asked for
}

func newOAuthProvider(t *testing.T) *oauthProvider {
	t.Helper()
	p := &oauthProvider{clients: map[string]string{"garam-client": "deployment-secret-" + randomHex(t)},
		codes: map[string]string{}, refresh: map[string]bool{}, expiresIn: 3600}
	p.secrets = append(p.secrets, p.clients["garam-client"])
	mux := http.NewServeMux()
	mux.HandleFunc("POST /register", p.register)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("POST /revoke", p.revoke)
	p.srv = httptest.NewTLSServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func randomHex(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return hex.EncodeToString(b)
}

// provider is the provider as the deployment names it: with the
// deployment's client, or with only the registration endpoint.
func (p *oauthProvider) provider(id string, registered bool) connection.Provider {
	out := connection.Provider{ID: id, DisplayName: "Tracker", Authorization: p.srv.URL + "/authorize",
		Token: p.srv.URL + "/token", Revocation: p.srv.URL + "/revoke", Scopes: []string{"issues:read"},
		Hosts: []string{"api.tracker.example"}, Header: connection.Header{Name: "Authorization", Scheme: "Bearer"}}
	if registered {
		out.Registration = p.srv.URL + "/register"
	} else {
		out.ClientID, out.ClientSecret = "garam-client", p.clients["garam-client"]
	}
	return out
}

func (p *oauthProvider) register(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id, secret := fmt.Sprintf("registered-%d", len(p.clients)), "registered-secret-"+fmt.Sprint(time.Now().UnixNano())
	p.clients[id] = secret
	p.secrets = append(p.secrets, secret)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"client_id": id, "client_secret": secret})
}

// consent is the person signing in at the authorization URL: it checks
// what garam asked for and answers the code the browser carries back.
func (p *oauthProvider) consent(t *testing.T, authorizationURL string) (state, code string) {
	t.Helper()
	u, err := url.Parse(authorizationURL)
	require.NoError(t, err)
	q := u.Query()
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "code", q.Get("response_type"))
	_, known := p.clients[q.Get("client_id")]
	require.True(t, known, "the authorization URL names a client the provider holds")
	p.mu.Lock()
	defer p.mu.Unlock()
	code = "code-" + fmt.Sprint(time.Now().UnixNano())
	p.codes[code] = q.Get("code_challenge")
	p.secrets = append(p.secrets, code)
	return q.Get("state"), code
}

func (p *oauthProvider) token(w http.ResponseWriter, r *http.Request) {
	if p.meanwhile != nil {
		p.meanwhile()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	id, secret, ok := r.BasicAuth()
	if ok {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	}
	if !ok || p.clients[id] != secret {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		return
	}
	p.resources = append(p.resources, r.PostFormValue("resource"))
	switch r.PostFormValue("grant_type") {
	case "authorization_code":
		challenge, ok := p.codes[r.PostFormValue("code")]
		sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		p.secrets = append(p.secrets, r.PostFormValue("code_verifier"))
		delete(p.codes, r.PostFormValue("code"))
	case "refresh_token":
		if p.renewing != nil {
			p.renewing()
		}
		switch {
		case p.down:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case p.refuse || !p.refresh[r.PostFormValue("refresh_token")]:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		delete(p.refresh, r.PostFormValue("refresh_token"))
		p.renewals++
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	access, refresh := fmt.Sprintf("access-%d", time.Now().UnixNano()), fmt.Sprintf("refresh-%d", time.Now().UnixNano())
	p.refresh[refresh] = true
	p.secrets = append(p.secrets, access, refresh)
	w.Header().Set("Content-Type", "application/json")
	answer := map[string]any{"access_token": access, "token_type": "Bearer",
		"expires_in": p.expiresIn, "refresh_token": refresh, "scope": "issues:read issues:write"}
	maps.Copy(answer, p.extra)
	_ = json.NewEncoder(w).Encode(answer)
}

func (p *oauthProvider) revoke(_ http.ResponseWriter, r *http.Request) {
	token := r.PostFormValue("token")
	p.mu.Lock()
	silent := slices.Contains(p.silent, token)
	p.mu.Unlock()
	if silent {
		<-r.Context().Done()
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revoked = append(p.revoked, r.PostFormValue("token"))
}

// connectionStack is the service over the Postgres store, its clock
// moved by the test and its log kept.
type connectionStack struct {
	pool     *pgxpool.Pool
	service  *connection.Service
	provider *oauthProvider
	logs     *bytes.Buffer
	now      time.Time
	acme     grn.GRN
	globex   grn.GRN
	ada      grn.GRN
}

func newConnectionStack(t *testing.T) *connectionStack {
	t.Helper()
	p := pool(t)
	createOrgs(t, p, "connacme", "connglobex")
	return connectionStackOver(t, p, orgRootGRN("connacme"), orgRootGRN("connglobex"))
}

// connectionStackOver is newConnectionStack over organizations p holds.
func connectionStackOver(t *testing.T, p *pgxpool.Pool, acme, globex grn.GRN) *connectionStack {
	t.Helper()
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	s := &connectionStack{pool: p, provider: newOAuthProvider(t), logs: &bytes.Buffer{}, now: time.Now(),
		acme: acme, globex: globex, ada: grn.New(grn.RootOwner, "user", "ada")}
	s.service = connection.NewService(connectionpg.New(p), connection.Config{
		Providers: connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
			List: []connection.Provider{s.provider.provider("tracker", false), s.provider.provider("dynamic", true)}},
		Sealer:     sealer,
		Switches:   botrecordpg.New(p),
		HTTPClient: s.provider.srv.Client(),
		Logger:     slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:        func() time.Time { return s.now },
	})
	return s
}

// finish exchanges the code of flow and keeps what it gave.
func (s *connectionStack) finish(ctx context.Context, flow connection.Flow, state, code string) (connection.Record, error) {
	return finishConnecting(ctx, s.service, flow, state, code, "")
}

// finishConnecting does what the callback does past its authorization.
func finishConnecting(ctx context.Context, service *connection.Service, flow connection.Flow, state, code, iss string) (connection.Record, error) {
	exchanged, err := service.Exchange(ctx, flow, state, code, iss)
	if err != nil {
		return connection.Record{}, err
	}
	kept, err := service.Keep(ctx, exchanged)
	if err == nil {
		service.ReadAsConnected(ctx, kept)
	}
	return kept, err
}

// connect runs a whole connecting flow for ada: start, the person's
// consent at the provider, and the callback.
func (s *connectionStack) connect(t *testing.T, name, provider string) connection.Record {
	t.Helper()
	ctx := context.Background()
	location, err := s.service.Start(ctx, s.acme, s.ada, name, provider, nil)
	require.NoError(t, err)
	state, code := s.provider.consent(t, location)
	flow, err := s.service.Take(ctx, s.ada, state)
	require.NoError(t, err)
	rec, err := s.finish(ctx, flow, state, code)
	require.NoError(t, err)
	return rec
}

// give gives each bot the connection, which its allow list must have.
func (s *connectionStack) give(t *testing.T, name string, bots ...grn.GRN) {
	t.Helper()
	for _, b := range bots {
		_, err := s.service.SetBotConnection(context.Background(), s.acme, name, b, connection.ValueAllow, s.ada)
		require.NoError(t, err)
	}
}

// TestConnection_ConnectsRenewsAndIssuesOnlyToAnAllowedBot holds ADR
// 0342 against Postgres and a provider: a connection is made by the
// code with PKCE, by the deployment's client and by one registered for
// it; its state is spent once and only by the person who started it; an
// access token lapsing within a minute is renewed with the rotated
// refresh token; no bot is allowed until named, a bot of another
// organization never is, and every change is an audit event.
func TestConnection_ConnectsRenewsAndIssuesOnlyToAnAllowedBot(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	bots := botpg.NewExecutionStore(s.pool)
	allowed, other := seedBot(t, bots, s.acme), seedBot(t, bots, s.acme)
	foreign := seedBot(t, bots, s.globex)

	location, err := s.service.Start(ctx, s.acme, s.ada, "tracker", "tracker", nil)
	require.NoError(t, err)
	state, code := s.provider.consent(t, location)
	_, err = s.service.Take(ctx, grn.New(grn.RootOwner, "user", "bob"), state)
	assert.ErrorIs(t, err, connection.ErrFlowNotLive, "only the person who started a flow completes it")
	flow, err := s.service.Take(ctx, s.ada, state)
	require.NoError(t, err)
	_, err = s.service.Take(ctx, s.ada, state)
	assert.ErrorIs(t, err, connection.ErrFlowNotLive, "a flow is spent once")
	rec, err := s.finish(ctx, flow, state, code)
	require.NoError(t, err)
	assert.Equal(t, []string{"issues:read", "issues:write"}, rec.Scopes, "the scopes are those the provider granted")

	listed, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, connection.StatusConnected, listed[0].Status)
	assert.Equal(t, s.ada.String(), listed[0].ConnectedBy)
	assert.False(t, listed[0].AllowList.All)
	assert.Empty(t, listed[0].AllowList.Bots, "a new connection allows no bot")

	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", allowed)
	assert.ErrorIs(t, err, connection.ErrNotAllowed)
	_, err = s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{foreign}}, s.ada)
	assert.ErrorIs(t, err, connection.ErrAllowList, "a bot of another organization is not allowed")
	_, err = s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{Bots: []grn.GRN{allowed}}, s.ada)
	require.NoError(t, err)

	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", allowed)
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a listed bot that was not given the connection is refused")
	s.give(t, "tracker", allowed)

	first, err := s.service.AccessTokenFor(ctx, s.acme, "tracker", allowed)
	require.NoError(t, err)
	assert.Equal(t, []string{"api.tracker.example"}, first.Hosts)
	assert.Equal(t, connection.Header{Name: "Authorization", Scheme: "Bearer"}, first.Header)
	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", other)
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "a bot the list does not name is refused")
	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", foreign)
	assert.ErrorIs(t, err, connection.ErrNotAllowed, "another organization's bot is refused")
	_, err = s.service.AccessTokenFor(ctx, s.acme, "absent", allowed)
	assert.ErrorIs(t, err, connection.ErrNotFound)

	again, err := s.service.AccessToken(ctx, s.acme, "tracker")
	require.NoError(t, err)
	assert.Equal(t, first.AccessToken, again.AccessToken, "a token that outlives a minute is not renewed")
	assert.Equal(t, 0, s.provider.renewals)

	s.now = s.now.Add(time.Hour)
	renewed, err := s.service.AccessTokenFor(ctx, s.acme, "tracker", allowed)
	require.NoError(t, err)
	assert.NotEqual(t, first.AccessToken, renewed.AccessToken)
	assert.Equal(t, 1, s.provider.renewals)
	s.now = s.now.Add(time.Hour)
	_, err = s.service.AccessToken(ctx, s.acme, "tracker")
	require.NoError(t, err, "the second renewal goes by the refresh token the first rotated to")
	assert.Equal(t, 2, s.provider.renewals)

	_, err = s.service.SetAllowList(ctx, s.acme, "tracker", connection.AllowList{All: true}, s.ada)
	require.NoError(t, err)
	s.give(t, "tracker", other)
	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", other)
	assert.NoError(t, err, "every bot of the organization, where the list says all")

	dynamic := s.connect(t, "dynamic", "dynamic")
	assert.Equal(t, "dynamic", dynamic.Provider)
	_, err = s.service.AccessToken(ctx, s.acme, "dynamic")
	require.NoError(t, err, "a connection with a client registered for it is made and used")
	_, err = s.service.Start(ctx, s.acme, s.ada, "dynamic", "tracker", nil)
	assert.ErrorIs(t, err, connection.ErrProviderMismatch, "a name is connected again with its own provider only")

	require.NoError(t, s.service.Disconnect(ctx, s.acme, "dynamic", s.ada))
	assert.Len(t, s.provider.revoked, 1, "disconnecting asks the provider to revoke")
	assert.ErrorIs(t, s.service.Disconnect(ctx, s.acme, "dynamic", s.ada), connection.ErrNotFound)

	var events []string
	rows, err := s.pool.Query(ctx, `SELECT event FROM audit_connection_events WHERE org_grn = $1 ORDER BY id`, s.acme.String())
	require.NoError(t, err)
	for rows.Next() {
		var e string
		require.NoError(t, rows.Scan(&e))
		events = append(events, e)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"connected", "allow_list_changed", "allow_list_changed", "connected", "disconnected"}, events)
}

// TestConnection_DisconnectingAllAsksEachProviderAndWaitsForNone holds
// what a deleted organization does with its connections (ADR-0422): each
// is revoked, more than are asked at once and never answered keep none
// from being asked, and another organization's stays.
func TestConnection_DisconnectingAllAsksEachProviderAndWaitsForNone(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	refresh := func() string { return s.provider.secrets[len(s.provider.secrets)-1] }
	for i := range 9 {
		s.connect(t, fmt.Sprint("silent-", i), "tracker")
		s.provider.silent = append(s.provider.silent, refresh())
	}
	s.connect(t, "tracked", "tracker")
	answered := []string{refresh()}
	s.connect(t, "with-a-client", "dynamic")
	answered = append(answered, refresh())
	acme := s.acme
	s.acme = s.globex
	s.connect(t, "theirs", "tracker")

	started := time.Now()
	require.NoError(t, s.service.DisconnectAll(ctx, acme, s.ada))

	assert.Less(t, time.Since(started), 10*time.Second)
	assert.ElementsMatch(t, answered, s.provider.revoked)
	held, err := s.service.List(ctx, acme)
	require.NoError(t, err)
	assert.Empty(t, held)
	held, err = s.service.List(ctx, s.globex)
	require.NoError(t, err)
	assert.Len(t, held, 1)
	assert.Contains(t, s.logs.String(), "app connection revocation failed")
}

// TestConnection_OneThatIsRefusedIsGivenBack holds that the tokens of a
// connection finished while its organization is being deleted are revoked
// and none is kept.
func TestConnection_OneThatIsRefusedIsGivenBack(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	started, err := s.service.Start(ctx, s.acme, s.ada, "late", "tracker", nil)
	require.NoError(t, err)
	state, code := s.provider.consent(t, started)
	flow, err := s.service.Take(ctx, s.ada, state)
	require.NoError(t, err)
	reach, err := orgpg.New(s.pool).DeletionReach(ctx, s.acme)
	require.NoError(t, err)
	require.NoError(t, orgpg.New(s.pool).BeginDeletion(ctx, s.acme, org.Confirm(reach, nil)))

	_, err = s.finish(ctx, flow, state, code)

	assert.ErrorIs(t, err, pgxerr.ErrOrgDeleting)
	assert.Equal(t, []string{s.provider.secrets[len(s.provider.secrets)-1]}, s.provider.revoked)
	held, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Empty(t, held)
}

// TestConnection_OnePastTheBoundRevokesNothing holds that a connection
// refused for how many the organization has asks the provider nothing,
// which could end one that is there.
func TestConnection_OnePastTheBoundRevokesNothing(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	started, err := s.service.Start(ctx, s.acme, s.ada, "late", "tracker", nil)
	require.NoError(t, err)
	state, code := s.provider.consent(t, started)
	flow, err := s.service.Take(ctx, s.ada, state)
	require.NoError(t, err)
	for i := range connection.MaxConnections {
		_, err := connectionpg.New(s.pool).Connect(ctx, connection.Record{Org: s.acme, Name: fmt.Sprint("held-", i),
			Provider: "tracker", ConnectedBy: s.ada.String(), ConnectedAt: time.Now().UTC(), Status: connection.StatusConnected},
			connection.Sealed{AccessToken: []byte("sealed")})
		require.NoError(t, err)
	}

	_, err = s.finish(ctx, flow, state, code)

	assert.ErrorIs(t, err, connection.ErrTooManyConnections)
	assert.Empty(t, s.provider.revoked)
}

// TestConnection_ARefusedRenewalNeedsConnectingAgain holds ADR 0342
// decision 5: a provider that cannot be reached refuses one request and
// changes nothing; one that refuses the renewal marks the connection
// reconnect_needed, records it, and issues nothing more without asking
// it again, until a person connects it again.
func TestConnection_ARefusedRenewalNeedsConnectingAgain(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	s.connect(t, "tracker", "tracker")
	s.now = s.now.Add(2 * time.Hour)

	s.provider.down = true
	_, err := s.service.AccessToken(ctx, s.acme, "tracker")
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	listed, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Equal(t, connection.StatusConnected, listed[0].Status, "an unreachable provider changes nothing")

	s.provider.down, s.provider.refuse = false, true
	_, err = s.service.AccessToken(ctx, s.acme, "tracker")
	assert.ErrorIs(t, err, connection.ErrReconnectNeeded)
	listed, err = s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Equal(t, connection.StatusReconnectNeeded, listed[0].Status)
	assert.Equal(t, 1, countRows(t, s.pool, `SELECT count(*) FROM audit_connection_events WHERE event = 'reconnect_needed' AND actor IS NULL`))

	s.provider.refuse = false
	_, err = s.service.AccessToken(ctx, s.acme, "tracker")
	assert.ErrorIs(t, err, connection.ErrReconnectNeeded, "nothing is issued until a person connects it again")
	assert.Equal(t, 0, s.provider.renewals)

	s.connect(t, "tracker", "tracker")
	_, err = s.service.AccessToken(ctx, s.acme, "tracker")
	assert.NoError(t, err, "connecting it again issues again")
	assert.Equal(t, 1, countRows(t, s.pool, `SELECT count(*) FROM audit_connection_events WHERE event = 'reconnected'`))
}

// TestConnection_NoTokenIsKeptOrLoggedInTheClear holds ADR 0342
// decision 4: after connecting by both kinds of client, renewing,
// a refused renewal and a disconnection, no token, code, verifier or
// client secret the provider handed out is in any row of the
// connection tables or in any log line, and a sealed token moved to
// another connection's row does not open there.
func TestConnection_NoTokenIsKeptOrLoggedInTheClear(t *testing.T) {
	ctx := context.Background()
	s := newConnectionStack(t)
	s.connect(t, "tracker", "tracker")
	s.connect(t, "dynamic", "dynamic")
	location, err := s.service.Start(ctx, s.acme, s.ada, "pending", "tracker", nil)
	require.NoError(t, err)
	state, _ := s.provider.consent(t, location)
	s.now = s.now.Add(2 * time.Hour)
	_, err = s.service.AccessToken(ctx, s.acme, "tracker")
	require.NoError(t, err)
	s.provider.refuse = true
	_, err = s.service.AccessToken(ctx, s.acme, "dynamic")
	require.ErrorIs(t, err, connection.ErrReconnectNeeded)

	var held strings.Builder
	for _, table := range []string{"connections", "connection_flows", "connection_allowed_bots", "audit_connection_events"} {
		rows, err := s.pool.Query(ctx, `SELECT t::text FROM `+table+` t`)
		require.NoError(t, err)
		for rows.Next() {
			var row string
			require.NoError(t, rows.Scan(&row))
			held.WriteString(row + "\n")
		}
		require.NoError(t, rows.Err())
	}
	require.NotEmpty(t, s.provider.secrets)
	require.Contains(t, held.String(), "connacme", "the rows were read")
	for _, secret := range append(s.provider.secrets, state) {
		assert.NotContains(t, held.String(), secret, "a row holds a secret in the clear")
		assert.NotContains(t, held.String(), hex.EncodeToString([]byte(secret)), "a row holds a secret in the clear")
		assert.NotContains(t, s.logs.String(), secret, "a log line holds a secret")
	}
	assert.Contains(t, s.logs.String(), "renewal refused", "the refusal was logged")

	_, err = s.pool.Exec(ctx, `UPDATE connections SET sealed_access_token =
		(SELECT sealed_access_token FROM connections WHERE name = 'tracker'), status = 'connected'
		WHERE name = 'dynamic'`)
	require.NoError(t, err)
	s.now = time.Now()
	_, err = s.service.AccessToken(ctx, s.acme, "dynamic")
	assert.Error(t, err, "a sealed token does not open on another connection's row")
}
