package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/connection/mcp"
)

// service is an MCP server: the SDK's, with a tools/call answered by
// call where one is set.
type service struct {
	*httptest.Server
	// reheader changes the header the tool "headed" asks for.
	reheader func()

	call func(w http.ResponseWriter, r *http.Request, id json.RawMessage)
	// list answers tools/list where it is set.
	list func(w http.ResponseWriter, r *http.Request, id json.RawMessage)

	mu     sync.Mutex
	tokens []string
	bodies []string
	calls  int
}

func newService(t *testing.T) *service {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "tracker", Version: "1"}, nil)
	object := map[string]any{"type": "object"}
	answer := func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "three issues"}}}, nil
	}
	server.AddTool(&sdk.Tool{Name: "search", Description: "Search issues.", InputSchema: object,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, answer)
	server.AddTool(&sdk.Tool{Name: "create", InputSchema: object, Annotations: &sdk.ToolAnnotations{}}, answer)
	server.AddTool(&sdk.Tool{Name: "unsaid", InputSchema: object}, answer)
	server.AddTool(&sdk.Tool{Name: "headed", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
		"q": map[string]any{"type": "string", "x-mcp-header": "Q"}}}}, answer)
	// Stateless, so that the newest protocol is spoken, the one the SDK
	// sends a call again under.
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server },
		&sdk.StreamableHTTPOptions{Stateless: true})

	s := &service{reheader: func() {
		server.AddTool(&sdk.Tool{Name: "headed", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"q": map[string]any{"type": "string", "x-mcp-header": "Other"}}}}, answer)
	}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var message struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(body, &message)
		s.mu.Lock()
		s.tokens = append(s.tokens, r.Header.Get("Authorization"))
		s.bodies = append(s.bodies, string(body))
		if message.Method == "tools/call" {
			s.calls++
		}
		s.mu.Unlock()
		if message.Method == "tools/call" && s.call != nil {
			s.call(w, r, message.ID)
			return
		}
		if message.Method == "tools/list" && s.list != nil {
			s.list(w, r, message.ID)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *service) endpoint() connection.Endpoint {
	return connection.Endpoint{URL: s.URL, Token: "secret-token",
		Header: connection.Header{Name: "Authorization", Scheme: "Bearer"}}
}

func caller(s *service, opts ...mcp.Option) *mcp.Caller {
	return mcp.New(append([]mcp.Option{mcp.WithTransport(s.Client().Transport)}, opts...)...)
}

func (s *service) search(c *mcp.Caller) connection.Answer {
	return c.Call(context.Background(), s.endpoint(), connection.Work{}, "search", json.RawMessage(`{"q":"open"}`))
}

