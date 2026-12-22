package machineapi_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

var (
	clusterBot   = grn.New("acme", "bot", "decl-a")
	clusterOwner = grn.Org("acme")
)

// connectedInstances holds the instance a cluster's token was asked
// for, which is connectedGRN.
type connectedInstances struct{}

func (connectedInstances) GetInstance(_ context.Context, g grn.GRN) (*app.Instance, error) {
	if g != connectedGRN {
		return nil, app.ErrInstanceNotFound
	}
	return &app.Instance{GRN: g}, nil
}

func (connectedInstances) ListKeys(context.Context, grn.GRN) ([]app.Key, error) { return nil, nil }

// delegatedConnection is the connection token route accepting the
// bot's delegated token that connectedGRN's connector asked for.
type delegatedConnection struct {
	base   string
	client *http.Client
	key    *dpoptest.Key
	tokens *issuer
	events *credentialEvents
	issuer *identity.Issuer
}

func serveDelegatedConnection(t *testing.T) delegatedConnection {
	t.Helper()
	signing := newMachineKey(t)
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	accepting, err := identity.NewIssuer(garamIdentifier, signing, deskSessions{}, nil, identity.WithDPoP(proofs),
		identity.WithBotOwners(noRegistrations{}, noMembers{}, personalBots{}), identity.WithDevices(connectedInstances{}),
		identity.WithPlacedBots(&placedBot{live: true}))
	require.NoError(t, err)
	events, tokens := &credentialEvents{}, &issuer{}
	clusters := &connectionClusters{}
	cc := machineapi.NewClusterConnection(clusters, clusters, operator.NewTokenEndpoint(connectionTokenURL, "")).
		WithConnections(tokens).
		WithDelegations(accepting, mailboxOrigin, events)
	base, client := serveClusterConnection(t, cc)
	return delegatedConnection{base: base, client: client, key: dpoptest.NewKey(t), tokens: tokens, events: events, issuer: accepting}
}

// tokenFor issues the bot's token for the connector's instance, asked
// for scope and bound to the test's key.
func (d delegatedConnection) tokenFor(t *testing.T, scope ...string) string {
	t.Helper()
	issued, err := d.issuer.IssueDelegation(context.Background(), identity.Delegation{
		Owner: clusterOwner, Bot: clusterBot, Audience: garamIdentifier, Scope: scope,
		ClientID: connectedGRN.String(), KeyThumbprint: d.key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(t, err)
	return issued.Token
}

// ask sends body to the route with token, proved by proving.
func (d delegatedConnection) ask(t *testing.T, token, body string, proving *dpoptest.Key) (int, string, string) {
	t.Helper()
	const path = "/cluster-connection/v1alpha1" + connectionTokenPath
	req, err := http.NewRequest(http.MethodPost, d.base+connectionTokenPath, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", dpop.TokenType+" "+token)
	claims := dpoptest.Claims(http.MethodPost, mailboxOrigin+path, time.Now())
	claims["ath"] = dpop.TokenHash(token)
	req.Header.Set(dpop.Header, proving.Sign(t, proving.Header(t), claims))
	resp, err := d.client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw), resp.Header.Get("WWW-Authenticate")
}

// TestClusterConnection_ADelegatedTokenIsAnsweredTheConnectionTokenOfItsBot
// holds the connection token route's delegated path (ADR-0374
// decisions 1, 2 and 5): the bot the token names is asked for, the
// instance that asked for the token is the calling record, the answer
// carries the kind and the User-Agent comment naming the bot and its
// owner, and a token naming another bot's request, another key's proof
// or a scope without iam:bot.secret-use reaches no connection.
func TestClusterConnection_ADelegatedTokenIsAnsweredTheConnectionTokenOfItsBot(t *testing.T) {
	d := serveDelegatedConnection(t)
	token := d.tokenFor(t, connection.ActionSecretUse)

	status, body, _ := d.ask(t, token, connectionTokenRequest, d.key)
	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accessToken":"provider-access","expiresAt":"2027-01-01T00:00:00Z",`+
		`"hosts":["api.tracker.example"],"header":{"name":"Authorization","scheme":"Bearer"},`+
		`"kind":"Bearer","user_agent_comment":"garam-bot=`+clusterBot.String()+`; owner=`+clusterOwner.String()+`"}`, body)
	require.NotNil(t, d.tokens.got)
	assert.Equal(t, connectedGRN, d.tokens.got.Cluster, "the instance that asked for the token is the calling record")
	assert.Equal(t, clusterBot, d.tokens.got.Bot)
	assert.Empty(t, d.events.all(), "an accepted use is not recorded")

	d.tokens.got = nil
	status, _, _ = d.ask(t, token, connectionTokenRequest, dpoptest.NewKey(t))
	assert.Equal(t, http.StatusUnauthorized, status, "a proof of another key")

	other := strings.Replace(connectionTokenRequest, `"bot":"decl-a"`, `"bot":"decl-b"`, 1)
	require.NotEqual(t, connectionTokenRequest, other)
	status, _, _ = d.ask(t, token, other, d.key)
	assert.Equal(t, http.StatusForbidden, status, "another bot's request")
	foreign := strings.Replace(connectionTokenRequest, `"principal":"grn:acme/iam/bot/decl-a"`, `"principal":"grn:acme/iam/bot/decl-b"`, 1)
	require.NotEqual(t, connectionTokenRequest, foreign)
	status, _, _ = d.ask(t, token, foreign, d.key)
	assert.Equal(t, http.StatusForbidden, status, "another principal")

	status, body, challenge := d.ask(t, d.tokenFor(t, "iam:message.send"), connectionTokenRequest, d.key)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, dpop.TokenType+` error="insufficient_scope"`, challenge)
	assert.Nil(t, d.tokens.got, "no refused request reached the connections")

	recorded := d.events.all()
	require.Len(t, recorded, 1, "the token whose scope was short is recorded as a refused use")
	assert.Equal(t, clusterBot, recorded[0].Subject())
	assert.Equal(t, audit.ActionUse, recorded[0].Action())
	assert.Equal(t, audit.OutcomeRefused, recorded[0].Outcome())
}
