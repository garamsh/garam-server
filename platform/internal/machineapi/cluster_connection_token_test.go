package machineapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// issuer is machineapi.ConnectionTokens answering err, or a token
// otherwise, and recording the issuance it was asked.
type issuer struct {
	err error
	got *connection.Issuance
}

func (i *issuer) Issue(_ context.Context, iss connection.Issuance) (connection.Token, error) {
	i.got = &iss
	if i.err != nil {
		return connection.Token{}, i.err
	}
	return connection.Token{AccessToken: "provider-access", ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		Hosts: []string{"api.tracker.example"}, Header: connection.Header{Name: "Authorization", Scheme: "Bearer"}}, nil
}

// serveTokens serves cluster-connection issuing from tokens, or from no
// connections where tokens is nil.
func serveTokens(t *testing.T, tokens machineapi.ConnectionTokens) (string, *http.Client) {
	t.Helper()
	clusters := &connectionClusters{}
	cc := machineapi.NewClusterConnection(clusters, clusters, operator.NewTokenEndpoint(connectionTokenURL, ""))
	if tokens != nil {
		cc.WithConnections(tokens)
	}
	return serveClusterConnection(t, cc)
}

const (
	connectionTokenPath    = "/connections/token"
	connectionTokenRequest = `{"connection":"tracker","bot":"decl-a",` +
		`"sandbox":{"namespace":"garam-workspaces","name":"ws-a","uid":"0d6f6a52-2b1c-4c9e-9a51-7f6c1c1d2e3f"},` +
		`"principal":"grn:acme/iam/bot/decl-a"}`
)

// TestClusterConnection_IssuesTheTokenTheConnectionsAnswerForTheCallersBot
// holds CTOK-4's answer, and CTOK-3's decision from garam's records:
// the bot is named in the calling record's organization, and the
// principal reaches the connections as what was read on the Sandbox
// rather than as whom the token is for.
func TestClusterConnection_IssuesTheTokenTheConnectionsAnswerForTheCallersBot(t *testing.T) {
	tokens := &issuer{}
	base, client := serveTokens(t, tokens)

	status, body, resp := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, map[string]any{
		"accessToken": "provider-access", "expiresAt": "2027-01-01T00:00:00Z",
		"hosts":  []any{"api.tracker.example"},
		"header": map[string]any{"name": "Authorization", "scheme": "Bearer"},
		"kind":   "Bearer", "user_agent_comment": "garam-bot=grn:acme/iam/bot/decl-a",
	}, body)
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	require.NotNil(t, tokens.got)
	assert.Equal(t, connection.Issuance{
		Cluster: connectedGRN, Bot: grn.New("acme", bot.BotServiceType, "decl-a"), Connection: "tracker",
		Principal: "grn:acme/iam/bot/decl-a",
		Sandbox:   connection.Sandbox{Namespace: "garam-workspaces", Name: "ws-a", UID: "0d6f6a52-2b1c-4c9e-9a51-7f6c1c1d2e3f"},
	}, *tokens.got)

	other := strings.Replace(connectionTokenRequest, `"principal":"grn:acme/iam/bot/decl-a"`, `"principal":"grn:globex/iam/bot/decl-b"`, 1)
	require.NotEqual(t, connectionTokenRequest, other)
	_, _, _ = connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", other)
	require.NotNil(t, tokens.got)
	assert.Equal(t, grn.New("acme", bot.BotServiceType, "decl-a"), tokens.got.Bot,
		"the bot is the request's in the caller's organization, whatever the principal names")
	assert.Equal(t, "grn:globex/iam/bot/decl-b", tokens.got.Principal)
}

