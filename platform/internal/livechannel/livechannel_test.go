package livechannel_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/http2"
	"golang.org/x/net/websocket"

	"github.com/garamsh/garam-server/platform/internal/livechannel"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
)

// holders is the holder registry in memory.
type holders struct {
	mu   sync.Mutex
	rows map[string]string
}

func (h *holders) Hold(_ context.Context, record, relay string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rows[record] = relay
	return nil
}

func (h *holders) Release(_ context.Context, record, relay string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rows[record] == relay {
		delete(h.rows, record)
	}
	return nil
}

func (h *holders) Holder(_ context.Context, record string) (string, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	relay, ok := h.rows[record]
	return relay, ok, nil
}

// connect opens a channel to the machine listener at base as a
// connector would (v1alpha2 CH-1, CH-2) and serves its calls with
// handler until the returned close is called.
func connect(t *testing.T, base string, handler http.Handler) (closeChannel func()) {
	t.Helper()
	config, err := websocket.NewConfig("ws"+strings.TrimPrefix(base, "http")+v1alpha2.ChannelPath, base)
	require.NoError(t, err)
	config.Protocol = []string{v1alpha2.Subprotocol}
	ws, err := websocket.DialConfig(config)
	require.NoError(t, err)
	ws.PayloadType = websocket.BinaryFrame
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&http2.Server{}).ServeConn(ws, &http2.ServeConnOpts{Handler: handler})
	}()
	return func() {
		_ = ws.Close()
		<-done
	}
}

// TestHub_RelaysACallToTheChannelOfItsRecordAndForgetsAnEndedOne holds
// ADR-0346 decisions 1 and 2: a channel the machine listener accepts is
// recorded as held at this replica's relay; `serve api`'s call reaches
// the connector through that relay at its own path, with the relay's
// header taken off, and its answer comes back whole; a record with no
// channel, and one whose channel ended, is not connected.
func TestHub_RelaysACallToTheChannelOfItsRecordAndForgetsAnEndedOne(t *testing.T) {
	const record = "grn:acme/apps/instance/garam-bot-connector/i1"
	rows := &holders{rows: map[string]string{}}

	relay := httptest.NewUnstartedServer(nil)
	relay.EnableHTTP2 = true
	relay.StartTLS()
	t.Cleanup(relay.Close)
	hub := livechannel.NewHub(rows, relay.URL, nil)
	relay.Config.Handler = hub.Relay()
	t.Cleanup(hub.Close)

	machine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v1alpha2.Accept(w, r, func(peer *v1alpha2.Peer) { hub.Serve(r.Context(), record, peer) })
	}))
	t.Cleanup(machine.Close)

	seen := make(chan *http.Request, 1)
	closeChannel := connect(t, machine.URL, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r
		w.Header().Set(v1alpha2.SandboxHeader, "0f8e2a8c-1b4d-4c3e-9a7f-5d6b8c9e0a1b")
		_, _ = io.WriteString(w, `{"ports":[{"port":3000}]}`)
	}))
	require.Eventually(t, func() bool {
		held, ok, _ := rows.Holder(context.Background(), record)
		return ok && held == relay.URL
	}, 5*time.Second, 10*time.Millisecond, "the channel is recorded as held at this relay")

	calls := livechannel.NewCalls(rows, relay.Client().Transport.(*http.Transport).TLSClientConfig)
	ws := v1alpha2.Workspace{Bot: "rev", Attachment: "main"}
	req, err := http.NewRequest(http.MethodGet, ws.URL("ports", nil).String(), http.NoBody)
	require.NoError(t, err)
	resp, err := calls.Send(context.Background(), record, req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"ports":[{"port":3000}]}`, string(body))
	assert.Equal(t, "0f8e2a8c-1b4d-4c3e-9a7f-5d6b8c9e0a1b", resp.Header.Get(v1alpha2.SandboxHeader))
	got := <-seen
	assert.Equal(t, "/v1alpha2/bots/rev/workspaces/main/ports", got.URL.Path)
	assert.Equal(t, v1alpha2.Host, got.Host)
	assert.Empty(t, got.Header.Get("Garam-Live-Record"), "the relay's header does not travel the channel")

	_, err = calls.Send(context.Background(), "grn:other/apps/instance/garam-bot-connector/i2", req)
	assert.ErrorIs(t, err, livechannel.ErrNotConnected, "a record no replica holds")

	// A row naming this relay for a record it holds no channel of is
	// read as not connected, as after a replica's channel moved.
	require.NoError(t, rows.Hold(context.Background(), "grn:stale/apps/instance/garam-bot-connector/i3", relay.URL))
	_, err = calls.Send(context.Background(), "grn:stale/apps/instance/garam-bot-connector/i3", req)
	assert.ErrorIs(t, err, livechannel.ErrNotConnected, "the relay answers 421 for a record it does not hold")

	closeChannel()
	require.Eventually(t, func() bool {
		_, ok, _ := rows.Holder(context.Background(), record)
		return !ok
	}, 5*time.Second, 10*time.Millisecond, "an ended channel is forgotten")
	_, err = calls.Send(context.Background(), record, req)
	assert.ErrorIs(t, err, livechannel.ErrNotConnected)
}
