package connection_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
)

// TestLoadProviders_ReadsTheDeploymentsProvidersAndRefusesAnyNotOverHTTPS
// holds ADR 0342 decision 2: the providers file names each provider's
// https endpoints, its client or a registration endpoint, and its hosts;
// the client secret comes from a file of its own, and the header
// defaults to a bearer token in Authorization.
func TestLoadProviders_ReadsTheDeploymentsProvidersAndRefusesAnyNotOverHTTPS(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	require.NoError(t, os.WriteFile(secret, []byte("client-secret\n"), 0o600))
	write := func(body string) string {
		path := filepath.Join(dir, "providers.json")
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		return path
	}

	got, err := connection.LoadProviders(write(`{"redirectUrl":"https://garam.example/api/v1/connections/callback",
		"providers":[{"id":"tracker","authorizationEndpoint":"https://tracker.example/authorize",
		"tokenEndpoint":"https://tracker.example/token","clientId":"garam","clientSecretFile":"` + secret + `",
		"hosts":["api.tracker.example"]},
		{"id":"mail","displayName":"Mail","authorizationEndpoint":"https://mail.example/authorize",
		"tokenEndpoint":"https://mail.example/token","registrationEndpoint":"https://mail.example/register",
		"hosts":["mail.example"],"header":{"name":"X-Token","scheme":""}}]}`))
	require.NoError(t, err)
	require.Len(t, got.List, 2)
	assert.Equal(t, "client-secret", got.List[0].ClientSecret)
	assert.Equal(t, "tracker", got.List[0].DisplayName)
	assert.Equal(t, connection.Header{Name: "Authorization", Scheme: "Bearer"}, got.List[0].Header)
	assert.Equal(t, connection.Header{Name: "X-Token"}, got.List[1].Header)

	const provider = `"id":"t","authorizationEndpoint":"https://t.example/a",
		"tokenEndpoint":"https://t.example/t","clientId":"c"`
	both, err := connection.LoadProviders(write(`{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
		`,"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp","resource":"https://mcp.t.example/mcp"},
		"sameServiceAs":["u"]},{` + strings.Replace(provider, `"t"`, `"u"`, 1) + `,"hosts":["t.example"],"sameServiceAs":["t"]}]}`))
	require.NoError(t, err)
	assert.Equal(t, "https://mcp.t.example/mcp", both.List[0].MCP.URL)
	assert.Nil(t, both.List[1].MCP)
	assert.False(t, both.List[0].PersonOnly)
	assert.False(t, both.List[0].EveryScope)

	marked, err := connection.LoadProviders(write(`{"redirectUrl":"https://garam.example/cb","providers":[{` +
		provider + `,"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp"},
		"personOnly":true,"everyScope":true}]}`))
	require.NoError(t, err)
	assert.True(t, marked.List[0].PersonOnly)
	assert.True(t, marked.List[0].EveryScope)

	for name, body := range map[string]string{
		"an http endpoint": `{"redirectUrl":"https://garam.example/cb","providers":[{"id":"t",
			"authorizationEndpoint":"http://t.example/a","tokenEndpoint":"https://t.example/t","clientId":"c","hosts":["t.example"]}]}`,
		"no client": `{"redirectUrl":"https://garam.example/cb","providers":[{"id":"t",
			"authorizationEndpoint":"https://t.example/a","tokenEndpoint":"https://t.example/t","hosts":["t.example"]}]}`,
		"no host": `{"redirectUrl":"https://garam.example/cb","providers":[{"id":"t",
			"authorizationEndpoint":"https://t.example/a","tokenEndpoint":"https://t.example/t","clientId":"c"}]}`,
		"no redirect URL": `{"providers":[]}`,
		"hosts and an mcpServer": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"hosts":["t.example"],"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp"}}]}`,
		"an mcpServer over http": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"issuer":"https://t.example","mcpServer":{"url":"http://mcp.t.example/mcp"}}]}`,
		"an mcpServer with no issuer": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"mcpServer":{"url":"https://mcp.t.example/mcp"}}]}`,
		"a resource with a fragment": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp","resource":"https://t.example/#a"}}]}`,
		"a same service that is not there": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"hosts":["t.example"],"sameServiceAs":["u"]}]}`,
		"a same service that does not name it back": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"hosts":["t.example"],"sameServiceAs":["u"]},{` + strings.Replace(provider, `"t"`, `"u"`, 1) + `,"hosts":["t.example"]}]}`,
		"personOnly beside a way to the service that is not": `{"redirectUrl":"https://garam.example/cb","providers":[{` +
			provider + `,"mcpServer":{"url":"https://mcp.example/mcp"},"issuer":"https://as.example","personOnly":true,` +
			`"sameServiceAs":["u"]},{` + strings.Replace(provider, `"t"`, `"u"`, 1) +
			`,"hosts":["t.example"],"sameServiceAs":["t"]}]}`,
		"personOnly with no mcpServer": `{"redirectUrl":"https://garam.example/cb","providers":[{` + provider +
			`,"hosts":["t.example"],"personOnly":true}]}`,
		"an unknown field": `{"redirectUrl":"https://garam.example/cb","providers":[],"clientSecret":"x"}`,
	} {
		_, err := connection.LoadProviders(write(body))
		assert.Error(t, err, name)
	}
}
