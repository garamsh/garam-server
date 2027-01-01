// Package mcp implements connection.Caller over MCP's streamable HTTP
// transport. The protocol is the official SDK's; what ADR-0477 decision
// 2 bounds is held by the transport under it, and what became of a call
// is read off the wire rather than off the SDK's errors.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// within bounds a listing or a call, the handshake included.
	within = time.Minute
	// maxAnswer bounds what a listing or a call reads of a service.
	maxAnswer = 8 << 20
	// maxWords bounds the service's words of a call it did not do.
	maxWords = 4 << 10
	// maxListed ends the paging of a list far past what is kept of one.
	maxListed = 1000

	methodCall = "tools/call"
	methodList = "tools/list"
)

// neverRunStatuses and neverRunCodes are the answers that can only come
// before a tool runs (ADR-0477 decision 7).
var (
	neverRunStatuses = map[int]bool{http.StatusBadRequest: true, http.StatusUnauthorized: true,
		http.StatusForbidden: true, http.StatusNotFound: true, http.StatusMethodNotAllowed: true,
		http.StatusRequestEntityTooLarge: true, http.StatusUnsupportedMediaType: true,
		http.StatusUnprocessableEntity: true, http.StatusTooManyRequests: true}
	neverRunCodes = map[int]bool{-32700: true, -32600: true, -32601: true, -32602: true}
)

var (
	errSentTwice = errorx.New(errorx.KindInternal, "a call is sent once")
	errTooLarge  = errorx.New(errorx.KindResourceExhausted, "the app answered more than is read of it")
)

// Caller calls MCP servers.
type Caller struct {
	base    http.RoundTripper
	within  time.Duration
	maximum int64
}

var _ connection.Caller = (*Caller)(nil)

// Option changes a Caller.
type Option func(*Caller)

// WithTransport sends the requests over base.
func WithTransport(base http.RoundTripper) Option { return func(c *Caller) { c.base = base } }

// WithBounds replaces the minute and the 8 MiB.
func WithBounds(d time.Duration, bytes int64) Option {
	return func(c *Caller) { c.within, c.maximum = d, bytes }
}

// New makes a Caller.
func New(opts ...Option) *Caller {
	c := &Caller{base: http.DefaultTransport, within: within, maximum: maxAnswer}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Tools implements connection.Caller.
func (c *Caller) Tools(ctx context.Context, at connection.Endpoint) ([]connection.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.within)
	defer cancel()
	w := &wire{caller: c, at: at, left: c.maximum}
	session, err := c.connect(ctx, w)
	if err != nil {
		return nil, w.failure()
	}
	defer func() { _ = session.Close() }()
	var out []connection.Tool
	params := &sdk.ListToolsParams{}
	for listed := 0; ; {
		// The SDK's page is not read: it fails the whole of one for a
		// number past a float, and rewrites what it does read.
		// Where it read the page, what it left out of it stays out.
		sdks, err := session.ListTools(ctx, params)
		page, ok := w.listed()
		if !ok {
			return nil, w.failure()
		}
		for _, t := range page.Tools {
			if err == nil && !slices.ContainsFunc(sdks.Tools, func(s *sdk.Tool) bool { return s.Name == t.Name }) {
				continue
			}
			out = append(out, connection.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema,
				Reads: t.Annotations != nil && t.Annotations.ReadOnlyHint})
		}
		listed += len(page.Tools) + 1
		if page.NextCursor == "" || page.NextCursor == params.Cursor || listed >= maxListed {
			return out, nil
		}
		params.Cursor = page.NextCursor
	}
}