// TestClusterConnection_AConnectionTokenRefusalCarriesCTOKsCode holds
// CTOK-3's and CTOK-4's statuses and codes, and that a refusal carries
// no token.
func TestClusterConnection_AConnectionTokenRefusalCarriesCTOKsCode(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"a bot not allowed", connection.ErrNotAllowed, http.StatusForbidden, "connection_not_allowed"},
		{"no such connection", connection.ErrNotFound, http.StatusNotFound, "connection_not_found"},
		{"a connection to connect again", connection.ErrReconnectNeeded, http.StatusConflict, "connection_unusable"},
		{"a provider out of reach", connection.ErrProviderUnavailable, http.StatusServiceUnavailable, "internal"},
		{"no connections configured", connection.ErrNotConfigured, http.StatusServiceUnavailable, "internal"},
		{"a throttle", &operator.Exceeded{RetryAfter: 30 * time.Second}, http.StatusTooManyRequests, "throttled"},
		{"a record gone", operator.ErrClientInvalid, http.StatusUnauthorized, "unauthorized"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base, client := serveTokens(t, &issuer{err: c.err})
			status, body, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
			assert.Equal(t, c.status, status)
			assert.Equal(t, c.code, body["error"])
			assert.NotContains(t, body, "accessToken")
		})
	}
}

// TestClusterConnection_AConnectionTokenIsAskedByTheConnectorsInstanceAlone
// holds AUTH-1 and AUTH-2 on the route: no token, another caller's
// token and an instance of an app whose machine operations leave the
// route out are refused 401 before the connections are asked, and the
// connector's instance is the control.
func TestClusterConnection_AConnectionTokenIsAskedByTheConnectorsInstanceAlone(t *testing.T) {
	tokens := &issuer{}
	base, client := serveTokens(t, tokens)
	for name, token := range map[string]string{"no token": "", "an operator's token": "operator", "another app's instance": "other-app"} {
		status, body, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, token, connectionTokenRequest)
		assert.Equal(t, http.StatusUnauthorized, status, name)
		assert.Equal(t, "unauthorized", body["error"], name)
	}
	assert.Nil(t, tokens.got, "no refused request reached the connections")

	status, _, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
	assert.Equal(t, http.StatusOK, status)
}

// TestClusterConnection_AConnectionTokenRequestThatDoesNotReadIsRefused
// holds CTOK-1: a body that is not a request, or one whose members do
// not read as CTOK-1 bounds them, is answered 400 invalid_request
// before the connections are asked, and the well-formed request is the
// control.
func TestClusterConnection_AConnectionTokenRequestThatDoesNotReadIsRefused(t *testing.T) {
	tokens := &issuer{}
	base, client := serveTokens(t, tokens)
	for name, body := range map[string]string{
		"not JSON":             "connection=tracker",
		"no sandbox":           `{"connection":"tracker","bot":"decl-a","principal":"grn:acme/iam/bot/decl-a"}`,
		"an empty principal":   strings.Replace(connectionTokenRequest, `"grn:acme/iam/bot/decl-a"`, `""`, 1),
		"a bot with a slash":   strings.Replace(connectionTokenRequest, `"bot":"decl-a"`, `"bot":"decl/a"`, 1),
		"an empty connection":  strings.Replace(connectionTokenRequest, `"connection":"tracker"`, `"connection":""`, 1),
		"a namespace too long": strings.Replace(connectionTokenRequest, `"garam-workspaces"`, `"`+strings.Repeat("n", 64)+`"`, 1),
	} {
		require.NotEqual(t, connectionTokenRequest, body, name)
		status, answer, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", body)
		assert.Equal(t, http.StatusBadRequest, status, name)
		assert.Equal(t, "invalid_request", answer["error"], name)
	}
	assert.Nil(t, tokens.got, "no request that does not read reached the connections")

	status, _, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
	assert.Equal(t, http.StatusOK, status)
}

// TestClusterConnection_WithoutConnectionsNoTokenIsIssued holds that a
// listener given no connections answers the route 503 rather than a
// token, and the listener given them is the control.
func TestClusterConnection_WithoutConnectionsNoTokenIsIssued(t *testing.T) {
	base, client := serveTokens(t, nil)
	status, body, _ := connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.NotContains(t, body, "accessToken")

	base, client = serveTokens(t, &issuer{})
	status, _, _ = connect(t, client, http.MethodPost, base+connectionTokenPath, "cluster", connectionTokenRequest)
	assert.Equal(t, http.StatusOK, status)
}
