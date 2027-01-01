package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	dpoppg "github.com/garamsh/garam-server/platform/internal/dpop/postgres"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/operator"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam-server/platform/internal/workload"
	"github.com/garamsh/garam/lib/grn"
)

// clusterDevice is a cluster's connector: its instance, the key its
// registration bound and the key its cluster signs its workload's
// tokens by.
type clusterDevice struct {
	base     string
	client   *http.Client
	instance grn.GRN
	key      *rsa.PrivateKey
	workload *rsa.PrivateKey
}

const (
	deviceIssuer  = "https://oidc.cluster.test"
	deviceSubject = "system:serviceaccount:garam:connector"
)

// registeredDevice registers a new cluster of w's organization with its
// key and workload identity, against the listener at base.
func registeredDevice(t *testing.T, w registrationWorld, base string) clusterDevice {
	t.Helper()
	client, _ := tokenClient(t)
	d := clusterDevice{base: base, client: client,
		instance: instancesOf(t, w.pool, installConnector(t, w), 1)[0]}
	var err error
	d.key, err = rsa.GenerateKey(rand.Reader, app.MinKeyBits)
	require.NoError(t, err)
	d.workload, err = rsa.GenerateKey(rand.Reader, app.MinKeyBits)
	require.NoError(t, err)

	registration, err := app.NewSecret(app.RegistrationTokenPrefix)
	require.NoError(t, err)
	_, err = apppg.New(w.pool).IssueRegistrationToken(context.Background(), d.instance,
		app.HashSecret(registration), time.Hour)
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{
		"registrationToken": registration,
		"jwk":               jose.JSONWebKey{Key: &d.key.PublicKey, Algorithm: "RS256", Use: "sig"},
		"workloadIdentity": map[string]any{"kind": "kubernetes", "issuer": deviceIssuer, "subject": deviceSubject,
			"jwks": jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
				{Key: &d.workload.PublicKey, KeyID: "sa-key", Algorithm: "RS256", Use: "sig"}}}},
	})
	require.NoError(t, err)
	status, answer := machineSend(t, client, http.MethodPost, base+"/cluster-connection/v1alpha1/registrations", string(body))
	require.Equal(t, http.StatusCreated, status, string(answer))
	return d
}

// token posts form to the listener's token endpoint and answers its
// status and decoded body.
func (d clusterDevice) token(t *testing.T, form url.Values) (int, map[string]any) {
	t.Helper()
	resp, err := d.client.PostForm(d.base+"/oauth/token", form)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var answer map[string]any
	require.NoError(t, json.Unmarshal(body, &answer), "status %d", resp.StatusCode)
	return resp.StatusCode, answer
}

// signedBy is claims as an RS256 JWT by key under kid.
func signedBy(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid))
	require.NoError(t, err)
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	signed, err := s.Sign(payload)
	require.NoError(t, err)
	compact, err := signed.CompactSerialize()
	require.NoError(t, err)
	return compact
}

// exchangeFor makes the two exchanges a connector makes for g: its own
// access token by its key, then g's token for audience and scope bound
// to key, sending what bot/operator/internal/bottoken sends.
func (d clusterDevice) exchangeFor(t *testing.T, g grn.GRN, key *dpoptest.Key, audience, scope string) (int, map[string]any) {
	t.Helper()
	status, own := d.token(t, url.Values{
		"grant_type":            {"client_credentials"},
		"client_id":             {d.instance.String()},
		"client_assertion_type": {operator.ClientAssertionTypeJWT},
		"client_assertion":      {assertion(t, d.key, d.instance, testTokenURL, freshJTI(t), time.Now())},
	})
	require.Equal(t, http.StatusOK, status, "%v", own["error"])

	now := time.Now()
	kid, err := operator.Thumbprint(&d.key.PublicKey)
	require.NoError(t, err)
	return d.token(t, url.Values{
		"grant_type":         {bot.GrantTypeTokenExchange},
		"subject_token":      {own["access_token"].(string)},
		"subject_token_type": {bot.TokenTypeAccessToken},
		"actor_token": {signedBy(t, d.key, kid, map[string]any{
			"iss": d.instance.String(), "sub": g.String(), "aud": testTokenURL, "jti": freshJTI(t),
			"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "cnf": map[string]any{"jwk": key.PublicJWK(t)},
		})},
		"actor_token_type":      {bot.TokenTypeBotAssertion},
		"client_assertion_type": {workload.AssertionTypeKubernetes},
		"client_assertion": {signedBy(t, d.workload, "sa-key", map[string]any{
			"iss": deviceIssuer, "sub": deviceSubject, "aud": []string{testTokenURL},
			"iat": now.Unix(), "exp": now.Add(10 * time.Minute).Unix(),
		})},
		"requested_token_type": {bot.TokenTypeJWT},
		"audience":             {audience},
		"scope":                {scope},
	})
}