// listing is a page of a service's tools as the wire carried it.
type listing struct {
	Tools []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"inputSchema"`
		Annotations *struct {
			ReadOnlyHint bool `json:"readOnlyHint"`
		} `json:"annotations"`
	} `json:"tools"`
	NextCursor string `json:"nextCursor"`
}

// listed is the page the last listing was answered.
func (w *wire) listed() (listing, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out listing
	r, ok := w.page.response()
	if !ok || r.Error != nil || json.Unmarshal(r.Result, &out) != nil {
		return listing{}, false
	}
	return out, true
}

// Call implements connection.Caller.
func (c *Caller) Call(ctx context.Context, at connection.Endpoint, _ connection.Work, tool string, arguments json.RawMessage) connection.Answer {
	ctx, cancel := context.WithTimeout(ctx, c.within)
	defer cancel()
	w := &wire{caller: c, at: at, left: c.maximum}
	session, err := c.connect(ctx, w)
	if err != nil {
		return connection.Answer{Outcome: connection.CallNeverHandedOver, TokenRefused: w.wasRefused()}
	}
	defer func() { _ = session.Close() }()
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	findTool(ctx, session, tool)
	// The SDK's answer is not read: the wire holds what the service said.
	_, _ = session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: arguments})
	return w.answer()
}

// headersSince is the protocol under which a tool may ask for its
// arguments in headers too, and a call without them is refused.
const headersSince = "2026-07-28"

// findTool lists the session's tools until it meets tool, so the SDK
// knows which headers a call of it carries. A list that cannot be read
// leaves the call to be answered by the service.
func findTool(ctx context.Context, session *sdk.ClientSession, tool string) {
	if session.InitializeResult().ProtocolVersion < headersSince {
		return
	}
	params := &sdk.ListToolsParams{}
	for listed := 0; listed < maxListed; {
		page, err := session.ListTools(ctx, params)
		if err != nil {
			return
		}
		for _, t := range page.Tools {
			if t.Name == tool {
				return
			}
		}
		if page.NextCursor == "" || page.NextCursor == params.Cursor {
			return
		}
		params.Cursor, listed = page.NextCursor, listed+len(page.Tools)+1
	}
}

func (c *Caller) connect(ctx context.Context, w *wire) (*sdk.ClientSession, error) {
	// With no capability declared and no handler set, the SDK refuses a
	// server's roots, sampling and elicitation requests.
	client := sdk.NewClient(&sdk.Implementation{Name: "garam", Version: "1"},
		&sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}})
	return client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint: w.at.URL,
		HTTPClient: &http.Client{Transport: w, Timeout: c.within,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
		MaxEventSize:         int(c.maximum),
	}, nil)
}

// wire is the transport of one operation. It puts the token on each
// request, bounds what is read, sends a call once and keeps what the
// service answered it. No request leaves for another address than the
// endpoint's: the client follows no redirect.
type wire struct {
	caller *Caller
	at     connection.Endpoint

	mu      sync.Mutex
	left    int64
	refused bool
	// Of the call, once it is sent.
	sent   bool
	status int
	call   heard
	err    error
	// page is of the last listing sent.
	page heard
}

// heard is the answer to one request, as the wire carried it.
type heard struct {
	id          string
	contentType string
	body        bytes.Buffer
}

// RoundTrip implements http.RoundTripper.
func (w *wire) RoundTrip(req *http.Request) (*http.Response, error) {
	method, id, err := sentMessage(req)
	if err != nil {
		return nil, err
	}
	call := method == methodCall
	var into *heard
	w.mu.Lock()
	switch {
	case call && w.sent:
		// A second send would have another id: the answer had is
		// still the first's.
		w.mu.Unlock()
		return nil, errSentTwice
	case call:
		w.sent, w.call.id, into = true, id, &w.call
	case method == methodList:
		w.page, into = heard{id: id}, &w.page
	}
	w.mu.Unlock()
	req = req.Clone(req.Context())
	token := w.at.Token
	if w.at.Header.Scheme != "" {
		token = w.at.Header.Scheme + " " + token
	}
	req.Header.Set(w.at.Header.Name, token)

	resp, err := w.caller.base.RoundTrip(req)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		if call {
			w.err = err
		}
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		w.refused = true
	}
	if call {
		w.status = resp.StatusCode
	}
	if into != nil {
		into.contentType = resp.Header.Get("Content-Type")
	}
	resp.Body = &bounded{wire: w, body: resp.Body, into: into}
	// A refusal's words are read here, for the SDK may not read them.
	if call && (resp.StatusCode < 200 || resp.StatusCode > 299) {
		w.mu.Unlock()
		words, _ := io.ReadAll(io.LimitReader(resp.Body, maxWords))
		_ = resp.Body.Close()
		w.mu.Lock()
		resp.Body = io.NopCloser(bytes.NewReader(words))
	}
	return resp, nil
}

// sentMessage answers the method and the id of the JSON-RPC message req
// carries, both empty where it carries none.
func sentMessage(req *http.Request) (string, string, error) {
	if req.GetBody == nil {
		return "", "", nil
	}
	body, err := req.GetBody()
	if err != nil {
		return "", "", errorx.Wrap(err, "read a request to a service", errorx.KindInternal)
	}
	defer func() { _ = body.Close() }()
	var message struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
	}
	if err := json.NewDecoder(body).Decode(&message); err != nil {
		return "", "", errorx.Wrap(err, "read a request to a service", errorx.KindInternal)
	}
	return message.Method, string(message.ID), nil
}

// bounded counts what is read against the operation's bound, and keeps
// what is read of an answer that is kept.
type bounded struct {
	wire *wire
	body io.ReadCloser
	into *heard
}

func (b *bounded) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	b.wire.mu.Lock()
	defer b.wire.mu.Unlock()
	if int64(n) > b.wire.left {
		return 0, errTooLarge
	}
	b.wire.left -= int64(n)
	if b.into != nil {
		b.into.body.Write(p[:n])
	}
	return n, err
}

func (b *bounded) Close() error { return b.body.Close() }

func (w *wire) wasRefused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.refused
}

// failure is what a listing that failed answers, with no word of the
// service.
func (w *wire) failure() error {
	if w.wasRefused() {
		return connection.ErrTokenRefused
	}
	return connection.ErrProviderUnavailable
}

// response is a JSON-RPC response as the wire carried it.
type response struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// answer is what became of the call, by ADR-0477 decision 7.
func (w *wire) answer() connection.Answer {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.sent {
		return connection.Answer{Outcome: connection.CallNeverHandedOver, TokenRefused: w.refused}
	}
	if w.err != nil {
		var op *net.OpError
		if errors.As(w.err, &op) && op.Op == "dial" {
			return connection.Answer{Outcome: connection.CallNeverHandedOver}
		}
		return connection.Answer{Outcome: connection.CallNotKnown}
	}
	if w.status < 200 || w.status > 299 {
		out := connection.Answer{Outcome: connection.CallNotKnown, Words: cut(w.call.body.String())}
		if neverRunStatuses[w.status] {
			out.Outcome, out.TokenRefused = connection.CallNeverRun, w.status == http.StatusUnauthorized
		}
		return out
	}
	r, ok := w.call.response()
	switch {
	case !ok:
		return connection.Answer{Outcome: connection.CallNotKnown}
	case r.Error != nil:
		out := connection.Answer{Outcome: connection.CallNotKnown, Words: cut(r.Error.Message)}
		if neverRunCodes[r.Error.Code] {
			out.Outcome = connection.CallNeverRun
		}
		return out
	}
	var result *struct {
		// Type is empty or "complete" where the tool is through.
		Type    string `json:"resultType"`
		IsError bool   `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(r.Result, &result); err != nil || result == nil ||
		result.Type != "" && result.Type != "complete" {
		return connection.Answer{Outcome: connection.CallNotKnown}
	}
	if result.IsError {
		var words []string
		for _, c := range result.Content {
			if c.Text != "" {
				words = append(words, c.Text)
			}
		}
		return connection.Answer{Outcome: connection.CallNotKnown, Words: cut(strings.Join(words, "\n"))}
	}
	return connection.Answer{Outcome: connection.CallDone, Result: r.Result}
}

// response finds the response to the request in its answer, one JSON
// message or a stream of events.
func (h *heard) response() (response, bool) {
	messages := [][]byte{h.body.Bytes()}
	if strings.HasPrefix(h.contentType, "text/event-stream") {
		messages = events(h.body.Bytes())
	}
	for _, m := range messages {
		var r response
		if json.Unmarshal(m, &r) == nil && string(r.ID) == h.id && (r.Error != nil || r.Result != nil) {
			return r, true
		}
	}
	return response{}, false
}

// events answers the data of each event of a stream that is whole.
func events(stream []byte) [][]byte {
	var out [][]byte
	var data []byte
	for line := range bytes.Lines(stream) {
		if !bytes.HasSuffix(line, []byte("\n")) {
			break
		}
		line = bytes.TrimRight(line, "\r\n")
		if rest, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if data != nil {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(rest, []byte(" "))...)
		} else if len(line) == 0 && data != nil {
			out, data = append(out, data), nil
		}
	}
	return out
}

// cut keeps maxWords bytes of a service's words, whole runes alone.
func cut(words string) string {
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	return strings.ToValidUTF8(words, "")
}
