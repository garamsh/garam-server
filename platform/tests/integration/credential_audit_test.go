package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/api"
	auditpg "github.com/garamsh/garam-server/platform/internal/audit/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// auditBrowser is a browser-facing listener over the execution stack's
// database that records credential events and serves their read, as
// `garam serve api` composes it. The stack's sessions sign in here too.
func auditBrowser(t *testing.T, s *executionStack, decisions policydecision.Service) string {
	t.Helper()
	srv := api.NewServer(userpg.New(s.pool), orgpg.New(s.pool), botpg.NewExecutionStore(s.pool), operatorpg.New(s.pool),
		nil, authnpg.NewSessionStore(s.pool), nil, nil, nil, nil, decisions, nil, api.Config{SessionTTL: time.Hour}).
		WithCredentialAudit(auditpg.NewCredentialStore(s.pool))
	browser := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(browser.Close)
	return browser.URL
}

// browserDo makes one browser request as cookie.
func browserDo(t *testing.T, method, target string, cookie *http.Cookie, body io.Reader) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, target, body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(got)
}

// credentialEvents reads subject's events as cookie, answering them and
// the body they arrived in.
func credentialEvents(t *testing.T, browser string, cookie *http.Cookie, subject grn.GRN) ([]apigen.CredentialEvent, string) {
	t.Helper()
	status, body := browserDo(t, http.MethodGet,
		browser+"/v1/orgs/acme/credential-events?"+url.Values{"subject": {subject.String()}}.Encode(), cookie, nil)
	require.Equal(t, http.StatusOK, status, body)
	var page apigen.CredentialEventPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	return page.Events, body
}

// mintedTwice has the controller mint the stack's bot a token for
// garam, recorded issued, and then one naming the controller itself as
// its audience, recorded refused, and answers the token issued.
func mintedTwice(t *testing.T, s *executionStack) machinegen.BotAccessToken {
	t.Helper()
	own := s.botAccessToken(t, s.bot, nil)
	shown := s.send(t, s.controlTLS, http.MethodPost, "/bots/"+pathEscape(s.bot.String())+"/tokens",
		operator.TokenContractVersion, "", `{"audience":"`+s.controller.String()+`"}`)
	require.Equal(t, http.StatusBadRequest, shown.status, shown.body)
	return own
}

// TestCredentialAudit_RecordsABotsTokens carries the controller's
// mints of its bot's token through the listener `serve machine`
// composes: the mint for garam is recorded issued with the token's
// expiry, beside a mint naming an audience it may not recorded
// refused. A member reads the bot's events newest first, and no body
// carries a token. A supervisor's GRN is still read, with no event:
// garam ADR-0337 keeps the events recorded for one and records none.
func TestCredentialAudit_RecordsABotsTokens(t *testing.T) {
	p := pool(t)
	s := newExecutionStack(t, p)
	browser := auditBrowser(t, s, newCurrentDecisions(p))

	own := mintedTwice(t, s)

	events, _ := credentialEvents(t, browser, s.member, scopedGRN("acme", "supervisor", "host-1"))
	assert.Empty(t, events)

	events, raw := credentialEvents(t, browser, s.member, s.bot)
	require.GreaterOrEqual(t, len(events), 2)
	assert.Equal(t, apigen.EventBotAccessToken, events[0].Credential)
	assert.Equal(t, apigen.EventRefused, events[0].Outcome, "the mint naming an audience")
	require.NotNil(t, events[0].RefusalKind)
	assert.Equal(t, "invalid_argument", *events[0].RefusalKind)
	assert.Equal(t, apigen.EventIssued, events[1].Outcome)
	require.NotNil(t, events[1].NotAfter)
	// Postgres keeps microseconds, so the event is the expiry to that.
	assert.True(t, own.ExpiresAt.Truncate(time.Microsecond).Equal(*events[1].NotAfter),
		"the token's expiry: %v %v", own.ExpiresAt, *events[1].NotAfter)
	assert.NotContains(t, raw, own.Token)
}

// TestCredentialAudit_IsReadOnTheSubjectsRead lists an operator's and a
// supervisor's events as the member, then attaches a Deny of
// iam:operator.read to the member: the operator's events are refused
// and the supervisor's, read on iam:bot.read, still answered — so
// what refuses the first is the subject's own read and not a gate on
// the route. A subject of another organization, and a user, are refused
// with 400; the paging is the shared limit and offset.
func TestCredentialAudit_IsReadOnTheSubjectsRead(t *testing.T) {
	p := pool(t)
	s := newExecutionStack(t, p)
	decisions := newCurrentDecisions(p)
	browser := auditBrowser(t, s, decisions)
	mintedTwice(t, s)
	supervisor := scopedGRN("acme", "supervisor", "host-1")
	status, body := browserDo(t, http.MethodPost, browser+"/v1/orgs/acme/operators", s.owner,
		jsonReader(t, map[string]string{"identifier": "field-read"}))
	require.Equal(t, http.StatusCreated, status, body)
	operatorGRN := scopedGRN("acme", operator.ServiceType, "field-read")

	read := func(subject grn.GRN, query string) (int, string) {
		return browserDo(t, http.MethodGet, browser+"/v1/orgs/acme/credential-events?"+
			url.Values{"subject": {subject.String()}}.Encode()+query, s.member, nil)
	}
	status, body = read(operatorGRN, "")
	require.Equal(t, http.StatusOK, status, "control, before the forbid: %s", body)
	status, body = read(s.bot, "&pageSize=1")
	require.Equal(t, http.StatusOK, status, body)
	var page apigen.CredentialEventPage
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	require.NotNil(t, page.NextPageToken)
	status, body = read(s.bot, "&pageSize=1&pageToken="+url.QueryEscape(*page.NextPageToken))
	require.Equal(t, http.StatusOK, status, body)
	page = apigen.CredentialEventPage{}
	require.NoError(t, json.Unmarshal([]byte(body), &page))
	require.Len(t, page.Events, 1)
	assert.Equal(t, apigen.EventIssued, page.Events[0].Outcome, "the second newest is the issuance")

	decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionOperatorRead)

	status, body = read(operatorGRN, "")
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = read(supervisor, "")
	assert.Equal(t, http.StatusOK, status, "a supervisor is read on iam:bot.read: %s", body)
	status, body = read(scopedGRN("globex", operator.ServiceType, "x"), "")
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, body = read(grn.New(grn.RootOwner, user.ServiceType, "ada"), "")
	assert.Equal(t, http.StatusBadRequest, status, body)
}

// jsonReader is v as a request body.
func jsonReader(t *testing.T, v any) io.Reader {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return bytes.NewReader(raw)
}
