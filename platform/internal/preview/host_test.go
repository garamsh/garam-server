package preview_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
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
	"github.com/garamsh/garam-server/platform/internal/preview"
	"github.com/garamsh/garam-server/platform/internal/preview/previewtest"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	hostSetting = "garam.test"
	record      = "grn:acme/app/installation/connector/instance/east"
	sandboxUID  = "0F8E2A8C-1B4D-4C3E-9A7F-5D6B8C9E0A1B"
	sandboxKey  = "0f8e2a8c1b4d4c3e9a7f5d6b8c9e0a1b"
)

var (
	alice = grn.New("root", "user", "alice")
	bob   = grn.New("root", "user", "bob")
	acme  = grn.New("root", "org", "acme")
)

// memHolders records the channels' holders in memory.
type memHolders struct {
	mu   sync.Mutex
	held map[string]string
}

func (m *memHolders) Hold(_ context.Context, record, relay string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.held[record] = relay
	return nil
}

func (m *memHolders) Release(_ context.Context, record, relay string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.held[record] == relay {
		delete(m.held, record)
	}
	return nil
}

func (m *memHolders) Holder(_ context.Context, record string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	relay, ok := m.held[record]
	return relay, ok, nil
}

// console is the console's origin, whose pages draw a bot's screen.
const console = "https://console.garam.test"

// guest is the connector's side of the channel as a fake cluster
// answers it: the workspace mira/main, whose Sandbox is sandbox, with
// ports 3000 and 6080 open, answering each request with the headers it received
// and echoing a WebSocket's bytes.
func guest(sandbox string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/v1alpha2/bots/mira/workspaces/main/ports/3000/"
		if screen := strings.Replace(prefix, "3000", "6080", 1); strings.HasPrefix(r.URL.Path, screen) {
			prefix = screen
		}
		w.Header().Set(v1alpha2.SandboxHeader, sandbox)
		switch {
		case strings.HasPrefix(r.URL.Path, prefix+"proxy/"):
			w.Header().Add("Set-Cookie", "garam_preview=planted; Path=/")
			w.Header().Add("Set-Cookie", "theme=dark; Path=/")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"path": strings.TrimPrefix(r.URL.Path, prefix+"proxy"), "query": r.URL.RawQuery,
				"headers": r.Header,
			})
		case strings.HasPrefix(r.URL.Path, prefix+"socket/") && r.Method == http.MethodPost:
			if r.Header.Get("Sec-Websocket-Key") == "" || r.Header.Get("Authorization") != "" ||
				r.Header.Get("Cookie") != "" {
				http.Error(w, "bad handshake", http.StatusBadRequest)
				return
			}
			w.Header().Set("Sec-Websocket-Accept", "accepted")
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			buf := make([]byte, 1024)
			for {
				n, err := r.Body.Read(buf)
				if n > 0 {
					_, _ = w.Write(buf[:n])
					_ = http.NewResponseController(w).Flush()
				}
				if err != nil {
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	})
}

// harness is garam's two processes and a fake cluster between them:
// `serve machine`'s hub holding the cluster's channel and serving its
// relay over HTTP/2 on TLS, and `serve api`'s preview host sending its
// calls through that relay.
type harness struct {
	sessions *preview.Sessions
	store    *previewtest.Store
	host     *preview.Host
	preview  *httptest.Server
}

func newHarness(t *testing.T, sandbox string) *harness {
	t.Helper()
	holders := &memHolders{held: map[string]string{}}
	var hub *livechannel.Hub
	relay := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Relay().ServeHTTP(w, r)
	}))
	relay.EnableHTTP2 = true
	relay.StartTLS()
	t.Cleanup(relay.Close)
	hub = livechannel.NewHub(holders, relay.URL, nil)

	machine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v1alpha2.Accept(w, r, func(peer *v1alpha2.Peer) { hub.Serve(context.Background(), record, peer) })
	}))
	t.Cleanup(machine.Close)
	config, err := websocket.NewConfig("ws"+strings.TrimPrefix(machine.URL, "http")+v1alpha2.ChannelPath, machine.URL)
	require.NoError(t, err)
	config.Protocol = []string{v1alpha2.Subprotocol}
	ws, err := websocket.DialConfig(config)
	require.NoError(t, err)
	ws.PayloadType = websocket.BinaryFrame
	go (&http2.Server{}).ServeConn(ws, &http2.ServeConnOpts{Handler: guest(sandbox)})
	t.Cleanup(func() { _ = ws.Close() })
	require.Eventually(t, func() bool {
		_, ok, _ := holders.Holder(context.Background(), record)
		return ok
	}, 5*time.Second, 10*time.Millisecond, "the channel is recorded as held")

	roots := x509.NewCertPool()
	roots.AddCert(relay.Certificate())
	calls := livechannel.NewCalls(holders, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	store := &previewtest.Store{}
	sessions := preview.NewSessions(store)
	check := func(_ *http.Request, s preview.Session) (string, error) {
		if s.User != alice {
			return "", errorx.New(errorx.KindPermissionDenied, "not allowed to read the bot")
		}
		return record, nil
	}
	host := preview.NewHost(hostSetting, console, sessions, check, calls, nil)
	srv := httptest.NewServer(host)
	t.Cleanup(srv.Close)
	return &harness{sessions: sessions, store: store, host: host, preview: srv}
}