// pollChat polls g's chat at base with token and key's proof, and
// answers the status and the delivery a 200 carries.
func pollChat(t *testing.T, base string, g grn.GRN, key *dpoptest.Key, token string) (int, machinegen.BotChatDelivery) {
	t.Helper()
	path := "/bots/" + url.PathEscape(g.String()) + "/chat"
	req, err := http.NewRequest(http.MethodPost, base+path, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "DPoP "+token)
	req.Header.Set(dpop.Header, key.Proof(t, http.MethodPost, string(testIssuer)+path, "", token))
	client, _ := tokenClient(t)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var delivery machinegen.BotChatDelivery
	if resp.StatusCode == http.StatusOK {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&delivery))
	}
	return resp.StatusCode, delivery
}

// TestClusterBot_TheTokenItsConnectorExchangesOpensGaramsOwnRoutes
// holds ADR-0382 through the server `serve machine` builds: the token
// a cluster's connector is answered for garam's own audience, with a
// proof of the bot's key, is handed the bot's mail and its chat turn.
// The exchange and the routes are one test, so an audience one side
// signs and the other does not take fails here.
func TestClusterBot_TheTokenItsConnectorExchangesOpensGaramsOwnRoutes(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "clustergaram")
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	signing, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	// The options `serve machine` gives its issuer.
	issuer, err := identity.NewIssuer(issuerURL, signing, authnpg.NewSessionStore(w.pool), nil,
		identity.WithBotOwners(registrationpg.NewOwners(w.pool), orgpg.New(w.pool), botrecordpg.New(w.pool)),
		identity.WithDPoP(dpop.NewVerifier(dpoppg.New(w.pool), nil)), identity.WithDevices(apppg.New(w.pool)),
		identity.WithPlacedBots(botpg.New(w.pool, keySpace(t, w.pool))), identity.WithRuns(botrunpg.New(w.pool)))
	require.NoError(t, err)
	_, sealer := keyEncryptionKey(t)
	presented := loopbackCertificate(t)
	srv, err := cli.NewMachineServer(w.pool, cli.MachineConfig{
		SpaceKeys: keySpace(t, w.pool),
		Sealer:    sealer, Issuer: testIssuer, Certificate: presented, ServerRoot: certificatePEM(presented),
		Delivery: briefDelivery(), Decisions: newCurrentDecisions(w.pool),
		Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
		TokenURL: testTokenURL, Identity: issuer,
	})
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	base := "https://" + lis.Addr().String()

	d := registeredDevice(t, w, base)
	const id = "decl-clustergaram-reviewer"
	_, _, err = botpg.New(w.pool, keySpace(t, w.pool)).Declare(ctx, d.instance, id, object(t, "reviewer"))
	require.NoError(t, err)
	placed := bot.BotGRN(w.org.Identifier, id)

	key := dpoptest.NewKey(t)
	status, answer := d.exchangeFor(t, placed, key, issuerURL, "iam:message.send")
	require.Equal(t, http.StatusOK, status, "%v %v", answer["error"], answer["error_description"])
	assert.Equal(t, "DPoP", answer["token_type"])
	token := answer["access_token"].(string)

	mail := sendTo(t, w.pool, placed, "mail-1", "read this")
	status, delivery, challenge := pollMailbox(t, base, placed, "DPoP "+token, proofFor(t, key, placed, token), "")
	require.Equal(t, http.StatusOK, status, challenge)
	attempts, _ := handOuts(t, w.pool, mail)
	assert.Equal(t, 1, attempts, "the mail was handed out")
	assert.NotEmpty(t, delivery.Cursor)

	_, err = chatpg.New(w.pool, keySpace(t, w.pool)).Post(ctx, w.org, w.owner.String(), false, chat.Draft{To: placed.String(), Body: "ping"})
	require.NoError(t, err)
	status, turn := pollChat(t, base, placed, key, token)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "ping", turn.Turn.Body)

	stranger := dpoptest.NewKey(t)
	status, _, _ = pollMailbox(t, base, placed, "DPoP "+token, proofFor(t, stranger, placed, token), "")
	assert.Equal(t, http.StatusUnauthorized, status, "a proof by another key")

	status, answer = d.exchangeFor(t, placed, key, issuerURL, "iam:message.send iam:bot.chat")
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "invalid_scope", answer["error"])
	status, answer = d.exchangeFor(t, placed, key, string(testIssuer), "iam:message.send")
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "invalid_target", answer["error"], "the machine listener's origin is not garam's audience")
}
