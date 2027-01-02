package machineapi_test

import (
	"crypto/tls"
	"net/http"
	neturl "net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
)

// anonymous is a client presenting no token at all.
func anonymous(t *testing.T) *http.Client {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		//nolint:gosec // the listener's own certificate is not under test.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
	}}}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

// routeRecorder is a machinegen.ServeMux that records the pattern of
// every route registered on it. The registration is the whole of what
// it is for and nothing is served through it, so ServeHTTP panics
// through the embedded interface.
type routeRecorder struct {
	http.Handler
	patterns []string
}

func (m *routeRecorder) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
}

// machineRoute is one operation as a caller sends it: the method, and
// the path with every parameter the specification names filled in.
type machineRoute struct{ method, path string }

// machineRoutes returns every route the generated server registers,
// keyed by the pattern it was registered under and with each path
// parameter replaced by what values gives for it. The set is read off
// that registration rather than listed: api/machine.yaml is what the
// generator reads, so an operation added there arrives here without
// anyone remembering to add it.
//
// How many there are is read a second way, off the generated
// interface, which declares one method per operation. A recording that
// dropped a registration would otherwise leave a smaller set that
// still passes, which is the shape of the defect this derivation is
// here to remove.
func machineRoutes(t *testing.T, values map[string]string) map[string]machineRoute {
	t.Helper()
	// The handler is never called, only wrapped, so there is nothing
	// for it to answer from.
	recorder := &routeRecorder{}
	machinegen.HandlerWithOptions((*machineapi.Server)(nil),
		machinegen.StdHTTPServerOptions{BaseRouter: recorder})

	routes := make(map[string]machineRoute, len(recorder.patterns))
	for _, pattern := range recorder.patterns {
		method, path, ok := strings.Cut(pattern, " ")
		require.True(t, ok, "the pattern %q names no method", pattern)
		routes[pattern] = machineRoute{method: method, path: fillPath(t, path, values)}
		// The routes that require a query parameter, which is read
		// before any boundary refuses the caller.
		if pattern == botMailboxAckRoute {
			routes[pattern] = machineRoute{method: method, path: routes[pattern].path + "?cursor=c-1"}
		}
		if pattern == botChatWatchRoute || pattern == botChatEarlierRoute {
			routes[pattern] = machineRoute{method: method, path: routes[pattern].path + "?claim_id=c-1"}
		}
	}
	operations := reflect.TypeOf((*machinegen.ServerInterface)(nil)).Elem().NumMethod()
	require.Len(t, routes, operations,
		"every operation the generated interface declares registers a route")
	return routes
}

// fillPath replaces each {parameter} in path with what values gives
// for it, escaped as a path segment because a GRN holds '/', and fails
// when it gives nothing. A parameter nothing names is a route this
// test would send somewhere else, and a route sent somewhere else is
// refused for the wrong reason.
func fillPath(t *testing.T, path string, values map[string]string) string {
	t.Helper()
	for {
		opened := strings.Index(path, "{")
		if opened < 0 {
			return path
		}
		closed := strings.Index(path[opened:], "}")
		require.Positive(t, closed, "the path %q opens a parameter it never closes", path)
		name := path[opened+1 : opened+closed]
		value, ok := values[name]
		require.True(t, ok, "the path parameter %q in %q has no value here", name, path)
		path = path[:opened] + neturl.PathEscape(value) + path[opened+closed+1:]
	}
}

// The client assertion exchange, keySetRoute, introspectionRoute,
// botMailboxRoute and the bot's chat are the operations reached without
// a token (ADR-0100, ADR-0101, ADR-0102, ADR-0141, ADR-0194, ADR-0360). They are named here so that what a reader
// checks is the exemption rather than the routes that are not exempt,
// which are whatever is left.
const (
	assertionExchangeRoute = http.MethodPost + " /oauth/token"
	keySetRoute            = http.MethodGet + " /message-signing-keys"
	introspectionRoute     = http.MethodPost + " /oauth/introspect"
	botMailboxRoute        = http.MethodPost + " /bots/{bot}/mailbox"
	botMailboxAckRoute     = http.MethodPost + " /bots/{bot}/mailbox/ack"
	botChatRoute           = http.MethodPost + " /bots/{bot}/chat"
	botChatReplyRoute      = http.MethodPost + " /bots/{bot}/chat/turns/{turn}/reply"
	botChatBeginRoute      = "POST /bots/{bot}/chat/turns/{turn}/begin"
	botChatForgetsRoute    = http.MethodGet + " /bots/{bot}/chat/forgets"
	botChatForgotRoute     = http.MethodDelete + " /bots/{bot}/chat/forgets/{conversation}"
	botChatWorkRoute       = http.MethodPut + " /bots/{bot}/chat/turns/{turn}/work"
	botChatWatchRoute      = http.MethodGet + " /bots/{bot}/chat/turns/{turn}/watch"
	botChatEarlierRoute    = http.MethodGet + " /bots/{bot}/chat/turns/{turn}/earlier"
)