var target = preview.Target{Sandbox: sandboxKey, Port: 3000}

// start opens who's session at target and answers its code.
func (h *harness) start(t *testing.T, who grn.GRN) string {
	t.Helper()
	code, err := h.sessions.Start(context.Background(), preview.Session{
		User: who, Org: acme, Bot: "mira", Workspace: "main", Target: target,
	})
	require.NoError(t, err)
	return code
}

// get sends a GET to path at host, with cookies.
func (h *harness) get(t *testing.T, host, path string, header http.Header) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.preview.URL+path, nil)
	require.NoError(t, err)
	req.Host = host
	for name, values := range header {
		req.Header[name] = values
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// redeem takes code at target's host and answers the session cookie.
func (h *harness) redeem(t *testing.T, code string) *http.Cookie {
	t.Helper()
	resp := h.get(t, preview.Hostname(hostSetting, target), preview.SessionPath+"?code="+code, nil)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	assert.Equal(t, "/", resp.Header.Get("Location"))
	for _, c := range resp.Cookies() {
		if c.Name == preview.CookieName {
			assert.True(t, c.HttpOnly)
			assert.True(t, c.Secure)
			assert.Empty(t, c.Domain, "host-only on the one preview host")
			return c
		}
	}
	t.Fatal("no session cookie was set")
	return nil
}

// TestHost_PassesAMembersRequestToTheGuestPortAndNoCredentialOfGarams
// holds garam root ADR-0343 decisions 2, 3 and 6 over a fake cluster's
// live channel: a request with no session is refused, a code starts a
// session at its own host once, a request in it reaches the guest port
// with neither Authorization nor any garam cookie, the guest cannot
// set the session's cookie, and an answer from another Sandbox than
// the address names is not served.
func TestHost_PassesAMembersRequestToTheGuestPortAndNoCredentialOfGarams(t *testing.T) {
	h := newHarness(t, sandboxUID)
	host := preview.Hostname(hostSetting, target)
	assert.Equal(t, "3000-"+sandboxKey+".preview.garam.test", host)

	assert.Equal(t, http.StatusUnauthorized, h.get(t, host, "/", nil).StatusCode, "no session")

	code := h.start(t, alice)
	other := preview.Hostname(hostSetting, preview.Target{Sandbox: sandboxKey, Port: 3001})
	assert.Equal(t, http.StatusUnauthorized, h.get(t, other, preview.SessionPath+"?code="+code, nil).StatusCode,
		"a code is taken only at the host it was answered for")
	cookie := h.redeem(t, code)
	assert.Equal(t, http.StatusUnauthorized,
		h.get(t, host, preview.SessionPath+"?code="+code, nil).StatusCode, "a code is taken once")

	resp := h.get(t, host, "/app/page?x=1", http.Header{
		"Cookie":        {cookie.Name + "=" + cookie.Value + "; garam_session=browser-session; theme=light"},
		"Authorization": {"Bearer garam-token"},
		"Accept":        {"application/json"},
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var seen struct {
		Path    string      `json:"path"`
		Query   string      `json:"query"`
		Headers http.Header `json:"headers"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&seen))
	assert.Equal(t, "/app/page", seen.Path)
	assert.Equal(t, "x=1", seen.Query)
	assert.Empty(t, seen.Headers.Values("Authorization"), "no Authorization reaches the workspace")
	assert.Equal(t, []string{"theme=light"}, seen.Headers.Values("Cookie"), "no garam cookie reaches the workspace")
	assert.Equal(t, "application/json", seen.Headers.Get("Accept"))
	assert.Empty(t, resp.Header.Get(v1alpha2.SandboxHeader))
	var set []string
	for _, c := range resp.Cookies() {
		set = append(set, c.Name)
	}
	assert.Equal(t, []string{"theme"}, set, "the guest sets no garam cookie")

	assert.Equal(t, http.StatusUnauthorized, h.get(t, other, "/", http.Header{"Cookie": {cookie.Name + "=" + cookie.Value}}).StatusCode,
		"a session opens only its own host")
}

func TestHost_RefusesAnAnswerFromAnotherSandbox(t *testing.T) {
	h := newHarness(t, "11111111-2222-3333-4444-555555555555")
	cookie := h.redeem(t, h.start(t, alice))
	resp := h.get(t, preview.Hostname(hostSetting, target), "/", http.Header{"Cookie": {cookie.Name + "=" + cookie.Value}})
	assert.Equal(t, http.StatusBadGateway, resp.StatusCode, "the workspace was made again under another Sandbox")
}

// TestHost_EndsTheSessionOfAPersonWhoMayNotReadTheBot holds decision 2's
// check: a person the check refuses, a member of another organization
// or one who lost iam:bot.read, is refused and the session is ended.
func TestHost_EndsTheSessionOfAPersonWhoMayNotReadTheBot(t *testing.T) {
	h := newHarness(t, sandboxUID)
	resp := h.get(t, preview.Hostname(hostSetting, target), preview.SessionPath+"?code="+h.start(t, bob), nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	assert.Empty(t, resp.Cookies())
	assert.Zero(t, h.store.Len(), "the refused session is ended")
}

// TestHost_CarriesAWebSocketOnTheSocketCall holds decision 5: the
// browser's handshake is answered 101 on the socket call's 200, and the
// bytes then pass both ways.
func TestHost_CarriesAWebSocketOnTheSocketCall(t *testing.T) {
	h := newHarness(t, sandboxUID)
	h.socket(t, h.redeem(t, h.start(t, alice)))
}

// TestHost_EndsAWebSocketWhoseSessionWasEnded: one whose session stands
// goes on past the time it is asked again after.
func TestHost_EndsAWebSocketWhoseSessionWasEnded(t *testing.T) {
	h := newHarness(t, sandboxUID)
	h.host.SetRecheckEvery(20 * time.Millisecond)
	cookie := h.redeem(t, h.start(t, alice))
	conn, reader := h.socket(t, cookie)
	time.Sleep(200 * time.Millisecond)
	echo(t, conn, reader)

	require.NoError(t, h.sessions.End(context.Background(), cookie.Value))
	_, err := reader.ReadByte()
	require.ErrorIs(t, err, io.EOF)
}

// TestHost_TakesAWriteAndAWebSocketFromItsOwnOriginAlone: another
// preview host is the same site, so its pages' requests carry the
// cookie (ADR-0435).
func TestHost_TakesAWriteAndAWebSocketFromItsOwnOriginAlone(t *testing.T) {
	h := newHarness(t, sandboxUID)
	cookie := h.redeem(t, h.start(t, alice))
	host := preview.Hostname(hostSetting, target)
	held := cookie.Name + "=" + cookie.Value
	send := func(method string, headers map[string]string) int {
		req, err := http.NewRequest(method, h.preview.URL+"/", nil)
		require.NoError(t, err)
		req.Host = host
		req.Header.Set("Cookie", held)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.StatusCode
	}
	upgrade := func(origin string) map[string]string {
		return map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Origin": origin}
	}
	other := "https://3001-" + sandboxKey + ".preview.garam.test"

	assert.Equal(t, http.StatusForbidden, send(http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-site"}))
	assert.Equal(t, http.StatusForbidden, send(http.MethodPost, map[string]string{"Origin": other}))
	held = ""
	assert.Equal(t, http.StatusForbidden, send(http.MethodPost, map[string]string{"Origin": other}),
		"refused before the session is read")
	held = cookie.Name + "=" + cookie.Value
	assert.Equal(t, http.StatusForbidden, send(http.MethodGet, upgrade(other)))
	assert.Equal(t, http.StatusOK, send(http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-origin"}))
	assert.Equal(t, http.StatusOK, send(http.MethodPost, map[string]string{"Origin": "https://" + host}))
	assert.Equal(t, http.StatusOK, send(http.MethodGet, map[string]string{"Sec-Fetch-Site": "same-site"}), "a read")
}

// TestHost_TakesTheScreensWebSocketFromTheConsole: the console draws a
// bot's screen itself, so its pages open the screen port's /websockify
// and nothing else of a preview (ADR-0435 Errata).
func TestHost_TakesTheScreensWebSocketFromTheConsole(t *testing.T) {
	h := newHarness(t, sandboxUID)
	screen := preview.Target{Sandbox: sandboxKey, Port: 6080}
	// send answers the status of a request a page at origin makes of
	// path at at's host, in a session opened there.
	send := func(at preview.Target, method, path, origin string, socket bool) int {
		t.Helper()
		code, err := h.sessions.Start(context.Background(), preview.Session{
			User: alice, Org: acme, Bot: "mira", Workspace: "main", Target: at,
		})
		require.NoError(t, err)
		host := preview.Hostname(hostSetting, at)
		redeemed := h.get(t, host, preview.SessionPath+"?code="+code, nil)
		require.Equal(t, http.StatusSeeOther, redeemed.StatusCode)
		req, err := http.NewRequest(method, h.preview.URL+path, nil)
		require.NoError(t, err)
		req.Host = host
		for _, c := range redeemed.Cookies() {
			req.AddCookie(c)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", "same-site")
		if socket {
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return resp.StatusCode
	}

	assert.Equal(t, http.StatusSwitchingProtocols,
		send(screen, http.MethodGet, "/websockify", console, true))

	for _, origin := range []string{
		"https://elsewhere.garam.test",
		"http://console.garam.test",
		"https://console.garam.test:8443",
		"https://3000-" + sandboxKey + ".preview.garam.test",
		"null",
	} {
		assert.Equal(t, http.StatusForbidden,
			send(screen, http.MethodGet, "/websockify", origin, true), origin)
	}
	assert.Equal(t, http.StatusForbidden, send(screen, http.MethodGet, "/hmr", console, true), "another path")
	assert.Equal(t, http.StatusForbidden, send(screen, http.MethodGet, "/websockify/more", console, true), "below it")
	assert.Equal(t, http.StatusForbidden, send(screen, http.MethodPost, "/websockify", console, false), "a write")
	assert.Equal(t, http.StatusForbidden, send(target, http.MethodGet, "/websockify", console, true), "another port")
}

// socket opens a WebSocket to the guest port in cookie's session.
func (h *harness) socket(t *testing.T, cookie *http.Cookie) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(h.preview.URL, "http://"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	_, err = io.WriteString(conn, "GET /hmr HTTP/1.1\r\nHost: "+preview.Hostname(hostSetting, target)+"\r\n"+
		"Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nAuthorization: Bearer garam-token\r\n"+
		"Cookie: "+cookie.Name+"="+cookie.Value+"\r\n\r\n")
	require.NoError(t, err)
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusSwitchingProtocols, resp.StatusCode)
	assert.Equal(t, "accepted", resp.Header.Get("Sec-Websocket-Accept"))
	echo(t, conn, reader)
	return conn, reader
}

// echo passes bytes to the guest port and back.
func echo(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	t.Helper()
	_, err := io.WriteString(conn, "frame bytes")
	require.NoError(t, err)
	echoed := make([]byte, len("frame bytes"))
	_, err = io.ReadFull(reader, echoed)
	require.NoError(t, err)
	assert.Equal(t, "frame bytes", string(echoed))
}

func TestParseHost_NamesAPortAndASandboxBelowTheSetting(t *testing.T) {
	got, ok := preview.ParseHost(hostSetting, "3000-"+sandboxKey+".preview.GARAM.test:443")
	require.True(t, ok)
	assert.Equal(t, target, got)
	for _, host := range []string{
		"garam.test", "preview.garam.test", "3000-" + sandboxKey + ".preview.other.test",
		"70000-" + sandboxKey + ".preview.garam.test", "0-" + sandboxKey + ".preview.garam.test",
		"3000-" + sandboxKey[:31] + ".preview.garam.test", "a.3000-" + sandboxKey + ".preview.garam.test",
	} {
		_, ok := preview.ParseHost(hostSetting, host)
		assert.False(t, ok, host)
	}
	_, ok = preview.ParseHost("", "3000-"+sandboxKey+".preview.")
	assert.False(t, ok, "no setting serves no preview")
	key, ok := preview.SandboxKey(sandboxUID)
	require.True(t, ok)
	assert.Equal(t, sandboxKey, key)
	assert.Equal(t, "https://3000-"+sandboxKey+".preview.garam.test/", preview.Address(hostSetting, target))
	assert.NoError(t, preview.ValidHost(""))
	assert.NoError(t, preview.ValidHost("garam.sh"))
	assert.Error(t, preview.ValidHost("https://garam.sh"))
	assert.Error(t, preview.ValidHost("garam"))
}
