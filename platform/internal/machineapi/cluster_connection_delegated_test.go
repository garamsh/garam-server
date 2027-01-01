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
	"github.com/garamsh/garam-server/platform/internal/botrun"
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

func serveDelegatedConnection(t *testing.T, runs botrun.Runs) delegatedConnection {
	t.Helper()
	signing := newMachineKey(t)
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	accepting, err := identity.NewIssuer(garamIdentifier, signing, deskSessions{}, nil, identity.WithDPoP(proofs),
		identity.WithBotOwners(noRegistrations{}, noMembers{}, personalBots{}), identity.WithDevices(connectedInstances{}),
		identity.WithPlacedBots(&placedBot{live: true}), identity.WithRuns(runs))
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
	return d.tokenOf(t, "", scope...)
}

// tokenOf is tokenFor for the run given, none where it is empty.
func (d delegatedConnection) tokenOf(t *testing.T, run string, scope ...string) string {
	t.Helper()
	issued, err := d.issuer.IssueDelegation(context.Background(), identity.Delegation{
		Owner: clusterOwner, Bot: clusterBot, Audience: garamIdentifier, Scope: scope,
		ClientID: connectedGRN.String(), KeyThumbprint: d.key.Thumbprint(t), Lifetime: signer.MaxDelegationLifetime, BotRun: run,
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
	d := serveDelegatedConnection(t, quietPlaces{})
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

// TestClusterConnection_ATokenIsHeldToItsRun holds ADR-0475 decision 3 at
// the connection token route: a token of a run that is over and one that
// names none, from a place that names its runs, reach no connection, and
// the connector is told which of the two it is.
func TestClusterConnection_ATokenIsHeldToItsRun(t *testing.T) {
	runs := &turningPlaces{}
	d := serveDelegatedConnection(t, runs)
	unnamed := d.tokenFor(t, connection.ActionSecretUse)
	named := d.tokenOf(t, "one", connection.ActionSecretUse)
	status, body, _ := d.ask(t, named, connectionTokenRequest, d.key)
	require.Equal(t, http.StatusOK, status, body)
	d.tokens.got = nil

	runs.over, runs.names = true, true
	for code, token := range map[string]string{"bot.no_run": unnamed, "bot.run_over": named} {
		status, body, _ = d.ask(t, token, connectionTokenRequest, d.key)
		assert.Equal(t, http.StatusForbidden, status, body)
		assert.Contains(t, body, `"error":"`+code+`"`)
	}
	assert.Nil(t, d.tokens.got)
}

// turningPlaces is the runs of places where every run stands until over is
// set, and which name them once names is.
type turningPlaces struct {
	botrun.Runs
	over, names bool
}

// Asked names nobody.
func (p *turningPlaces) Asked(context.Context, string, grn.GRN, grn.GRN) ([]botrun.Asker, error) {
	return nil, nil
}

func (p *turningPlaces) Standing(_ context.Context, id string, _ grn.GRN, _ botrun.Place) (botrun.Standing, error) {
	if p.over {
		return botrun.Standing{}, botrun.ErrOver
	}
	return botrun.Standing{ID: id, Kind: botrun.KindChat}, nil
}
func (p *turningPlaces) Names(context.Context, botrun.Place) (bool, error) { return p.names, nil }
func (p *turningPlaces) Named(context.Context, botrun.Place) error         { return nil }