// TestServer_TheExemptRoutesAreTheOnlyOnesAnUnauthenticatedCallerReaches
// holds that a client presenting no token reaches the exchange
// and the key set, each refusing on its
// own credential or answering, and is refused everywhere else, so what
// admitted it was the route and not a listener that stopped checking.
// No route enrols an operator (ADR-0117).
func TestServer_TheExemptRoutesAreTheOnlyOnesAnUnauthenticatedCallerReaches(t *testing.T) {
	caller := operatorGRN("acme")
	url, _ := listener(t, &botService{}, nil, &messageService{}, unwatched(t), &decider{}, &roster{}, caller)
	client := anonymous(t)

	// Every operation api/machine.yaml declares, read off the generated
	// registration rather than listed, so a route added without the
	// guard is caught here rather than in production: the listener
	// stopped making this refusal centrally, and each handler makes it
	// now.
	routes := machineRoutes(t, map[string]string{
		"bot":          botGRN("acme", "0a1b2c3d4e5f6071").String(),
		"instance":     "grn:acme/iam/instance/0000000000000001",
		"claim":        "c-1",
		"controller":   operatorGRN("acme").String(),
		"message":      "m-1",
		"ref":          "ref-1",
		"activation":   "00000000-0000-0000-0000-000000000001",
		"approval":     "00000000-0000-0000-0000-000000000002",
		"turn":         "00000000-0000-0000-0000-000000000003",
		"conversation": "00000000-0000-0000-0000-000000000004",
		"run":          "00000000-0000-0000-0000-000000000005",
	})
	// The client assertion exchange refuses on its own form, carrying
	// the assertion, rather than on a token.
	assertion, ok := routes[assertionExchangeRoute]
	require.True(t, ok, "the exemption names no operation the specification declares")
	delete(routes, assertionExchangeRoute)
	status, body := send(t, client, assertion.method, url+assertion.path, "")
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Contains(t, body, `"error":"invalid_request"`)

	// Introspection authenticates by a client assertion of its own, and
	// where no issuer is configured, as here, it is not registered: it
	// answers as a path the listener has no route for (ADR-0141).
	introspection, ok := routes[introspectionRoute]
	require.True(t, ok, "the exemption names no operation the specification declares")
	delete(routes, introspectionRoute)
	status, body = send(t, client, introspection.method, url+introspection.path, "")
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "404 page not found\n", body)

	// The bot's mailbox refuses on its own credential, a bot's token
	// sent as DPoP, rather than on the missing machine token
	// (ADR-0191).
	mailbox, ok := routes[botMailboxRoute]
	require.True(t, ok, "the exemption names no operation the specification declares")
	delete(routes, botMailboxRoute)
	status, body = send(t, client, mailbox.method, url+mailbox.path, "")
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Contains(t, body, "DPoP")

	// So is its acknowledgement.
	ack, ok := routes[botMailboxAckRoute]
	require.True(t, ok, "the exemption names no operation the specification declares")
	delete(routes, botMailboxAckRoute)
	status, body = send(t, client, ack.method, url+ack.path, "")
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Contains(t, body, "DPoP")

	// So are the bot's chat, its reply (ADR-0360) and the conversations
	// it has to forget (ADR-0413).
	for _, route := range []string{botChatRoute, botChatReplyRoute, botChatForgetsRoute, botChatForgotRoute, botChatBeginRoute,
		botChatWorkRoute, botChatWatchRoute, botChatEarlierRoute} {
		chat, ok := routes[route]
		require.True(t, ok, "the exemption names no operation the specification declares")
		delete(routes, route)
		status, body = send(t, client, chat.method, url+chat.path, "")
		assert.Equal(t, http.StatusUnauthorized, status, route)
		assert.Contains(t, body, "DPoP", route)
	}

	// The key set is public: a verifier anywhere reads it (ADR-0101).
	keySet, ok := routes[keySetRoute]
	require.True(t, ok, "the exemption names no operation the specification declares")
	delete(routes, keySetRoute)
	status, body = send(t, client, keySet.method, url+keySet.path, "")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `"kid":"`+string(stubKeyID)+`"`)

	// No body is sent, because a handler that reads one before it reads
	// the identity has already done work for a caller it has not
	// identified.
	for pattern, route := range routes {
		t.Run(pattern, func(t *testing.T) {
			status, body := send(t, client, route.method, url+route.path, "")
			assert.Equal(t, http.StatusUnauthorized, status)
			assert.Contains(t, body, "no machine identity")
		})
	}
}