// rpc answers a call with a JSON-RPC response holding member.
func rpc(member string) func(http.ResponseWriter, *http.Request, json.RawMessage) {
	return func(w http.ResponseWriter, _ *http.Request, id json.RawMessage) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,`+member+`}`)
	}
}

func TestTools_AreTheServicesAndReadOnlyByItsHintAlone(t *testing.T) {
	s := newService(t)

	tools, err := caller(s).Tools(context.Background(), s.endpoint())

	require.NoError(t, err)
	reads := map[string]bool{}
	for _, tool := range tools {
		reads[tool.Name] = tool.Reads
		assert.Contains(t, string(tool.InputSchema), `"type":"object"`)
	}
	assert.Equal(t, map[string]bool{"search": true, "create": false, "unsaid": false, "headed": false}, reads)
	for _, token := range s.tokens {
		assert.Equal(t, "Bearer secret-token", token)
	}
	for _, body := range s.bodies {
		for _, capability := range []string{`"roots"`, `"sampling"`, `"elicitation"`} {
			assert.NotContains(t, body, capability, "a client declares no capability")
		}
	}
}

func TestCall_AnswersTheResult(t *testing.T) {
	s := newService(t)

	got := s.search(caller(s))

	assert.Equal(t, connection.CallDone, got.Outcome)
	assert.Contains(t, string(got.Result), "three issues")
}

func TestCall_SaysNeverRunOnlyOfAnswersThatComeBeforeATool(t *testing.T) {
	statuses := map[int]connection.CallOutcome{400: connection.CallNeverRun, 401: connection.CallNeverRun,
		403: connection.CallNeverRun, 404: connection.CallNeverRun, 405: connection.CallNeverRun,
		413: connection.CallNeverRun, 415: connection.CallNeverRun, 422: connection.CallNeverRun,
		429: connection.CallNeverRun, 408: connection.CallNotKnown, 409: connection.CallNotKnown,
		500: connection.CallNotKnown, 502: connection.CallNotKnown, 503: connection.CallNotKnown}
	for status, want := range statuses {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			s := newService(t)
			s.call = func(w http.ResponseWriter, _ *http.Request, _ json.RawMessage) {
				http.Error(w, "the service's words", status)
			}

			got := s.search(caller(s))

			assert.Equal(t, want, got.Outcome)
			assert.Equal(t, status == 401, got.TokenRefused)
			assert.Contains(t, got.Words, "the service's words")
			assert.Equal(t, 1, s.calls)
		})
	}
	members := map[string]connection.CallOutcome{
		`"error":{"code":-32700,"message":"no"}`:                            connection.CallNeverRun,
		`"error":{"code":-32600,"message":"no"}`:                            connection.CallNeverRun,
		`"error":{"code":-32601,"message":"no"}`:                            connection.CallNeverRun,
		`"error":{"code":-32602,"message":"no"}`:                            connection.CallNeverRun,
		`"error":{"code":-32603,"message":"no"}`:                            connection.CallNotKnown,
		`"error":{"code":-32000,"message":"no"}`:                            connection.CallNotKnown,
		`"result":{"isError":true,"content":[{"type":"text","text":"no"}]}`: connection.CallNotKnown,
	}
	for member, want := range members {
		t.Run(member, func(t *testing.T) {
			s := newService(t)
			s.call = rpc(member)

			got := s.search(caller(s))

			assert.Equal(t, want, got.Outcome)
			assert.Equal(t, "no", got.Words)
		})
	}
}

func TestCall_IsNotKnownWhereTheAnswerIsNotHad(t *testing.T) {
	cases := map[string]func(http.ResponseWriter, *http.Request, json.RawMessage){
		"a lost connection": func(w http.ResponseWriter, _ *http.Request, _ json.RawMessage) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		},
		"no answer in time": func(_ http.ResponseWriter, r *http.Request, _ json.RawMessage) {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		},
		"too much of one": rpc(`"result":{"content":[{"type":"text","text":"` + strings.Repeat("a", 64<<10) + `"}]}`),
		"no message of one": func(w http.ResponseWriter, _ *http.Request, _ json.RawMessage) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "not json")
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			s.call = call

			began := time.Now()
			got := s.search(caller(s, mcp.WithBounds(time.Second, 32<<10)))

			assert.Less(t, time.Since(began), 5*time.Second, "an operation ends at its bound")
			assert.Equal(t, connection.CallNotKnown, got.Outcome)
			assert.Empty(t, got.Result)
			assert.Equal(t, 1, s.calls, "nothing is tried again")
		})
	}
}

func TestCall_IsNeverHandedOverWhereTheServiceIsNotReached(t *testing.T) {
	s := newService(t)
	c := caller(s)
	s.Close()

	got := s.search(c)

	assert.Equal(t, connection.CallNeverHandedOver, got.Outcome)
}

func TestCall_FollowsNoRedirectToAnotherOrigin(t *testing.T) {
	var mu sync.Mutex
	reached := 0
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		reached++
	}))
	t.Cleanup(elsewhere.Close)
	redirect := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}

	s := newService(t)
	s.call = func(w http.ResponseWriter, r *http.Request, _ json.RawMessage) { redirect(w, r) }
	got := s.search(caller(s))
	assert.Equal(t, connection.CallNotKnown, got.Outcome)

	s.Config.Handler = http.HandlerFunc(redirect)
	got = s.search(caller(s))
	assert.Equal(t, connection.CallNeverHandedOver, got.Outcome)
	_, err := caller(s).Tools(context.Background(), s.endpoint())
	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)

	assert.Zero(t, reached, "nothing, and no token, is sent to another origin")
}

func TestTools_SaysTheTokenWasRefused(t *testing.T) {
	s := newService(t)
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	_, err := caller(s).Tools(context.Background(), s.endpoint())
	assert.ErrorIs(t, err, connection.ErrTokenRefused)
	got := s.search(caller(s))
	assert.Equal(t, connection.CallNeverHandedOver, got.Outcome)
	assert.True(t, got.TokenRefused)
}

func TestCall_ServesNoRequestOfTheServer(t *testing.T) {
	s := newService(t)
	replies := make(chan string, 1)
	s.call = func(w http.ResponseWriter, r *http.Request, id json.RawMessage) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":\"asked\",\"method\":\"roots/list\"}\n\n")
		_ = http.NewResponseController(w).Flush()
		reply := ""
		for deadline := time.Now().Add(2 * time.Second); reply == "" && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			s.mu.Lock()
			for _, body := range s.bodies {
				if strings.Contains(body, `"id":"asked"`) {
					reply = body
				}
			}
			s.mu.Unlock()
		}
		replies <- reply
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":"+string(id)+",\"result\":{\"content\":[]}}\n\n")
	}

	got := s.search(caller(s))

	assert.Equal(t, connection.CallDone, got.Outcome)
	reply := <-replies
	assert.Contains(t, reply, `"error"`)
	assert.NotContains(t, reply, `"roots":`)
}

func TestCall_IsSentOnceWhateverTheSDKWouldRetry(t *testing.T) {
	s := newService(t)
	mismatch := rpc(`"error":{"code":-32020,"message":"header mismatch"}`)
	s.call = func(w http.ResponseWriter, r *http.Request, id json.RawMessage) {
		s.reheader()
		mismatch(w, r, id)
	}

	got := caller(s).Call(context.Background(), s.endpoint(), connection.Work{}, "headed", json.RawMessage(`{"q":"open"}`))

	assert.Equal(t, connection.CallNotKnown, got.Outcome)
	assert.Equal(t, 1, s.calls)
}

// failing fails to dial for a call alone.
type failing struct{ base http.RoundTripper }

func (f failing) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		if sent, _ := io.ReadAll(body); strings.Contains(string(sent), `"tools/call"`) {
			return nil, &net.OpError{Op: "dial", Err: errors.New("refused")}
		}
	}
	return f.base.RoundTrip(req)
}

func TestCall_IsNeverHandedOverWhereTheCallCannotBeDialed(t *testing.T) {
	s := newService(t)

	got := s.search(mcp.New(mcp.WithTransport(failing{s.Client().Transport})))

	assert.Equal(t, connection.CallNeverHandedOver, got.Outcome)
}

func TestCall_SendsTheHeadersAToolAsksFor(t *testing.T) {
	s := newService(t)

	got := caller(s).Call(context.Background(), s.endpoint(), connection.Work{}, "headed", json.RawMessage(`{"q":"open"}`))

	assert.Equal(t, connection.CallDone, got.Outcome, got.Words)
	assert.Equal(t, 1, s.calls)
}

func TestCall_IsDoneOnlyWhereTheToolIsThrough(t *testing.T) {
	asked := `"inputRequests":{"a":{"method":"elicitation/create","params":{"mode":"form","message":"sure?",` +
		`"requestedSchema":{"type":"object","properties":{}}}}}`
	cases := map[string]string{
		"asks for input":       `"result":{"resultType":"input_required",` + asked + `}`,
		"asks to be sent back": `"result":{"resultType":"input_required","requestState":"x"}`,
		"asks for nothing":     `"result":{"resultType":"input_required"}`,
		"a task":               `"result":{"resultType":"task"}`,
		"no result":            `"result":null`,
	}
	for name, member := range cases {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			s.call = rpc(member)

			got := s.search(caller(s))

			assert.Equal(t, connection.CallNotKnown, got.Outcome)
			assert.Equal(t, 1, s.calls)
		})
	}
	s := newService(t)
	s.call = rpc(`"result":{"resultType":"complete","content":[]}`)
	assert.Equal(t, connection.CallDone, s.search(caller(s)).Outcome)
}

func TestCall_TakesTheAnswerToItsOwnRequestAlone(t *testing.T) {
	s := newService(t)
	s.call = func(w http.ResponseWriter, _ *http.Request, _ json.RawMessage) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":987654,"result":{"content":[]}}`)
	}

	assert.Equal(t, connection.CallNotKnown, s.search(caller(s, mcp.WithBounds(time.Second, 1<<20))).Outcome)
}

