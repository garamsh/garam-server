package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackpg "github.com/garamsh/garam-server/platform/internal/slackapp/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// slackSignIn is Slack's sign-in: it answers a code with the word of who
// signed in, and a person's name.
type slackSignIn struct {
	srv   *httptest.Server
	key   *rsa.PrivateKey
	codes map[string]map[string]any
	// say is what it answers of a person, by the token it was asked with.
	say func(token, user string) map[string]any
	// meanwhile is done as Slack is asked who signed in.
	meanwhile func()
}

func newSlackSignIn(t *testing.T) *slackSignIn {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	s := &slackSignIn{key: key, codes: map[string]map[string]any{}, say: func(_, user string) map[string]any {
		return map[string]any{"ok": true, "user": map[string]any{"real_name": "Whole Name",
			"profile": map[string]any{"display_name": "name of " + user}}}
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		code := r.PostFormValue("code")
		if s.meanwhile != nil {
			s.meanwhile()
		}
		claims, ok := s.codes[code]
		if !ok || id != "garam-client" || secret != "garam-secret" {
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_code"}`))
			return
		}
		delete(s.codes, code)
		by := s.key
		if other, ok := claims["signedBy"].(*rsa.PrivateKey); ok {
			by = other
		}
		kid := "k1"
		if other, ok := claims["kid"].(string); ok {
			kid = other
		}
		signing := jose.SigningKey{Algorithm: jose.RS256, Key: by}
		if claims["alg"] == "HS256" {
			// The key everybody can read, taken for a shared secret.
			signing = jose.SigningKey{Algorithm: jose.HS256, Key: x509.MarshalPKCS1PublicKey(&key.PublicKey)}
		}
		signer, _ := jose.NewSigner(signing, (&jose.SignerOptions{}).WithHeader("kid", kid))
		payload, _ := json.Marshal(claims)
		signed, _ := signer.Sign(payload)
		word, _ := signed.CompactSerialize()
		if claims["alg"] == "none" {
			word = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "access_token": "xoxp-of-the-person", "token_type": "Bearer", "id_token": word})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /person", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(s.say(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), r.PostFormValue("user")))
	})
	s.srv = httptest.NewTLSServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// slackLinkWorld is an organization with a workspace, whose two members
// have a browser each, over HTTP.
type slackLinkWorld struct {
	*slackStack
	signIn   *slackSignIn
	linking  time.Time
	url      string
	bob, cho grn.GRN
	sessions *authnpg.SessionStore
	browsers map[string]*http.Cookie
}

func newSlackLinkWorld(t *testing.T) *slackLinkWorld {
	t.Helper()
	w := &slackLinkWorld{slackStack: newSlackStack(t), signIn: newSlackSignIn(t), browsers: map[string]*http.Cookie{}}
	w.linking = w.now
	_, _, err := w.install(t, w.acme, "slack", w.slack.installed("T1", "token-of-the-app", nil))
	require.NoError(t, err)
	w.bob, w.cho = w.member(t, w.acme, "bob", "", ""), w.member(t, w.acme, "cho", "", "")
	w.sessions = authnpg.NewSessionStore(w.pool)
	w.browsers["bob"], w.browsers["cho"] = w.browser(t, w.bob), w.browser(t, w.cho)
	links := slackapp.NewLinks(slackapp.LinksConfig{
		Store: slackpg.New(w.pool, connectionpg.EndByItself),
		SignIn: slackapp.SignIn{ClientID: "garam-client", ClientSecret: "garam-secret", Redirect: "https://garam.example/api/v1/slack/link/callback",
			Client: w.signIn.srv.Client(), Endpoints: slackapp.Endpoints{Issuer: "https://slack.com", Authorize: w.signIn.srv.URL + "/authorize",
				Token: w.signIn.srv.URL + "/token", Keys: w.signIn.srv.URL + "/keys", Person: w.signIn.srv.URL + "/person"}},
		Token: func(ctx context.Context, at slackapp.Workspace) (string, error) {
			token, err := w.connections.AccessToken(ctx, at.Org, at.Connection)
			return token.AccessToken, err
		},
		Ended: w.events.Ended,
		Now:   func() time.Time { return w.linking },
	})
	srv, _ := apiServerOver(t, w.pool)
	srv = srv.WithConnections(w.connections).WithSlackLinks(links)
	server := httptest.NewServer(api.RecordChanges(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError})))
	t.Cleanup(server.Close)
	w.url = server.URL
	return w
}

