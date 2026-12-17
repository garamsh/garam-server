package integration_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
)

// botReader is a browser-facing listener over the execution stack's
// database that serves the bot reads, which the stack's own browser
// server holds no bot store for. Sessions are rows, so the stack's
// cookies sign in here too.
func botReader(t *testing.T, s *executionStack) string {
	t.Helper()
	srv := api.NewServer(userpg.New(s.pool), orgpg.New(s.pool), botpg.NewExecutionStore(s.pool), nil, nil,
		authnpg.NewSessionStore(s.pool), nil, nil, nil, nil, newCurrentDecisions(s.pool), nil, nil, api.Config{SessionTTL: time.Hour})
	browser := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{ErrorHandlerFunc: api.BindingError}))
	t.Cleanup(browser.Close)
	return browser.URL
}

// readBots answers getBot for s.bot and listBots, as the
// member.
func readBots(t *testing.T, url string, s *executionStack) (apigen.Bot, map[string]apigen.Bot) {
	t.Helper()
	get := func(path string, into any) {
		req, err := http.NewRequest(http.MethodGet, url+path, nil)
		require.NoError(t, err)
		req.AddCookie(s.member)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		require.NoError(t, json.Unmarshal(body, into))
	}
	var one apigen.Bot
	get("/v1/orgs/acme/bots/"+s.bot.Identifier, &one)
	var all apigen.BotPage
	get("/v1/orgs/acme/bots", &all)
	byGRN := make(map[string]apigen.Bot, len(all.Bots))
	for _, a := range all.Bots {
		byGRN[a.Grn] = a
	}
	return one, byGRN
}

// TestBotRead_AnswersTheGenerationLastActivated reads the stack's
// bot before any activation, after its first and second, and after
// the second is deactivated, through both bot reads. The generation
// is absent until the first activation, then the latest one's, and a
// deactivation leaves it: it names the generation last activated, not
// one still admitted. A bot of the organization never activated is
// the control on the list: it carries none.
func TestBotRead_AnswersTheGenerationLastActivated(t *testing.T) {
	p := pool(t)
	s := newExecutionStack(t, p)
	url := botReader(t, s)

	one, all := readBots(t, url, s)
	assert.Nil(t, one.Generation, "never activated")
	require.Contains(t, all, s.bot.String())
	assert.Nil(t, all[s.bot.String()].Generation)

	first := s.activated(t, "g-1", generationOf(1), nil, s.forwarded)
	one, all = readBots(t, url, s)
	require.NotNil(t, one.Generation)
	assert.Equal(t, string(generationOf(1)), *one.Generation)
	assert.Equal(t, one.Generation, all[s.bot.String()].Generation, "the list answers what the read does")

	second := s.activated(t, "g-2", generationOf(2), &first.ActivationId, s.forwarded)
	one, _ = readBots(t, url, s)
	require.NotNil(t, one.Generation)
	assert.Equal(t, string(generationOf(2)), *one.Generation, "the latest activation's")

	got := s.deactivate(t, second.ActivationId)
	require.Equal(t, http.StatusOK, got.status, got.body)
	one, all = readBots(t, url, s)
	require.NotNil(t, one.Generation)
	assert.Equal(t, string(generationOf(2)), *one.Generation, "a deactivation leaves the generation last activated")

	quiet := seedBot(t, botpg.NewExecutionStore(p), s.acme)
	_, all = readBots(t, url, s)
	require.Contains(t, all, quiet.String(), "the bot never activated is listed")
	assert.Nil(t, all[quiet.String()].Generation, "control: a bot never activated carries none")
}
