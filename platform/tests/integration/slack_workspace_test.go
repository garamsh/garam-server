package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// slackItself answers garam as Slack does: each code is an installation of
// the app in the workspace it was made for.
type slackItself struct {
	srv *httptest.Server

	mu        sync.Mutex
	installs  map[string]map[string]any
	asked     []url.Values
	revoked   []string
	revokeSay string
	// ended are the tokens that are good no more, by the word Slack refuses
	// each with, and away is that Slack does not answer about one.
	ended map[string]string
	away  bool
}

func newSlackItself(t *testing.T) *slackItself {
	t.Helper()
	s := &slackItself{installs: map[string]map[string]any{}, ended: map[string]string{}, revokeSay: `{"ok":true,"revoked":true}`}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /access", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		id, secret, _ := r.BasicAuth()
		code := r.PostFormValue("code")
		s.asked = append(s.asked, r.PostForm)
		answer, ok := s.installs[code]
		if id != "garam-client" || secret != "garam-secret" || !ok {
			// Slack refuses with a status of success.
			answer = map[string]any{"ok": false, "error": "invalid_code"}
		}
		delete(s.installs, code)
		_ = json.NewEncoder(w).Encode(answer)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.revoked = append(s.revoked, r.PostFormValue("token"))
		s.ended[r.PostFormValue("token")] = "token_revoked"
		_, _ = w.Write([]byte(s.revokeSay))
	})
	mux.HandleFunc("POST /auth.test", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.away {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		why := s.ended[r.PostFormValue("token")]
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": why == "", "error": why})
	})
	s.srv = httptest.NewTLSServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// installed answers the code of an installation in the workspace team, with
// whatever more Slack says of it.
func (s *slackItself) installed(team, token string, more map[string]any) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	code := fmt.Sprintf("code-%d", time.Now().UnixNano())
	answer := map[string]any{"ok": true, "access_token": token, "token_type": "bot", "scope": "chat:write,channels:read",
		"bot_user_id": "U" + team, "app_id": "A1", "team": map[string]any{"id": team, "name": "Space " + team},
		"enterprise": nil, "is_enterprise_install": false}
	for field, value := range more {
		answer[field] = value
	}
	s.installs[code] = answer
	return code
}

type slackStack struct {
	pool        *pgxpool.Pool
	slack       *slackItself
	connections *connection.Service
	// cfg is what connections is made with.
	cfg    connection.Config
	events *slackapp.Service
	came   *[]string
	logs   *bytes.Buffer
	now    time.Time
	acme   grn.GRN
	globex grn.GRN
	ada    grn.GRN
}

func newSlackStack(t *testing.T) *slackStack {
	t.Helper()
	createOrgs(t, pool(t), "slackacme", "slackglobex")
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	key := make([]byte, ca.KeySize)
	_, err := rand.Read(key)
	require.NoError(t, err)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	s := &slackStack{pool: p, slack: newSlackItself(t), came: &[]string{}, logs: &bytes.Buffer{}, now: time.Now(),
		acme: orgRootGRN("slackacme"), globex: orgRootGRN("slackglobex"), ada: grn.New(grn.RootOwner, "user", "ada")}
	s.cfg = connection.Config{
		Providers: connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
			List: []connection.Provider{{ID: "slack", DisplayName: "Slack", Authorization: s.slack.srv.URL + "/authorize",
				Token: s.slack.srv.URL + "/access", Revocation: s.slack.srv.URL + "/revoke", ClientID: "garam-client", ClientSecret: "garam-secret",
				Scopes: []string{"channels:read", "chat:write"}, SlackApp: &connection.SlackApp{ID: "A1", SigningSecrets: [][]byte{[]byte("signing")}}}}},
		Sealer: sealer, HTTPClient: s.slack.srv.Client(), Now: func() time.Time { return s.now },
		Logger: slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	s.connections = connection.NewService(connectionpg.New(p), s.cfg)
	s.events = slackapp.NewService(slackapp.Config{App: slackapp.App{ID: "A1"}, Store: slackpg.New(p, connectionpg.EndByItself),
		Count: func(_, cameTo string) { *s.came = append(*s.came, cameTo) }})
	return s
}

// install is a whole connecting of Slack for org by ada, past her consent.
func (s *slackStack) install(t *testing.T, org grn.GRN, name, code string) (connection.Exchanged, connection.Record, error) {
	t.Helper()
	ctx := t.Context()
	location, err := s.connections.Start(ctx, org, s.ada, name, "slack", nil)
	require.NoError(t, err)
	u, err := url.Parse(location)
	require.NoError(t, err)
	flow, err := s.connections.Take(ctx, s.ada, u.Query().Get("state"))
	require.NoError(t, err)
	exchanged, err := s.connections.Exchange(ctx, flow, u.Query().Get("state"), code, "")
	if err != nil {
		return exchanged, connection.Record{}, err
	}
	kept, err := s.connections.Keep(ctx, exchanged)
	if err == nil {
		err = s.connections.Stands(ctx, exchanged, kept)
	}
	return exchanged, kept, err
}