func TestCall_AsksForNoStreamOfItsOwn(t *testing.T) {
	s := newService(t)
	server := sdk.NewServer(&sdk.Implementation{Name: "tracker", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "search", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{}, nil
		})
	// A server that keeps sessions, and offers a stream on GET.
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	var mu sync.Mutex
	gets := 0
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mu.Lock()
			gets++
			mu.Unlock()
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if strings.Contains(string(body), `"tools/call"`) {
			// A stream that ends before it answers, with an event to
			// resume after.
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "id: 1\nevent: message\n"+
				`data: {"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"x"}}`+"\n\n")
			return
		}
		handler.ServeHTTP(w, r)
	})

	got := s.search(caller(s, mcp.WithBounds(2*time.Second, 1<<20)))

	assert.Equal(t, connection.CallNotKnown, got.Outcome)
	mu.Lock()
	defer mu.Unlock()
	assert.Zero(t, gets)
}

func TestCall_FollowsNoRedirectWithinItsOwnOrigin(t *testing.T) {
	s := newService(t)
	var mu sync.Mutex
	followed := 0
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			mu.Lock()
			followed++
			mu.Unlock()
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})

	_, err := caller(s).Tools(context.Background(), s.endpoint())

	assert.ErrorIs(t, err, connection.ErrProviderUnavailable)
	mu.Lock()
	defer mu.Unlock()
	assert.Zero(t, followed)
}

