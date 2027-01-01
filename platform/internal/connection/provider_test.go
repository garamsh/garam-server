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
	assert.False(t, both.List[0].ChosenThereForEveryone)

	marked, err := connection.LoadProviders(write(`{"redirectUrl":"https://garam.example/cb","providers":[{` +
		provider + `,"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp"},
		"personOnly":true,"everyScope":true,"chosenThereForEveryone":true}]}`))
	require.NoError(t, err)
	assert.True(t, marked.List[0].PersonOnly)
	assert.True(t, marked.List[0].EveryScope)
	assert.True(t, marked.List[0].ChosenThereForEveryone)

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

// A provider that is garam's own Slack app names its ID and its signing
// secrets in files, beside a client and the permissions it was registered
// with, and its token has no host to go to (ADR-0478 decision 1).
func TestLoadProviders_ReadsGaramsSlackApp(t *testing.T) {
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		return path
	}
	client, old, next, empty := file("client", "client-secret"), file("old", "signing\n"), file("next", "signing-next"), file("empty", "\n")
	redirect := "https://garam.example/api/v1/connections/callback"
	load := func(id, slackApp, more string) (connection.Providers, error) {
		return connection.LoadProviders(file("providers.json", `{"redirectUrl":"`+redirect+`","providers":[{"id":"`+id+`",
			"authorizationEndpoint":"https://slack.example/a","tokenEndpoint":"https://slack.example/t","clientId":"c",
			"clientSecretFile":"`+client+`","scopes":["chat:write"],"slackApp":`+slackApp+`}`+more+`]}`))
	}

	got, err := load("slack", `{"appId":"A1","signingSecretFile":"`+old+`","nextSigningSecretFile":"`+next+`"}`, "")
	require.NoError(t, err)
	assert.Equal(t, &connection.SlackApp{ID: "A1", SigningSecrets: [][]byte{[]byte("signing"), []byte("signing-next")}}, got.List[0].SlackApp)
	assert.True(t, got.List[0].Called(), "its token is handed to no gateway")

	assert.Equal(t, "https://garam.example/api/v1/slack/link/callback", got.SlackLinkURL())
	assert.Equal(t, "https://garam.example/api/slack/pictures/0f", got.SlackPictureURL("0f"))

	one := `{"appId":"A1","signingSecretFile":"` + old + `"}`
	for name, c := range map[string][2]string{
		"no app's ID":                  {`{"signingSecretFile":"` + old + `"}`, ""},
		"what is no app's ID":          {`{"appId":"garam","signingSecretFile":"` + old + `"}`, ""},
		"no signing secret":            {`{"appId":"A1"}`, ""},
		"an empty signing secret":      {`{"appId":"A1","signingSecretFile":"` + empty + `"}`, ""},
		"a file that is not there":     {`{"appId":"A1","signingSecretFile":"` + old + `-gone"}`, ""},
		"hosts beside it":              {one + `,"hosts":["slack.example"]`, ""},
		"no permissions":               {one + `,"scopes":[]`, ""},
		"no client secret":             {one + `,"clientSecretFile":""`, ""},
		"a second provider that is it": {one, `,{"id":"other","authorizationEndpoint":"https://slack.example/a","tokenEndpoint":"https://slack.example/t","clientId":"c","clientSecretFile":"` + client + `","scopes":["a"],"slackApp":` + one + `}`},
	} {
		_, err := load("slack", c[0], c[1])
		assert.Error(t, err, name)
	}
	redirect = "https://garam.example/cb"
	_, err = load("slack", one, "")
	assert.Error(t, err, "garam cannot tell its other address")
}

// A provider that asks to be named says by what name, at which address and
// with which mark, and is one a bot calls.
func TestLoadProviders_ReadsWhatAProviderAsksToBeShown(t *testing.T) {
	load := func(entry string) (connection.Providers, error) {
		path := filepath.Join(t.TempDir(), "providers.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"redirectUrl":"https://garam.example/cb","providers":[{
			"id":"t","authorizationEndpoint":"https://t.example/a","tokenEndpoint":"https://t.example/t","clientId":"c",`+
			entry+`}]}`), 0o600))
		return connection.LoadProviders(path)
	}
	const called = `"issuer":"https://t.example","mcpServer":{"url":"https://mcp.t.example/mcp"},`

	got, err := load(called + `"attribution":{"name":"Notes","url":"https://notes.example","mark":"notes"}`)
	require.NoError(t, err)
	assert.Equal(t, &connection.Attribution{Name: "Notes", URL: "https://notes.example", Mark: "notes"},
		got.List[0].Attribution)

	for name, entry := range map[string]string{
		"no name":             called + `"attribution":{"url":"https://notes.example","mark":"notes"}`,
		"no mark":             called + `"attribution":{"name":"Notes","url":"https://notes.example"}`,
		"no url":              called + `"attribution":{"name":"Notes","mark":"notes"}`,
		"over http":           called + `"attribution":{"name":"Notes","url":"http://notes.example","mark":"notes"}`,
		"a name of two lines": called + `"attribution":{"name":"Notes\nmore","url":"https://notes.example","mark":"notes"}`,
		"a url of two lines":  called + `"attribution":{"name":"Notes","url":"https://notes.example\nmore","mark":"notes"}`,
		"not called":          `"hosts":["t.example"],"attribution":{"name":"Notes","url":"https://notes.example","mark":"notes"}`,
	} {
		_, err := load(entry)
		assert.ErrorContains(t, err, "has an attribution", name)
	}
}
