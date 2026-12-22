package machineapi_test

import (
	"net/http"
	neturl "net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
)

// TestServer_ReportsTheStateTheBodyNamesAndParsesItFirst covers what
// this surface adds to a state report: it reads the caller off the
// connection, the bot off the path, and the state out of the body as
// a state this domain recognises. A word the domain does not name is
// refused here and never reaches the service, which is what the
// accepted report beside it shows — without it the refusal would hold
// as readily for a surface that stores nothing.
//
// Both routes are driven, because what separates them is which of the
// two facts a body may move and nothing else would catch them crossed.
func TestServer_ReportsTheStateTheBodyNamesAndParsesItFirst(t *testing.T) {
	operator := operatorGRN("acme")
	held := botGRN("acme", "0a1b2c3d4e5f6071")
	bots := &botService{}
	url, client := listener(t, bots, nil, &messageService{}, unwatched(t), &decider{}, &roster{}, operator)
	// The bot reports its own runtime state, presenting its own token.
	botURL, self := listener(t, bots, nil, &messageService{}, unwatched(t), &decider{}, &roster{}, held)
	provisioning := url + "/bots/" + neturl.PathEscape(held.String()) + "/provisioning-state"
	runtime := botURL + "/bots/" + neturl.PathEscape(held.String()) + "/runtime-state"

	status, body := send(t, client, http.MethodPost, provisioning, `{"epoch":3,"state":"ready"}`)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Empty(t, body, "a recorded report answers with nothing")
	assert.Equal(t, []stateReport{{call: call{operator: operator, subject: held}, epoch: 3, state: "ready"}},
		bots.provisioning, "the caller is what the token named and the bot is what the path named")

	status, body = send(t, self, http.MethodPost, runtime, `{"epoch":3,"state":"connected"}`)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, []stateReport{{call: call{operator: held, subject: held}, epoch: 3, state: "connected"}},
		bots.runtime)

	// Each route carries one of the two facts. The other's vocabulary
	// is not a state it recognises, so it is refused rather than
	// written into the wrong field.
	refused := map[string]struct {
		client *http.Client
		url    string
		body   string
	}{
		"a provisioning state this domain does not name": {client, provisioning, `{"epoch":3,"state":"running"}`},
		"a runtime state on the provisioning route":      {client, provisioning, `{"epoch":3,"state":"connected"}`},
		"a runtime state this domain does not name":      {self, runtime, `{"epoch":3,"state":"alive"}`},
		"a provisioning state on the runtime route":      {self, runtime, `{"epoch":3,"state":"ready"}`},
		"a body that is not an object":                   {self, runtime, `"connected"`},
	}
	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			status, body := send(t, tt.client, http.MethodPost, tt.url, tt.body)
			assert.Equal(t, http.StatusBadRequest, status)
			assert.Contains(t, body, `"kind":"invalid_argument"`)
		})
	}
	assert.Len(t, bots.provisioning, 1, "a report the surface could not parse reached the service")
	assert.Len(t, bots.runtime, 1, "a report the surface could not parse reached the service")

	// What the service refuses carries its kind rather than a status
	// invented at the boundary. A stale epoch is the one this surface
	// has no way to detect itself.
	bots.err = bot.ErrStaleEpoch
	status, body = send(t, client, http.MethodPost, provisioning, `{"epoch":1,"state":"ready"}`)
	assert.Equal(t, http.StatusConflict, status)
	assert.JSONEq(t, `{"kind":"failed_precondition","message":"`+bot.ErrStaleEpoch.Error()+`"}`, body)

	status, body = send(t, self, http.MethodPost, runtime, `{"epoch":1,"state":"connected"}`)
	assert.Equal(t, http.StatusConflict, status)
	assert.JSONEq(t, `{"kind":"failed_precondition","message":"`+bot.ErrStaleEpoch.Error()+`"}`, body)
}

// TestServer_ReportsBotPresenceFromTheBotItself shows what the
// surface adds to a presence report: the caller from the connection,
// the bot from the path, and a status the presence domain names.
func TestServer_ReportsBotPresenceFromTheBotItself(t *testing.T) {
	held := botGRN("acme", "0a1b2c3d4e5f6071")
	bots := &botService{}
	botURL, self := listener(t, bots, nil, &messageService{}, unwatched(t), &decider{}, &roster{}, held)
	route := botURL + "/bots/" + neturl.PathEscape(held.String()) + "/presence"

	status, body := send(t, self, http.MethodPut, route, `{"epoch":3,"status":"online"}`)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, []stateReport{{call: call{operator: held, subject: held}, epoch: 3, state: "online"}}, bots.presence)

	status, body = send(t, self, http.MethodPut, route, `{"epoch":3,"status":"working"}`)
	require.Equal(t, http.StatusNoContent, status, body)
	require.Len(t, bots.presence, 2)
	assert.Equal(t, "working", bots.presence[1].state, "a cluster's bot says it is at work")

	for name, payload := range map[string]string{
		"a status the domain does not name": `{"epoch":3,"status":"busy"}`,
		"a body that is not an object":      `"online"`,
	} {
		t.Run(name, func(t *testing.T) {
			status, body := send(t, self, http.MethodPut, route, payload)
			assert.Equal(t, http.StatusBadRequest, status, body)
		})
	}
	assert.Len(t, bots.presence, 2, "a report the surface could not parse reached the service")

	bots.err = bot.ErrStaleEpoch
	status, _ = send(t, self, http.MethodPut, route, `{"epoch":1,"status":"away"}`)
	assert.Equal(t, http.StatusConflict, status)
}

// TestServer_RefusesAnotherBotsPresenceReport sends a report for one
// bot over another bot's connection. The surface hands the service
// the caller the connection proved and the bot the path named, which
// is what lets the service refuse the pair, and what the service
// refuses answers as forbidden with nothing recorded as accepted.
func TestServer_RefusesAnotherBotsPresenceReport(t *testing.T) {
	held := botGRN("acme", "0a1b2c3d4e5f6071")
	other := botGRN("acme", "1b2c3d4e5f607182")
	bots := &botService{err: bot.ErrNotTheBot}
	url, client := listener(t, bots, nil, &messageService{}, unwatched(t), &decider{}, &roster{}, other)
	route := url + "/bots/" + neturl.PathEscape(held.String()) + "/presence"

	status, body := send(t, client, http.MethodPut, route, `{"epoch":1,"status":"online"}`)

	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, []stateReport{{call: call{operator: other, subject: held}, epoch: 1, state: "online"}},
		bots.presence, "the service saw the caller and the bot apart")
}