// apiServerOver is the API over p, and the sessions it takes.
func apiServerOver(t *testing.T, p *pgxpool.Pool) (*api.Server, *authnpg.SessionStore) {
	t.Helper()
	return apiServerWith(t, p, newCurrentDecisions(p))
}

// apiServerWith is apiServerOver with decisions of the test's own.
func apiServerWith(t *testing.T, p *pgxpool.Pool, decisions *currentDecisions) (*api.Server, *authnpg.SessionStore) {
	t.Helper()
	sessions := authnpg.NewSessionStore(p)
	return api.NewServer(userpg.New(p), orgpg.New(p), botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, nil, nil, nil, decisions, cli.NewAuthorityService(p, decisions),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}), sessions
}

func (w *slackLinkWorld) browser(t *testing.T, who grn.GRN) *http.Cookie {
	t.Helper()
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, w.sessions.Create(t.Context(), token, authn.NewSession(who, time.Hour)))
	return &http.Cookie{Name: "garam_session", Value: token}
}

// as is one request of a browser, answering its status, what it was sent on
// to and the body.
func (w *slackLinkWorld) as(t *testing.T, cookie *http.Cookie, method, path string) (int, string, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, w.url+path, nil)
	require.NoError(t, err)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, res.Header.Get("Location"), body
}

const slackLinkPath = "/v1/orgs/slackacme/slack/link"

// start begins a link in the browser, and answers what Slack was sent.
func (w *slackLinkWorld) start(t *testing.T, cookie *http.Cookie) url.Values {
	t.Helper()
	status, _, body := w.as(t, cookie, http.MethodPost, slackLinkPath)
	require.Equal(t, http.StatusOK, status, string(body))
	var out apigen.SlackLinkStart
	require.NoError(t, json.Unmarshal(body, &out))
	u, err := url.Parse(out.AuthorizationUrl)
	require.NoError(t, err)
	return u.Query()
}

// signedIn is a code of Slack's for somebody who signed in where sent says,
// with whatever Slack's word of them says otherwise.
func (w *slackLinkWorld) signedIn(sent url.Values, team, user string, otherwise map[string]any) string {
	claims := map[string]any{"iss": "https://slack.com", "aud": sent.Get("client_id"), "sub": user, "nonce": sent.Get("nonce"),
		"iat": w.linking.Unix(), "exp": w.linking.Add(5 * time.Minute).Unix(),
		"https://slack.com/team_id": team, "https://slack.com/user_id": user}
	maps.Copy(claims, otherwise)
	code := fmt.Sprintf("code-%d", time.Now().UnixNano())
	w.signIn.codes[code] = claims
	return code
}

// back is Slack sending the browser back, answering the result it is told.
func (w *slackLinkWorld) back(t *testing.T, cookie *http.Cookie, with url.Values) string {
	t.Helper()
	status, location, body := w.as(t, cookie, http.MethodGet, "/v1/slack/link/callback?"+with.Encode())
	require.Equal(t, http.StatusFound, status, string(body))
	u, err := url.Parse(location)
	require.NoError(t, err)
	require.Equal(t, "/console/slack-link", u.Path)
	require.Empty(t, u.Host)
	return u.Query().Get("result")
}