func TestCall_BoundsWhatAllItsAnswersHold(t *testing.T) {
	s := newService(t)
	s.call = rpc(`"result":{"content":[{"type":"text","text":"` + strings.Repeat("a", 30<<10) + `"}]}`)

	got := s.search(caller(s, mcp.WithBounds(5*time.Second, 30<<10+600)))

	assert.Equal(t, connection.CallNotKnown, got.Outcome, "each answer is under the bound, not all of them")
}

func TestCall_KeepsFourKiBOfAServicesWords(t *testing.T) {
	long := strings.Repeat("a", 10<<10)
	cases := map[string]func(http.ResponseWriter, *http.Request, json.RawMessage){
		"of a refusal":      func(w http.ResponseWriter, _ *http.Request, _ json.RawMessage) { http.Error(w, long, 400) },
		"of an error":       rpc(`"error":{"code":-32000,"message":"` + long + `"}`),
		"of a tool's error": rpc(`"result":{"isError":true,"content":[{"type":"text","text":"` + long + `"}]}`),
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			s := newService(t)
			s.call = call

			assert.Len(t, s.search(caller(s)).Words, 4<<10)
		})
	}
}

func TestTools_EndAListThatNeverEnds(t *testing.T) {
	s := newService(t)
	pages := 0
	s.list = func(w http.ResponseWriter, _ *http.Request, id json.RawMessage) {
		pages++
		tools := make([]string, 500)
		for i := range tools {
			tools[i] = `{"name":"t` + strconv.Itoa(pages*1000+i) + `","inputSchema":{"type":"object"}}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,"result":{"resultType":"complete","tools":[`+
			strings.Join(tools, ",")+`],"nextCursor":"`+strconv.Itoa(pages)+`"}}`)
	}

	tools, err := caller(s).Tools(context.Background(), s.endpoint())

	require.NoError(t, err)
	assert.Len(t, tools, 1000)
	assert.Equal(t, 2, pages)
}

// TestTools_ReadEachSchemaAsTheServiceSentIt: a number no float holds
// does not cost the rest of the list, and a schema is not rewritten.
func TestTools_ReadEachSchemaAsTheServiceSentIt(t *testing.T) {
	s := newService(t)
	s.list = func(w http.ResponseWriter, _ *http.Request, id json.RawMessage) {
		s.mu.Lock()
		first := !strings.Contains(s.bodies[len(s.bodies)-1], `"cursor":"2"`)
		s.mu.Unlock()
		page := `[{"name":"last","inputSchema":{"type":"object"}}]`
		if first {
			page = `[{"name":"huge","inputSchema":{"type":"object","maximum":1e200000}},` +
				`{"name":"half","inputSchema":{"type":"object","title":"\ud800"},"annotations":{"readOnlyHint":true}}],` +
				`"nextCursor":"2"`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,"result":{"resultType":"complete","tools":`+
			page+`}}`)
	}

	tools, err := caller(s).Tools(context.Background(), s.endpoint())

	require.NoError(t, err)
	require.Len(t, tools, 3)
	assert.Equal(t, `{"type":"object","maximum":1e200000}`, string(tools[0].InputSchema))
	assert.Equal(t, `{"type":"object","title":"\ud800"}`, string(tools[1].InputSchema))
	assert.True(t, tools[1].Reads)
	assert.Equal(t, "last", tools[2].Name)
}

// TestTools_LeaveOutOneWhoseHeadersCannotBeSent: a tool that asks for a
// header no call can carry is one the SDK drops, and stays dropped.
func TestTools_LeaveOutOneWhoseHeadersCannotBeSent(t *testing.T) {
	s := newService(t)
	s.list = func(w http.ResponseWriter, _ *http.Request, id json.RawMessage) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(id)+`,"result":{"resultType":"complete","tools":[`+
			`{"name":"rooted","inputSchema":{"type":"object","x-mcp-header":"Q"}},`+
			`{"name":"kept","inputSchema":{"type":"object"}}]}}`)
	}

	tools, err := caller(s).Tools(context.Background(), s.endpoint())

	require.NoError(t, err)
	require.Len(t, tools, 1)
	assert.Equal(t, "kept", tools[0].Name)
}