// A token that ended before there was a connection for the event of it to
// end leaves none that reads as connected.
func TestSlack_ATokenThatEndedMeanwhileIsNoConnection(t *testing.T) {
	t.Run("the app was removed", func(t *testing.T) {
		s := newSlackStack(t)
		code := s.slack.installed("T1", "token-1", nil)
		s.slack.ended["token-1"] = "account_inactive"
		_, _, err := s.install(t, s.acme, "slack", code)
		require.ErrorIs(t, err, connection.ErrProviderRefused)
		assert.Empty(t, s.names(t, s.acme))
		assert.Equal(t, []string{"garam"}, texts(t, s.pool, `SELECT actor_kind FROM org_changes ORDER BY id DESC LIMIT 1`), "its end is garam's own act")
	})
	t.Run("another connection's was revoked", func(t *testing.T) {
		s := newSlackStack(t)
		ctx := t.Context()
		// Slack gives one workspace one token, whoever installs the app.
		_, _, err := s.install(t, s.globex, "slack", s.slack.installed("T1", "token-of-T1", nil))
		require.NoError(t, err)
		location, err := s.connections.Start(ctx, s.acme, s.ada, "slack", "slack", nil)
		require.NoError(t, err)
		u, err := url.Parse(location)
		require.NoError(t, err)
		flow, err := s.connections.Take(ctx, s.ada, u.Query().Get("state"))
		require.NoError(t, err)
		exchanged, err := s.connections.Exchange(ctx, flow, u.Query().Get("state"), s.slack.installed("T1", "token-of-T1", nil), "")
		require.NoError(t, err)

		require.NoError(t, s.connections.Disconnect(ctx, s.globex, "slack", s.ada))
		require.Equal(t, []string{"token-of-T1"}, s.slack.revoked)
		kept, err := s.connections.Keep(ctx, exchanged)
		require.NoError(t, err)
		require.ErrorIs(t, s.connections.Stands(ctx, exchanged, kept), connection.ErrProviderRefused)
		assert.Empty(t, s.names(t, s.acme))
	})
	t.Run("one installed again since stands", func(t *testing.T) {
		s := newSlackStack(t)
		first, kept, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token-1", nil))
		require.NoError(t, err)
		s.now = s.now.Add(time.Minute)
		_, _, err = s.install(t, s.acme, "slack", s.slack.installed("T1", "token-2", nil))
		require.NoError(t, err)
		s.slack.ended["token-1"] = "token_revoked"
		require.ErrorIs(t, s.connections.Stands(t.Context(), first, kept), connection.ErrProviderRefused)
		assert.Equal(t, []string{"slack"}, s.names(t, s.acme))
	})
	t.Run("where Slack does not answer it stands", func(t *testing.T) {
		s := newSlackStack(t)
		s.slack.away = true
		_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token-1", nil))
		require.NoError(t, err)
		assert.Equal(t, []string{"slack"}, s.names(t, s.acme))
	})
}

func (s *slackStack) names(t *testing.T, org grn.GRN) []string {
	t.Helper()
	held, err := s.connections.List(t.Context(), org)
	require.NoError(t, err)
	names := []string{}
	for _, c := range held {
		names = append(names, c.Name)
	}
	return names
}