func (w *slackLinkWorld) mine(t *testing.T, cookie *http.Cookie) apigen.SlackLink {
	t.Helper()
	status, _, body := w.as(t, cookie, http.MethodGet, slackLinkPath)
	require.Equal(t, http.StatusOK, status, string(body))
	assert.NotRegexp(t, `\b[TU][0-9]\b`, strings.ReplaceAll(string(body), "name of U1", ""), "no ID of Slack's")
	var out apigen.SlackLink
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

// A member links their own account from their browser, is told its name, and
// ends it (ADR-0478 decision 5).
func TestSlackLink_AMemberLinksTheirOwnAccount(t *testing.T) {
	w := newSlackLinkWorld(t)
	bob, cho := w.browsers["bob"], w.browsers["cho"]
	assert.Equal(t, apigen.SlackLink{Connected: true}, w.mine(t, bob))

	sent := w.start(t, bob)
	assert.Equal(t, "openid", sent.Get("scope"), "nothing else is asked of a person")
	assert.Equal(t, "T1", sent.Get("team"))
	waiting := w.mine(t, bob)
	require.NotNil(t, waiting.LastTry)
	assert.Equal(t, apigen.SlackLinkWaiting, waiting.LastTry.State)
	assert.Nil(t, w.mine(t, cho).LastTry, "nobody is told of another's")

	assert.Equal(t, "linked", w.back(t, bob, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U1", nil)}}))

	linked := w.mine(t, bob)
	require.NotNil(t, linked.Linked)
	assert.Equal(t, "name of U1", linked.Linked.Name)
	assert.Equal(t, apigen.SlackLinkLinked, linked.LastTry.State)
	assert.Equal(t, waiting.LastTry.Id, linked.LastTry.Id)
	status, _, body := w.as(t, bob, http.MethodPost, slackLinkPath)
	assert.Equal(t, http.StatusConflict, status)
	assert.Contains(t, string(body), `"slack_linked"`)

	// Somebody else signs in to the account that is bob's.
	sent = w.start(t, cho)
	assert.Equal(t, "slack_account_taken", w.back(t, cho, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U1", nil)}}))
	status, _, body = w.as(t, cho, http.MethodGet, slackLinkPath)
	assert.Equal(t, http.StatusOK, status)
	assert.NotContains(t, string(body), "bob", "whose it is is not said")
	assert.Equal(t, "slack_account_taken", *w.mine(t, cho).LastTry.Reason)

	status, _, _ = w.as(t, bob, http.MethodDelete, slackLinkPath)
	assert.Equal(t, http.StatusNoContent, status)
	status, _, _ = w.as(t, bob, http.MethodDelete, slackLinkPath)
	assert.Equal(t, http.StatusNoContent, status, "a link that is not there ends the same")
	assert.Nil(t, w.mine(t, bob).Linked)
	assert.Equal(t, []string{"slack_linked person " + w.bob.String(), "slack_unlinked person " + w.bob.String()},
		texts(t, w.pool, `SELECT event || ' ' || actor_kind || ' ' || actor_grn FROM org_changes WHERE event LIKE 'slack%' ORDER BY id`),
		"each is the member's own act")
}

// No way back but the one that was sent links anybody.
func TestSlackLink_WhatLinksNobody(t *testing.T) {
	w := newSlackLinkWorld(t)
	bob, cho := w.browsers["bob"], w.browsers["cho"]
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for name, c := range map[string]struct {
		team      string
		otherwise map[string]any
		want      string
	}{
		"another workspace":            {"T2", nil, "slack_other_workspace"},
		"another nonce":                {"T1", map[string]any{"nonce": "another"}, "slack_no_answer"},
		"no nonce":                     {"T1", map[string]any{"nonce": ""}, "slack_no_answer"},
		"a word for another client":    {"T1", map[string]any{"aud": "another"}, "slack_no_answer"},
		"a word of another issuer":     {"T1", map[string]any{"iss": "https://slack.example"}, "slack_no_answer"},
		"a word that is over":          {"T1", map[string]any{"exp": w.linking.Add(-time.Minute).Unix()}, "slack_no_answer"},
		"a word another key signed":    {"T1", map[string]any{"signedBy": other}, "slack_no_answer"},
		"a word nobody signed":         {"T1", map[string]any{"alg": "none"}, "slack_no_answer"},
		"a word signed as a secret":    {"T1", map[string]any{"alg": "HS256"}, "slack_no_answer"},
		"a word of an unknown key":     {"T1", map[string]any{"kid": "k9"}, "slack_no_answer"},
		"a word that names no person":  {"T1", map[string]any{"https://slack.com/user_id": ""}, "slack_no_answer"},
		"a word that names no company": {"", nil, "slack_no_answer"},
	} {
		t.Run(name, func(t *testing.T) {
			sent := w.start(t, bob)
			assert.Equal(t, c.want, w.back(t, bob, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, c.team, "U1", c.otherwise)}}))
			assert.Empty(t, w.linked(t))
			assert.Equal(t, c.want, *w.mine(t, bob).LastTry.Reason)
		})
	}

	t.Run("a refusal at Slack", func(t *testing.T) {
		sent := w.start(t, bob)
		assert.Equal(t, "slack_denied", w.back(t, bob, url.Values{"state": {sent.Get("state")}, "error": {"access_denied"}}))
		assert.Equal(t, apigen.SlackLinkFailed, w.mine(t, bob).LastTry.State)
	})
	t.Run("a code Slack does not know", func(t *testing.T) {
		sent := w.start(t, bob)
		assert.Equal(t, "slack_no_answer", w.back(t, bob, url.Values{"state": {sent.Get("state")}, "code": {"made-up"}}))
	})
	t.Run("another browser", func(t *testing.T) {
		sent := w.start(t, bob)
		code := w.signedIn(sent, "T1", "U1", nil)
		with := url.Values{"state": {sent.Get("state")}, "code": {code}}
		assert.Equal(t, "slack_link_expired", w.back(t, cho, with), "another member's")
		assert.Equal(t, "slack_link_expired", w.back(t, w.browser(t, w.bob), with), "the member's own other one")
		status, _, _ := w.as(t, nil, http.MethodGet, "/v1/slack/link/callback?"+with.Encode())
		assert.Equal(t, http.StatusUnauthorized, status)
		assert.Empty(t, w.linked(t))
		assert.Equal(t, "linked", w.back(t, bob, with), "and the one that began it still may")
		assert.Equal(t, "slack_link_expired", w.back(t, bob, with), "once")
		_, _, _ = w.as(t, bob, http.MethodDelete, slackLinkPath)
	})
	t.Run("a state that is being used", func(t *testing.T) {
		sent := w.start(t, bob)
		with := url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U1", nil)}}
		var second string
		w.signIn.meanwhile = func() {
			w.signIn.meanwhile = nil
			second = w.back(t, bob, with)
		}
		assert.Equal(t, "linked", w.back(t, bob, with))
		assert.Equal(t, "slack_link_expired", second)
		_, _, _ = w.as(t, bob, http.MethodDelete, slackLinkPath)
	})
	t.Run("a state that is used, old or not the last", func(t *testing.T) {
		first := w.start(t, bob)
		second := w.start(t, bob)
		assert.Equal(t, "slack_link_expired", w.back(t, bob, url.Values{"state": {first.Get("state")}, "code": {w.signedIn(first, "T1", "U1", nil)}}))
		assert.Equal(t, "slack_denied", w.back(t, bob, url.Values{"state": {second.Get("state")}, "error": {"access_denied"}}))
		assert.Equal(t, "slack_link_expired", w.back(t, bob, url.Values{"state": {second.Get("state")}, "code": {w.signedIn(second, "T1", "U1", nil)}}))

		old := w.start(t, bob)
		w.linking = w.linking.Add(11 * time.Minute)
		assert.Equal(t, "slack_link_expired", *w.mine(t, bob).LastTry.Reason)
		assert.Equal(t, "slack_link_expired", w.back(t, bob, url.Values{"state": {old.Get("state")}, "code": {w.signedIn(old, "T1", "U1", nil)}}))
		assert.Empty(t, w.linked(t))
		w.linking = w.linking.Add(time.Hour)
		assert.Nil(t, w.mine(t, bob).LastTry)
	})
	t.Run("a member who is suspended meanwhile", func(t *testing.T) {
		sent := w.start(t, bob)
		_, err := w.pool.Exec(orgchange.ByGaram(t.Context()), `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.bob.String())
		require.NoError(t, err)
		assert.Equal(t, "slack_link_expired", w.back(t, bob, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U1", nil)}}))
		assert.Empty(t, w.linked(t))
	})
}

// linksSomebody writes a workspace of org's and who's link in it, and its end.
func linksSomebody(t *testing.T, p *pgxpool.Pool, org, who grn.GRN) {
	t.Helper()
	execSQL(t, p, `INSERT INTO connections (org_grn, name, provider, connected_by, status, sealed_access_token)
		VALUES ($1, 'slack', 'slack', $2, 'connected', 'x')`, org.String(), who.String())
	execSQL(t, p, `INSERT INTO slack_workspaces (team_id, org_grn, name, bot_user, installed_at) VALUES ('T77', $1, 'slack', 'UBOT', now())`, org.String())
	execSQL(t, p, `INSERT INTO slack_people (team_id, slack_user, org_grn, user_grn, linked_at) VALUES ('T77', 'USECRET', $1, $2, now())`,
		org.String(), who.String())
	execSQL(t, p, `DELETE FROM slack_people`)
}

// That a member linked an account, and that the link ended, is in the
// access log and in the company's file. Which account it was is in neither.
func TestSlackLink_IsInTheAccessLogAndTheCompanysFile(t *testing.T) {
	t.Run("the access log", func(t *testing.T) {
		w := newAccessLogWorld(t)
		linksSomebody(t, w.p, w.org, w.bob)
		status, page := w.get(t, w.ada, url.Values{})
		require.Equal(t, http.StatusOK, status)
		said := map[string]string{}
		for _, line := range page.Lines {
			raw, err := json.Marshal(line)
			require.NoError(t, err)
			said[line.Event] = string(raw)
		}
		for _, event := range []string{"slack_linked", "slack_unlinked"} {
			assert.Contains(t, said[event], w.bob.String(), event)
			assert.NotContains(t, said[event], "USECRET", event)
		}
	})
	t.Run("the company's file", func(t *testing.T) {
		w, store := newExportWorld(t, "slackfile"), memory.New()
		linksSomebody(t, w.pool, w.org, w.sender)
		e := w.prepare(t)
		w.serve(t, store, cli.CompanyParts(w.pool, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)), memory.New(), companyRules{})...)
		w.becomes(t, e.ID, orgexport.Ready)
		files := w.unpack(t, store, e.ID)
		for _, event := range []string{"slack_linked", "slack_unlinked"} {
			assert.Contains(t, files["records/changes.jsonl"], event)
		}
		for name, body := range files {
			assert.NotContains(t, body, "USECRET", name)
		}
	})
}

// A link is begun by a browser's session alone, and only where there is a
// workspace.
func TestSlackLink_WhoMayBegin(t *testing.T) {
	w := newSlackLinkWorld(t)
	bearer := func(token string) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, w.url+slackLinkPath, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = res.Body.Close()
		return res.StatusCode
	}
	assert.Equal(t, http.StatusForbidden, bearer(w.browsers["bob"].Value), "a bearer, a browser's own among them")

	token, err := authn.NewToken()
	require.NoError(t, err)
	session := authn.NewSession(w.bob, time.Hour)
	require.NoError(t, w.sessions.Create(t.Context(), token, session))
	execSQL(t, w.pool, `UPDATE sessions SET kind = 'cli' WHERE token_hash = $1`, authn.HashToken(token))
	status, _, _ := w.as(t, &http.Cookie{Name: "garam_session", Value: token}, http.MethodPost, slackLinkPath)
	assert.Equal(t, http.StatusForbidden, status, "another kind's in the cookie")
	assert.Empty(t, texts(t, w.pool, `SELECT id::text FROM slack_link_tries`))

	outsider := w.browser(t, w.member(t, w.globex, "dan", "", ""))
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		status, _, _ = w.as(t, outsider, method, slackLinkPath)
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, method)
	}
	status, _, body := w.as(t, outsider, http.MethodPost, "/v1/orgs/slackglobex/slack/link")
	assert.Equal(t, http.StatusConflict, status)
	assert.Contains(t, string(body), `"slack_not_connected"`)
	status, _, body = w.as(t, outsider, http.MethodGet, "/v1/orgs/slackglobex/slack/link")
	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"connected":false}`, string(body))
}

// Slack is asked an account's name as it is shown. Where it says that the
// app is gone, the connection ends with every link.
func TestSlackLink_ANameSlackDoesNotAnswer(t *testing.T) {
	w := newSlackLinkWorld(t)
	bob := w.browsers["bob"]
	sent := w.start(t, bob)
	require.Equal(t, "linked", w.back(t, bob, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U1", nil)}}))

	w.signIn.say = func(token, _ string) map[string]any {
		assert.Equal(t, "token-of-the-app", token)
		return map[string]any{"ok": false, "error": "ratelimited"}
	}
	link := w.mine(t, bob)
	require.NotNil(t, link.Linked)
	assert.Empty(t, link.Linked.Name)
	assert.Equal(t, []string{"U1"}, w.linked(t))

	// What Slack answers is taken for a minute, and kept no longer.
	asked := 0
	w.signIn.say = func(string, string) map[string]any {
		asked++
		return map[string]any{"ok": true, "user": map[string]any{"real_name": fmt.Sprint("Bob ", asked)}}
	}
	for range 2 {
		assert.Equal(t, "Bob 1", w.mine(t, bob).Linked.Name)
	}
	w.linking = w.linking.Add(slackapp.AnswerKept)
	assert.Equal(t, "Bob 2", w.mine(t, bob).Linked.Name)
	assert.Equal(t, 2, asked)
	cho := w.browsers["cho"]
	w.linking = w.linking.Add(slackapp.AnswerKept + time.Second)
	sent = w.start(t, cho)
	require.Equal(t, "linked", w.back(t, cho, url.Values{"state": {sent.Get("state")}, "code": {w.signedIn(sent, "T1", "U2", nil)}}))
	assert.Equal(t, "Bob 3", w.mine(t, cho).Linked.Name)
	assert.Equal(t, []string{"U2 Bob 3"}, texts(t, w.pool, `SELECT slack_user || ' ' || name FROM slack_people WHERE name IS NOT NULL`))

	w.signIn.say = func(string, string) map[string]any { return map[string]any{"ok": false, "error": "account_inactive"} }
	w.mine(t, bob)
	assert.Empty(t, w.names(t, w.acme))
	assert.Empty(t, w.linked(t))
	assert.Equal(t, apigen.SlackLink{}, w.mine(t, bob))
}
