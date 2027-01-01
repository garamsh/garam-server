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
	"strings"
	"testing"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/signer"
)

// TestServiceToken_IsSignedForABotItsDeclarationNames exchanges a bot's
// token at the listener `serve machine` builds, over Postgres, and
// verifies the answer under the issuer's published key (ADR-0209).
func TestServiceToken_IsSignedForABotItsDeclarationNames(t *testing.T) {
	p := pool(t)
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	issuer, err := identity.NewIssuer(issuerURL, key, authnpg.NewSessionStore(p), nil)
	require.NoError(t, err)
	deployments, err := app.ParseDeployments(
		[]byte(`{"codehub":{"server":"https://codehub.example.com","audience":"codehub-prod"}}`))
	require.NoError(t, err)
	presented := loopbackCertificate(t)
	srv, err := cli.NewMachineServer(p, cli.MachineConfig{
		SpaceKeys: keySpace(t, p),
		Issuer:    testIssuer, Certificate: presented, ServerRoot: certificatePEM(presented),
		Delivery: briefDelivery(), Decisions: newCurrentDecisions(p),
		Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
		TokenURL: testTokenURL, Identity: issuer, Deployments: deployments,
	})
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })

	a := connectedActors(t, p, 1)[0]
	declared, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"reviewer"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code"},"permissions":{"services":[
		{"name":"codehub","server":"https://codehub.example.com","audience":"codehub-prod","scope":["codehub:repo.read"]}]}}}`))
	require.NoError(t, err)
	_, _, err = botpg.New(p, keySpace(t, p)).Declare(context.Background(), a.g, "reviewer", declared)
	require.NoError(t, err)
	process := anotherProcess(t, p, a, "reviewer")

	client, _ := tokenClient(t)
	exchange := func(nonce string) (*http.Response, []byte) {
		form := url.Values{
			"grant_type":           {bot.GrantTypeTokenExchange},
			"subject_token":        {process.token},
			"subject_token_type":   {bot.TokenTypeAccessToken},
			"requested_token_type": {bot.TokenTypeJWT},
			"audience":             {"codehub-prod"},
		}
		req, err := http.NewRequest(http.MethodPost, "https://"+lis.Addr().String()+"/oauth/token",
			strings.NewReader(form.Encode()))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(dpop.Header, process.key.Proof(t, http.MethodPost, testTokenURL, nonce, process.token))
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp, body
	}
	first, _ := exchange("")
	resp, body := exchange(first.Header.Get(dpop.NonceHeader))
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	var answer struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.Unmarshal(body, &answer))

	published, err := key.JWKS()
	require.NoError(t, err)
	var set jose.JSONWebKeySet
	require.NoError(t, json.Unmarshal(published, &set))
	signed, err := jose.ParseSigned(answer.AccessToken, []jose.SignatureAlgorithm{jose.RS256})
	require.NoError(t, err)
	payload, err := signed.Verify(set.Keys[0].Key)
	require.NoError(t, err)
	var claims map[string]any
	require.NoError(t, json.Unmarshal(payload, &claims))
	assert.Equal(t, issuerURL, claims["iss"])
	assert.Equal(t, process.g.String(), claims["sub"])
	assert.Equal(t, "codehub-prod", claims["aud"])
	assert.Equal(t, map[string]any{"sub": a.g.String()}, claims["act"])
	assert.NotContains(t, claims, "cnf", "the token is bound to no key")
	assert.InDelta(t, 3600, claims["exp"].(float64)-claims["iat"].(float64), 5)
}