// member makes who a member of org and, where slackUser is one, links it.
func (s *slackStack) member(t *testing.T, org grn.GRN, name, team, slackUser string) grn.GRN {
	t.Helper()
	who := grn.New(grn.RootOwner, "user", name)
	execSQL(t, s.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, $2, now(), now()) ON CONFLICT DO NOTHING`, who.String(), name)
	execSQL(t, s.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, org.String(), who.String())
	if slackUser != "" {
		execSQL(t, s.pool, `INSERT INTO slack_people (team_id, slack_user, org_grn, user_grn, linked_at) VALUES ($1, $2, $3, $4, $5)`,
			team, slackUser, org.String(), who.String(), s.now)
	}
	return who
}

func (s *slackStack) linked(t *testing.T) []string {
	t.Helper()
	return texts(t, s.pool, `SELECT slack_user FROM slack_people ORDER BY slack_user`)
}

func texts(t *testing.T, p *pgxpool.Pool, query string, args ...any) []string {
	t.Helper()
	rows, err := p.Query(context.Background(), query, args...)
	require.NoError(t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var one string
		require.NoError(t, rows.Scan(&one))
		out = append(out, one)
	}
	require.NoError(t, rows.Err())
	return out
}

func slackEvent(id, team string, at time.Time, event string) []byte {
	return []byte(fmt.Sprintf(`{"type":"event_callback","api_app_id":"A1","event_id":%q,"event_time":%d,"team_id":%q,
		"authorizations":[{"team_id":%q}],"is_ext_shared_channel":false,"event":%s}`, id, at.Unix(), team, team, event))
}

// A workspace is of one organization's one connection (ADR-0478 decision
// 1), and only a token of a workspace no connection is of is revoked.
func TestSlack_AWorkspaceIsOfOneConnection(t *testing.T) {
	s := newSlackStack(t)

	_, kept, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token-1", nil))
	require.NoError(t, err)
	assert.Equal(t, "Space T1", kept.Account)
	assert.Equal(t, []string{"chat:write", "channels:read"}, kept.Scopes)
	assert.Empty(t, s.slack.asked[0].Get("code_verifier"), "Slack refuses a verifier of an app that did not turn PKCE on")

	exchanged, _, err := s.install(t, s.globex, "slack", s.slack.installed("T1", "token-2", nil))
	require.ErrorIs(t, err, connection.ErrWorkspaceTaken)
	s.connections.Discard(t.Context(), exchanged, err)
	assert.Empty(t, s.names(t, s.globex))
	assert.Equal(t, []string{"slack"}, s.names(t, s.acme), "the first organization's stands")
	assert.Empty(t, s.slack.revoked, "a token of a workspace that is connected is not revoked")

	_, err = s.connections.Start(t.Context(), s.acme, s.ada, "slack-two", "slack", nil)
	require.ErrorIs(t, err, connection.ErrSlackConnected, "one organization, one workspace")

	exchanged, _, err = s.install(t, s.acme, "slack", s.slack.installed("T2", "token-3", nil))
	require.ErrorIs(t, err, connection.ErrOtherWorkspace)
	s.connections.Discard(t.Context(), exchanged, err)
	assert.Equal(t, []string{"T1"}, texts(t, s.pool, `SELECT team_id FROM slack_workspaces`))
	assert.Equal(t, []string{"token-3"}, s.slack.revoked, "no connection is of the other workspace")

	s.member(t, s.acme, "bob", "T1", "U1")
	_, _, err = s.install(t, s.acme, "slack", s.slack.installed("T1", "token-4", nil))
	require.NoError(t, err)
	assert.Equal(t, []string{"U1"}, s.linked(t), "connecting the same workspace again keeps its members linked")

	require.NoError(t, s.connections.Disconnect(t.Context(), s.acme, "slack", s.ada))
	assert.Equal(t, []string{"token-3", "token-4"}, s.slack.revoked)
	assert.Empty(t, s.linked(t))
	_, _, err = s.install(t, s.globex, "slack", s.slack.installed("T1", "token-5", nil))
	require.NoError(t, err, "a workspace whose connection ended is anybody's")
}

func TestSlack_WhatSlackAnswersThatIsNoConnection(t *testing.T) {
	s := newSlackStack(t)
	for name, c := range map[string]struct {
		more map[string]any
		want error
	}{
		"an installation over an organization": {map[string]any{"is_enterprise_install": true}, connection.ErrEnterprise},
		"one of no workspace":                  {map[string]any{"team": nil}, connection.ErrEnterprise},
		"another app's token":                  {map[string]any{"app_id": "A2"}, connection.ErrProviderUnavailable},
		"a person's token":                     {map[string]any{"token_type": "user"}, connection.ErrProviderUnavailable},
		"no user of the app's own":             {map[string]any{"bot_user_id": ""}, connection.ErrProviderUnavailable},
		"a refusal":                            {map[string]any{"ok": false}, connection.ErrProviderRefused},
	} {
		_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token", c.more))
		require.ErrorIs(t, err, c.want, name)
		assert.Empty(t, s.names(t, s.acme), name)
		assert.Empty(t, s.slack.revoked, name)
	}
	for name, more := range map[string]map[string]any{"a token that ends by itself": {"expires_in": 43200}, "one that is renewed": {"refresh_token": "xoxe-1"}} {
		_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token", more))
		require.ErrorContains(t, err, "set to rotate its tokens", name)
		assert.Empty(t, s.names(t, s.acme), name)
	}
}

// What Slack says ended ends, once, and by garam's own act.
func TestSlack_AnEventEndsWhatItSays(t *testing.T) {
	s := newSlackStack(t)
	ctx := t.Context()
	connect := func() {
		_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token", nil))
		require.NoError(t, err)
	}
	connect()
	later := s.now.Add(time.Minute)
	const uninstalled = `{"type":"app_uninstalled"}`

	_, err := s.events.Take(ctx, slackEvent("Ev0", "T1", s.now.Add(-time.Minute), uninstalled))
	require.NoError(t, err)
	assert.Equal(t, []string{"slack"}, s.names(t, s.acme), "an event of an earlier installation ends nothing")

	s.member(t, s.acme, "bob", "T1", "U1")
	s.member(t, s.acme, "cho", "T1", "U2")
	_, err = s.events.Take(ctx, slackEvent("Ev1", "T1", later, `{"type":"tokens_revoked","tokens":{"oauth":["U1","U9"]}}`))
	require.NoError(t, err)
	assert.Equal(t, []string{"U2"}, s.linked(t))
	assert.Equal(t, []string{"slack"}, s.names(t, s.acme))

	_, err = s.events.Take(ctx, slackEvent("Ev2", "T1", later, `{"type":"tokens_revoked","tokens":{"oauth":[],"bot":["UT1"]}}`))
	require.NoError(t, err)
	assert.Empty(t, s.names(t, s.acme), "the app's own token is the connection's")
	assert.Empty(t, s.linked(t))
	assert.Empty(t, s.slack.revoked, "Slack ended the token itself")

	// The same event again, for a workspace connected since.
	connect()
	for range 4 {
		_, err = s.events.Take(ctx, slackEvent("Ev2", "T1", later, uninstalled))
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"slack"}, s.names(t, s.acme), "an event taken once changes nothing again")
	_, err = s.events.Take(ctx, slackEvent("Ev3", "T1", later, uninstalled))
	require.NoError(t, err)
	assert.Empty(t, s.names(t, s.acme))

	assert.Equal(t, []string{"nothing", "unlinked", "ended", "nothing", "nothing", "nothing", "nothing", "ended"}, *s.came)
	assert.Equal(t, []string{"connected", "disconnected", "connected", "disconnected"},
		texts(t, s.pool, `SELECT event FROM audit_connection_events WHERE org_grn = $1 ORDER BY id`, s.acme.String()))
	assert.Equal(t, []string{"slack_unlinked bob garam", "slack_unlinked cho garam"},
		texts(t, s.pool, `SELECT event || ' ' || substring(item FROM '[^/]*$') || ' ' || actor_kind FROM org_changes
			WHERE org_grn = $1 AND event = 'slack_unlinked' ORDER BY id`, s.acme.String()))
}

// A message is sorted by who wrote it in whose workspace, and nothing of it
// is kept (ADR-0478 decision 6).
func TestSlack_AMessageLeavesNothing(t *testing.T) {
	s := newSlackStack(t)
	ctx := t.Context()
	_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token", nil))
	require.NoError(t, err)
	s.member(t, s.acme, "bob", "T1", "U1")
	const said = "the quarterly figures"
	for _, c := range []struct{ id, user, text, want string }{
		{"Ev1", "U1", "<@UT1> " + said, slackapp.CameToMemberCall},
		{"Ev2", "U2", "<@UT1> " + said, slackapp.CameToOtherCall},
		{"Ev3", "U1", said, slackapp.CameToNothing},
	} {
		*s.came = nil
		_, err := s.events.Take(ctx, slackEvent(c.id, "T1", s.now, fmt.Sprintf(
			`{"type":"message","channel":"C1","team":"T1","user":%q,"text":%q,"ts":"1.1"}`, c.user, c.text)))
		require.NoError(t, err)
		assert.Equal(t, []string{c.want}, *s.came, c.id)
	}
	assert.Empty(t, texts(t, s.pool, `SELECT event_id FROM slack_events`))
	assert.NotContains(t, s.logs.String(), said)
}

// Whoever leaves or is suspended is linked no more.
func TestSlack_ALinkEndsWithTheMembership(t *testing.T) {
	s := newSlackStack(t)
	_, _, err := s.install(t, s.acme, "slack", s.slack.installed("T1", "token", nil))
	require.NoError(t, err)
	bob, cho := s.member(t, s.acme, "bob", "T1", "U1"), s.member(t, s.acme, "cho", "T1", "U2")
	s.member(t, s.acme, "dan", "T1", "U3")

	ctx := orgchange.ByGaram(t.Context())
	_, err = s.pool.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, bob.String())
	require.NoError(t, err)
	assert.Equal(t, []string{"U2", "U3"}, s.linked(t))
	_, err = s.pool.Exec(ctx, `DELETE FROM org_members WHERE user_grn = $1`, cho.String())
	require.NoError(t, err)
	assert.Equal(t, []string{"U3"}, s.linked(t))

	require.NoError(t, deleteOrg(ctx, orgpg.New(s.pool), s.acme), "an organization goes with its workspace")
	assert.Empty(t, texts(t, s.pool, `SELECT team_id FROM slack_workspaces`))
	assert.False(t, strings.Contains(s.logs.String(), "token"), "no token is logged")
}
