package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
)

// TestPublicTokenEndpoint_ACallerOutsideRegistersAndExchangesThere
// holds ADR-0214 on the shipped listener, whose issuer's host is not
// the token URL's: a registration answers the issuer's URL, an exchange
// posted there is accepted naming either URL or the issuer, and one
// naming a foreign origin is refused.
func TestPublicTokenEndpoint_ACallerOutsideRegistersAndExchangesThere(t *testing.T) {
	const issuer message.Issuer = "https://machine.public.test:8443"
	ctx := context.Background()
	p := pool(t)
	_, sealer := keyEncryptionKey(t)
	presented := loopbackCertificate(t)
	srv, err := cli.NewMachineServer(p, cli.MachineConfig{
		SpaceKeys:   keySpace(t, p),
		Sealer:      sealer,
		Issuer:      issuer,
		Certificate: presented,
		ServerRoot:  certificatePEM(presented),
		Delivery:    briefDelivery(),
		Decisions:   newCurrentDecisions(p),
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
		TokenURL:    testTokenURL,
	})
	require.NoError(t, err)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })

	// The public name reaches the listener, as a passthrough would.
	client := anonymousMachineClient(t)
	client.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, lis.Addr().String())
	}

	instance := declarationRecords(t, p, 1)[0]
	registration, err := app.NewSecret(app.RegistrationTokenPrefix)
	require.NoError(t, err)
	_, err = apppg.New(p).IssueRegistrationToken(ctx, instance, app.HashSecret(registration), time.Hour)
	require.NoError(t, err)
	private, err := rsa.GenerateKey(rand.Reader, app.MinKeyBits)
	require.NoError(t, err)
	request, err := json.Marshal(map[string]any{
		"registrationToken": registration,
		"jwk":               jose.JSONWebKey{Key: &private.PublicKey, Algorithm: "RS256", Use: "sig"},
	})
	require.NoError(t, err)
	resp, err := client.Post(string(issuer)+"/cluster-connection/v1alpha1/registrations",
		"application/json", strings.NewReader(string(request)))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var registered struct {
		TokenURL string `json:"tokenUrl"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&registered))
	require.Equal(t, string(issuer)+"/oauth/token", registered.TokenURL)

	exchange := func(aud string) int {
		resp, err := client.PostForm(registered.TokenURL, url.Values{
			"grant_type":            {"client_credentials"},
			"client_id":             {instance.String()},
			"client_assertion_type": {operator.ClientAssertionTypeJWT},
			"client_assertion":      {assertion(t, private, instance, aud, freshJTI(t), time.Now())},
		})
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}
	for _, aud := range []string{registered.TokenURL, string(issuer), testTokenURL} {
		assert.Equal(t, http.StatusOK, exchange(aud), aud)
	}
	assert.Equal(t, http.StatusBadRequest, exchange("https://other.test/oauth/token"))
}
