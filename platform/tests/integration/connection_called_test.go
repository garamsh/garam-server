package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

const calledResource = "https://mcp.tracker.example/mcp"

// fakeCaller is a connected service's tools. It refuses the tokens
// named in refused, and holds back its answers to a refused call until
// held calls were refused.
type fakeCaller struct {
	mu       sync.Mutex
	tools    []connection.Tool
	down     bool
	refused  map[string]bool
	held     int
	together chan struct{}
	listed   int
	calls    []string // the tokens of the calls it did
	reading  chan struct{}
	release  chan struct{}
	during   func()             // run while a call is away
	answer   *connection.Answer // what every call is answered
	sent     []string           // the token of every call handed over
	deadline time.Time          // the last call's context's
}

func newFakeCaller() *fakeCaller {
	return &fakeCaller{refused: map[string]bool{}, together: make(chan struct{}),
		tools: []connection.Tool{tool("search", true), tool("create", false)}}
}

func tool(name string, reads bool) connection.Tool {
	return connection.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`), Reads: reads}
}

func (f *fakeCaller) Tools(_ context.Context, at connection.Endpoint) ([]connection.Tool, error) {
	f.mu.Lock()
	f.listed++
	reading, release := f.reading, f.release
	refused, down, tools := f.refused[at.Token], f.down, slices.Clone(f.tools)
	f.mu.Unlock()
	if reading != nil {
		reading <- struct{}{}
		<-release
	}
	switch {
	case refused:
		return nil, connection.ErrTokenRefused
	case down:
		return nil, connection.ErrProviderUnavailable
	}
	return tools, nil
}

func (f *fakeCaller) Call(ctx context.Context, at connection.Endpoint, _ connection.Work, _ string, _ json.RawMessage) connection.Answer {
	f.mu.Lock()
	during := f.during
	f.during = nil
	f.sent = append(f.sent, at.Token)
	f.deadline, _ = ctx.Deadline()
	f.mu.Unlock()
	if during != nil {
		during()
	}
	f.mu.Lock()
	if f.answer != nil {
		defer f.mu.Unlock()
		return *f.answer
	}
	if f.refused[at.Token] {
		f.held--
		if f.held == 0 {
			close(f.together)
		}
		together := f.together
		f.mu.Unlock()
		<-together
		return connection.Answer{Outcome: connection.CallNeverRun, TokenRefused: true, Words: "the-service-words"}
	}
	defer f.mu.Unlock()
	f.calls = append(f.calls, at.Token)
	return connection.Answer{Outcome: connection.CallDone, Result: json.RawMessage(`{"content":[]}`)}
}

func (f *fakeCaller) listings() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listed
}

// calledStack is a connectionStack whose provider "called" has an MCP
// server and whose "tracker" is a gateway's.
type calledStack struct {
	*connectionStack
	caller    *fakeCaller
	providers []connection.Provider
	cfg       connection.Config
}

func newCalledStack(t *testing.T) *calledStack {
	t.Helper()
	return calledStackOver(t, newConnectionStack(t))
}

// calledStackOver is newCalledStack over the stack given.
func calledStackOver(t *testing.T, on *connectionStack) *calledStack {
	t.Helper()
	s := &calledStack{connectionStack: on, caller: newFakeCaller()}
	called := s.provider.provider("called", false)
	called.Hosts = nil
	called.MCP = &connection.MCPServer{URL: calledResource, Resource: calledResource}
	called.Issuer = s.provider.srv.URL
	called.AccountField = "account.email"
	s.provider.extra = map[string]any{"account": map[string]any{"email": "ada@tracker.example"}}
	s.providers = []connection.Provider{called, s.provider.provider("tracker", false)}
	key := make([]byte, ca.KeySize)
	sealer, err := ca.NewAESGCMSealer(key)
	require.NoError(t, err)
	s.cfg = connection.Config{
		Providers: connection.Providers{RedirectURL: "https://garam.example/api/v1/connections/callback",
			List: s.providers},
		Sealer: sealer, Caller: s.caller, CallsPerMinute: 2, Switches: botrecordpg.New(s.pool),
		HTTPClient: s.provider.srv.Client(),
		Logger:     slog.New(slog.NewTextHandler(s.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:        func() time.Time { return s.now },
	}
	s.service = connection.NewService(connectionpg.New(s.pool), s.cfg)
	return s
}

func toolNames(tools []connection.Tool) []string {
	var out []string
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

// TestConnection_ACalledServicesTokenIsHandedToNoGateway holds ADR 0477
// decision 1: the token of a connection with tools is handed to nobody,
// whatever its list allows, and the account and the number of the
// connecting are kept.
func TestConnection_ACalledServicesTokenIsHandedToNoGateway(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)

	rec := s.connect(t, "called", "called")
	assert.Equal(t, "ada@tracker.example", rec.Account)
	assert.Equal(t, 1, s.caller.listings(), "the tools are read as the connection is made")
	s.connect(t, "tracker", "tracker")
	for _, name := range []string{"called", "tracker"} {
		_, err := s.service.SetAllowList(ctx, s.acme, name, connection.AllowList{All: true}, s.ada)
		require.NoError(t, err)
	}

	for _, name := range []string{"called", "tracker"} {
		_, err := s.service.SetBotConnection(ctx, s.acme, name, bot, connection.ValueAllow, s.ada)
		require.NoError(t, err)
	}
	_, err := s.service.AccessTokenFor(ctx, s.acme, "called", bot)
	assert.ErrorIs(t, err, connection.ErrNotAllowed)
	_, err = s.service.AccessTokenFor(ctx, s.acme, "tracker", bot)
	assert.NoError(t, err, "a gateway's connection is handed to the same bot")
	_, err = s.service.Tools(ctx, s.acme, "tracker")
	assert.ErrorIs(t, err, connection.ErrNotFound, "a gateway's connection has no tools")

	s.caller.tools = []connection.Tool{tool("other", true)}
	before, _, err := connectionpg.New(s.pool).Get(ctx, s.acme, "called")
	require.NoError(t, err)
	s.connect(t, "called", "called")
	listed, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Equal(t, "called", listed[0].Name)
	assert.Greater(t, listed[0].Number, before.Number)
	tools, err := s.service.Tools(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, []string{"other"}, toolNames(tools), "nothing is left of what it listed before")
}

// TestConnection_ReadsToolsAgainWhenTenMinutesOld holds ADR 0477
// decision 3.
func TestConnection_ReadsToolsAgainWhenTenMinutesOld(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.connect(t, "called", "called")
	read := func() []string {
		tools, err := s.service.Tools(ctx, s.acme, "called")
		require.NoError(t, err)
		return toolNames(tools)
	}

	s.caller.tools = []connection.Tool{tool("later", false)}
	s.now = s.now.Add(9 * time.Minute)
	require.Equal(t, []string{"search", "create"}, read())
	assert.Equal(t, 1, s.caller.listings())

	s.now = s.now.Add(2 * time.Minute)
	require.Equal(t, []string{"later"}, read())
	require.Equal(t, 2, s.caller.listings())

	s.caller.down = true
	s.now = s.now.Add(11 * time.Minute)
	assert.Equal(t, []string{"later"}, read(), "a list that cannot be read again stays")
	assert.Equal(t, 3, s.caller.listings())

	// One replica reads a list at a time.
	s.caller.down = false
	s.now = s.now.Add(11 * time.Minute)
	s.caller.reading, s.caller.release = make(chan struct{}), make(chan struct{})
	first := make(chan []string)
	go func() {
		tools, _ := s.service.Tools(ctx, s.acme, "called")
		first <- toolNames(tools)
	}()
	<-s.caller.reading
	other := connection.NewService(connectionpg.New(s.pool), s.cfg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := other.Tools(ctx, s.acme, "called")
		assert.NoError(t, err)
	}()
	select {
	case <-done:
	case <-s.caller.reading:
		t.Error("a second replica read the list being read")
	}
	close(s.caller.release)
	<-done
	assert.Equal(t, []string{"later"}, <-first)
}

// TestConnection_KeepsNothingListedBeforeItWasConnectedAgain holds that
// a list is of one connecting: connected again, the connection has none
// until one is read, and a reading that began before is not kept.
func TestConnection_KeepsNothingListedBeforeItWasConnectedAgain(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.connect(t, "called", "called")
	store := connectionpg.New(s.pool)
	first, _, err := store.Get(ctx, s.acme, "called")
	require.NoError(t, err)
	// Disconnected and made again, it repeats no number.
	require.NoError(t, s.service.Disconnect(ctx, s.acme, "called", s.ada))
	s.caller.down = true
	s.connect(t, "called", "called")
	_, err = s.service.Tools(ctx, s.acme, "called")
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	second, _, err := store.Get(ctx, s.acme, "called")
	require.NoError(t, err)
	require.Greater(t, second.Number, first.Number)

	_, err = store.ClaimToolRead(ctx, s.acme, "called", s.now, s.now.Add(time.Hour), s.now)
	require.NoError(t, err)
	require.NoError(t, store.PutToolList(ctx, s.acme, "called", first.Number,
		connection.ToolList{Tools: []connection.Tool{tool("stale", true)}, ReadAt: s.now}))
	list, err := store.ToolList(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Empty(t, list.Tools, "a list read as connected the first time")
	require.NoError(t, store.PutToolList(ctx, s.acme, "called", second.Number,
		connection.ToolList{Tools: []connection.Tool{tool("current", true)}, ReadAt: s.now}))
	list, err = store.ToolList(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, []string{"current"}, toolNames(list.Tools))
}

// TestConnection_LooksAgainForAToolItDoesNotKnow holds that a tool that
// is not in the list is looked for in one read again, and that names
// nobody knows do not have it read again and again.
func TestConnection_LooksAgainForAToolItDoesNotKnow(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.connect(t, "called", "called")
	s.caller.tools = []connection.Tool{tool("added", true)}
	s.now = s.now.Add(time.Minute)

	got, ok, err := s.service.Tool(ctx, s.acme, "called", "added")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.True(t, got.Reads)
	assert.Equal(t, 2, s.caller.listings())

	s.now = s.now.Add(time.Minute)
	_, ok, err = s.service.Tool(ctx, s.acme, "called", "absent")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 3, s.caller.listings())

	for i := range 20 {
		s.now = s.now.Add(time.Second)
		_, ok, err = s.service.Tool(ctx, s.acme, "called", fmt.Sprint("absent-", i))
		require.NoError(t, err)
		assert.False(t, ok)
	}
	assert.Equal(t, 3, s.caller.listings(), "a list this new is not read again")
}

// TestConnection_SaysAListCouldNotBeRead holds that a list never read
// is not answered as empty, and that a failed reading holds nobody off
// for long.
func TestConnection_SaysAListCouldNotBeRead(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.caller.down = true
	s.connect(t, "called", "called")

	_, err := s.service.Tools(ctx, s.acme, "called")
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	_, ok, err := s.service.Tool(ctx, s.acme, "called", "search")
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	assert.False(t, ok)
	assert.Equal(t, 1, s.caller.listings(), "a failed reading is not tried at once")

	s.caller.down = false
	s.now = s.now.Add(31 * time.Second)
	tools, err := s.service.Tools(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, []string{"search", "create"}, toolNames(tools))
}

// TestConnection_KeepsNoMoreOfAListThanABotTakes holds garam ADR 0223
// decision 5's cut.
func TestConnection_KeepsNoMoreOfAListThanABotTakes(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.caller.tools = []connection.Tool{tool("bad name", true), tool(strings.Repeat("a", 129), true),
		{Name: "noobject", InputSchema: json.RawMessage(`{"type":"string"}`)}, {Name: "noschema"},
		tool("kept", true), tool("kept", false)}
	for i := range 200 {
		s.caller.tools = append(s.caller.tools, tool(fmt.Sprint("t", i), false))
	}
	s.connect(t, "called", "called")

	tools, err := s.service.Tools(ctx, s.acme, "called")

	require.NoError(t, err)
	require.Len(t, tools, 128)
	assert.Equal(t, "kept", tools[0].Name)
	assert.True(t, tools[0].Reads)
	assert.Equal(t, "t0", tools[1].Name)

	marked := tool("marked", false)
	marked.Description = "a\x00b\x1b\u202ec\n\td"
	s.caller.tools = []connection.Tool{marked}
	s.connect(t, "called", "called")
	tools, err = s.service.Tools(ctx, s.acme, "called")
	require.NoError(t, err)
	require.Equal(t, []string{"marked"}, toolNames(tools))
	assert.Equal(t, "abc\n\td", tools[0].Description)

	big := tool("big", false)
	big.Description = strings.Repeat("a", 1<<20)
	s.caller.tools = []connection.Tool{tool("first", false), big, tool("last", false)}
	s.connect(t, "called", "called")
	tools, err = s.service.Tools(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, []string{"first"}, toolNames(tools), "a list ends at 1 MiB")
}

// TestConnection_LeavesOutOnlyTheToolTheDatabaseRefuses: one value the
// database does not take would keep the whole list from being stored.
func TestConnection_LeavesOutOnlyTheToolTheDatabaseRefuses(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	for name, value := range map[string]string{
		"a NUL":                     `"a\u0000b"`,
		"a high surrogate alone":    `"\ud800"`,
		"a low surrogate alone":     `"a\udc00"`,
		"two high surrogates":       `"\ud800\ud800"`,
		"a number past the range":   `1e200000`,
		"a number below the range":  `1e-200000`,
		"a zero of a huge exponent": `0.0e-200000`,
		"a number of many digits":   "0." + strings.Repeat("9", 200000),
		"bytes that are no UTF-8":   "\"\xff\"",
	} {
		t.Run(name, func(t *testing.T) {
			unstorable := tool("unstorable", false)
			unstorable.InputSchema = json.RawMessage(`{"type":"object","default":` + value + `}`)
			s.caller.tools = []connection.Tool{unstorable, tool("kept", false)}
			s.connect(t, "called", "called")

			tools, err := s.service.Tools(ctx, s.acme, "called")

			require.NoError(t, err)
			assert.Equal(t, []string{"kept"}, toolNames(tools))
		})
	}
	for name, value := range map[string]string{
		"a surrogate pair": `"\ud83d\ude00"`,
		"an escaped slash": `"\\ud800 \n"`,
		"a large number":   `1.7e308`,
		"a zero":           `0.0`,
	} {
		t.Run(name, func(t *testing.T) {
			storable := tool("storable", false)
			storable.InputSchema = json.RawMessage(`{"type":"object","default":` + value + `}`)
			s.caller.tools = []connection.Tool{storable}
			s.connect(t, "called", "called")

			tools, err := s.service.Tools(ctx, s.acme, "called")

			require.NoError(t, err)
			assert.Equal(t, []string{"storable"}, toolNames(tools))
		})
	}
}

// TestConnection_RenewsOnceForCallsRefusedTogether holds ADR 0477
// decision 8: two calls refused at once renew once, and the second uses
// the newer token.
func TestConnection_RenewsOnceForCallsRefusedTogether(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bots := botpg.NewExecutionStore(s.pool)
	one, two := seedBot(t, bots, s.acme), seedBot(t, bots, s.acme)
	s.connect(t, "called", "called")
	first, err := s.service.AccessToken(ctx, s.acme, "called")
	require.NoError(t, err)
	s.caller.refused[first.AccessToken], s.caller.held = true, 2

	var wg sync.WaitGroup
	for _, bot := range []grn.GRN{one, two} {
		wg.Go(func() {
			answer, err := s.service.Call(ctx, s.acme, "called", bot, "search", json.RawMessage(`{"q":"the-argument"}`))
			assert.NoError(t, err)
			assert.Equal(t, connection.CallDone, answer.Outcome)
		})
	}
	wg.Wait()

	assert.Equal(t, 1, s.provider.renewals)
	require.Len(t, s.caller.calls, 2)
	assert.Equal(t, s.caller.calls[0], s.caller.calls[1])
	assert.NotEqual(t, first.AccessToken, s.caller.calls[0])

	// A renewal the service refuses leaves the call never run.
	s.provider.refuse = true
	s.caller.refused[s.caller.calls[0]], s.caller.held, s.caller.together = true, 1, make(chan struct{})
	answer, err := s.service.Call(ctx, s.acme, "called", one, "search", json.RawMessage(`{"q":"the-argument"}`))
	require.NoError(t, err)
	assert.Equal(t, connection.CallNeverRun, answer.Outcome)
	listed, err := s.service.List(ctx, s.acme)
	require.NoError(t, err)
	assert.Equal(t, connection.StatusReconnectNeeded, listed[0].Status)
	answer, err = s.service.Call(ctx, s.acme, "called", two, "search", nil)
	assert.ErrorIs(t, err, connection.ErrReconnectNeeded)
	assert.Equal(t, connection.CallNeverHandedOver, answer.Outcome)

	logged := s.logs.String()
	require.NotEmpty(t, logged)
	for _, secret := range append([]string{"the-argument", "the-service-words"}, s.provider.secrets...) {
		assert.NotContains(t, logged, secret)
	}
}

// TestConnection_BoundsABotsCallsOfAConnection holds ADR 0477 decision
// 14.
func TestConnection_BoundsABotsCallsOfAConnection(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bots := botpg.NewExecutionStore(s.pool)
	one, two := seedBot(t, bots, s.acme), seedBot(t, bots, s.acme)
	s.connect(t, "called", "called")
	call := func(bot grn.GRN) error {
		_, err := s.service.Call(ctx, s.acme, "called", bot, "search", nil)
		return err
	}

	require.NoError(t, call(one))
	require.NoError(t, call(one))
	var exceeded *operator.Exceeded
	assert.ErrorAs(t, call(one), &exceeded)
	assert.NoError(t, call(two), "another bot has its own count")
	s.connect(t, "second", "called")
	_, err := s.service.Call(ctx, s.acme, "second", one, "search", nil)
	assert.NoError(t, err, "another connection has its own count")
	assert.Len(t, s.caller.calls, 4)
}

// TestConnection_AProviderKeepsItsFormWhileConnected holds that hosts
// and mcpServer are not swapped under a connection.
func TestConnection_AProviderKeepsItsFormWhileConnected(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	s.connect(t, "called", "called")
	require.NoError(t, s.service.CheckForms(ctx))

	swapped := s.cfg
	swapped.Providers.List = slices.Clone(s.providers)
	swapped.Providers.List[0].MCP, swapped.Providers.List[0].Hosts = nil, []string{"api.tracker.example"}
	err := connection.NewService(connectionpg.New(s.pool), swapped).CheckForms(ctx)

	assert.ErrorContains(t, err, "called")
}

// TestConnection_AsksTheProvidersEndpointsForItsResourceAndIssuer holds
// ADR 0477 decision 11: `resource` goes with the authorization, the
// exchange and the renewal; an answer of another issuer is refused; and
// no redirect of an endpoint is followed.
func TestConnection_AsksTheProvidersEndpointsForItsResourceAndIssuer(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	start := func() (connection.Flow, string, string) {
		location, err := s.service.Start(ctx, s.acme, s.ada, "called", "called", nil)
		require.NoError(t, err)
		u, err := url.Parse(location)
		require.NoError(t, err)
		assert.Equal(t, calledResource, u.Query().Get("resource"))
		state, code := s.provider.consent(t, location)
		flow, err := s.service.Take(ctx, s.ada, state)
		require.NoError(t, err)
		return flow, state, code
	}

	flow, state, code := start()
	_, err := finishConnecting(ctx, s.service, flow, state, code, "https://another.example")
	assert.ErrorIs(t, err, connection.ErrProviderRefused)
	assert.Empty(t, s.provider.resources, "the code is exchanged for nobody else's answer")

	flow, state, code = start()
	s.provider.extra = map[string]any{"iss": "https://another.example"}
	_, err = finishConnecting(ctx, s.service, flow, state, code, s.provider.srv.URL)
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)

	flow, state, code = start()
	s.provider.extra = map[string]any{"iss": s.provider.srv.URL}
	_, err = finishConnecting(ctx, s.service, flow, state, code, s.provider.srv.URL)
	require.NoError(t, err)
	s.now = s.now.Add(time.Hour)
	_, err = s.service.AccessToken(ctx, s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, []string{calledResource, calledResource, calledResource}, s.provider.resources)

	var reached int
	sink := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	t.Cleanup(sink.Close)
	moved := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(moved.Close)
	redirected := s.cfg
	redirected.Providers.List = slices.Clone(s.providers)
	redirected.Providers.List[0].Token = moved.URL
	s.service = connection.NewService(connectionpg.New(s.pool), redirected)
	flow, state, code = start()
	_, err = finishConnecting(ctx, s.service, flow, state, code, "")
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	assert.Zero(t, reached)
}

// reconnectAs disconnects the connection and makes one of that name of
// provider, as an administrator may while a call is away.
func (s *calledStack) reconnectAs(t *testing.T, name, provider string) {
	t.Helper()
	require.NoError(t, s.service.Disconnect(context.Background(), s.acme, name, s.ada))
	s.connect(t, name, provider)
}

// TestConnection_SendsNoTokenOfAnotherConnecting holds ADR 0477
// decision 9: a call, decided on one connecting, gets no token of a
// later one, whether of another service or of another account.
func TestConnection_SendsNoTokenOfAnotherConnecting(t *testing.T) {
	for _, provider := range []string{"tracker", "called"} {
		t.Run(provider, func(t *testing.T) {
			ctx := context.Background()
			s := newCalledStack(t)
			bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
			s.connect(t, "called", "called")
			first, err := s.service.AccessToken(ctx, s.acme, "called")
			require.NoError(t, err)
			s.caller.refused[first.AccessToken], s.caller.held = true, 1
			s.caller.during = func() { s.reconnectAs(t, "called", provider) }

			answer, err := s.service.Call(ctx, s.acme, "called", bot, "search", nil)

			require.NoError(t, err)
			assert.Equal(t, connection.CallNeverRun, answer.Outcome)
			assert.Equal(t, []string{first.AccessToken}, s.caller.sent)
		})
	}
}

// swapping runs swap once a bot is read as given a connection, between
// the decision made on it and the reading of its token.
type swapping struct {
	connection.Store
	swap func()
}

func (s *swapping) Given(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (bool, error) {
	given, err := s.Store.Given(ctx, org, name, bot)
	if swap := s.swap; swap != nil {
		s.swap = nil
		swap()
	}
	return given, err
}

// TestConnection_IssuesNoTokenOfAnotherConnecting holds that a gateway
// allowed a connection is not handed the token of what took its name.
func TestConnection_IssuesNoTokenOfAnotherConnecting(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	s.connect(t, "app", "tracker")
	_, err := s.service.SetAllowList(ctx, s.acme, "app", connection.AllowList{All: true}, s.ada)
	require.NoError(t, err)
	s.give(t, "app", bot)
	store := &swapping{Store: connectionpg.New(s.pool)}
	issuing := connection.NewService(store, s.cfg)
	store.swap = func() { s.reconnectAs(t, "app", "called") }

	token, err := issuing.AccessTokenFor(ctx, s.acme, "app", bot)

	assert.ErrorIs(t, err, connection.ErrNotFound)
	assert.Empty(t, token.AccessToken)
}

// TestConnection_RefusesAGatewayByTheRowToo holds that a process whose
// providers file still names hosts hands out no token of a connection
// garam calls, and calls none that was made for a gateway.
func TestConnection_RefusesAGatewayByTheRowToo(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	s.connect(t, "called", "called")
	s.connect(t, "tracker", "tracker")
	for _, name := range []string{"called", "tracker"} {
		_, err := s.service.SetAllowList(ctx, s.acme, name, connection.AllowList{All: true}, s.ada)
		require.NoError(t, err)
	}
	other := s.cfg
	other.Providers.List = slices.Clone(s.providers)
	other.Providers.List[0].MCP, other.Providers.List[0].Hosts = nil, []string{"api.tracker.example"}
	other.Providers.List[1].MCP, other.Providers.List[1].Hosts = s.providers[0].MCP, nil
	stale := connection.NewService(connectionpg.New(s.pool), other)

	_, err := stale.AccessTokenFor(ctx, s.acme, "called", bot)
	assert.ErrorIs(t, err, connection.ErrNotAllowed)
	answer, err := stale.Call(ctx, s.acme, "tracker", bot, "search", nil)
	assert.ErrorIs(t, err, connection.ErrNotFound)
	assert.Equal(t, connection.CallNeverHandedOver, answer.Outcome)
}

// TestConnection_SendsNoCallAgainWhoseOutcomeIsNotKnown holds ADR 0477
// decision 7.
func TestConnection_SendsNoCallAgainWhoseOutcomeIsNotKnown(t *testing.T) {
	ctx := context.Background()
	s := newCalledStack(t)
	bot := seedBot(t, botpg.NewExecutionStore(s.pool), s.acme)
	s.connect(t, "called", "called")
	s.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown}

	answer, err := s.service.Call(ctx, s.acme, "called", bot, "create", nil)

	require.NoError(t, err)
	assert.Equal(t, connection.CallNotKnown, answer.Outcome)
	assert.Len(t, s.caller.sent, 1)
	assert.Zero(t, s.provider.renewals)
	require.False(t, s.caller.deadline.IsZero())
	assert.LessOrEqual(t, time.Until(s.caller.deadline), 100*time.Second, "a call ends within two minutes")
}

// TestConnection_KeepsARenewalWhoseCallerLeft holds that new tokens are
// kept though who asked for them is gone, for the old ones are spent.
func TestConnection_KeepsARenewalWhoseCallerLeft(t *testing.T) {
	s := newCalledStack(t)
	s.connect(t, "called", "called")
	s.now = s.now.Add(time.Hour)
	ctx, leave := context.WithCancel(context.Background())
	s.provider.renewing = leave

	_, _ = s.service.AccessToken(ctx, s.acme, "called")

	s.provider.renewing = nil
	_, err := s.service.AccessToken(context.Background(), s.acme, "called")
	require.NoError(t, err)
	assert.Equal(t, 1, s.provider.renewals)
	s.now = s.now.Add(time.Hour)
	_, err = s.service.AccessToken(context.Background(), s.acme, "called")
	require.NoError(t, err, "the refresh token kept is the newest")
}

// TestConnection_KeepsNoOddNameOfAnAccount holds the bounds on the name
// a service answers.
func TestConnection_KeepsNoOddNameOfAnAccount(t *testing.T) {
	s := newCalledStack(t)
	for _, name := range []string{strings.Repeat("a", 4096), "ada\u202e", "ada\x00"} {
		s.provider.extra = map[string]any{"account": map[string]any{"email": name}}
		assert.Empty(t, s.connect(t, "called", "called").Account, "%q", name)
	}
}
