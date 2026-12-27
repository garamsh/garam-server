package preview

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
	"github.com/garamsh/garam/lib/errorx"

	"github.com/garamsh/garam-server/platform/internal/livechannel"
)

// CookieName is the preview session's cookie, host-only on one preview
// host (garam root ADR-0343 decision 2).
const CookieName = "garam_preview"

// SessionPath is the path on a preview host that takes a code and sets
// the session's cookie. It is never passed to the workspace.
const SessionPath = "/.garam-preview-session"

// Checker asks whether s's person may still read the bot, and answers
// the record the bot is placed on. An error of kind unauthenticated,
// permission denied or not found ends the session.
type Checker func(r *http.Request, s Session) (record string, err error)

// Sender sends a call on a record's live channel.
type Sender interface {
	Send(ctx context.Context, record string, req *http.Request) (*http.Response, error)
}

// The guest port and path the console draws a bot's screen from, the
// display plugin's websockify (ADR-0435 Errata).
const (
	screenPort = 6080
	screenPath = "/websockify"
)

// Host serves the preview hosts below one host setting: a request in a
// session is passed to the guest port its host names, over the live
// channel, and any other is refused.
type Host struct {
	host string
	// console is the console's origin, empty where there is none.
	console  string
	sessions *Sessions
	check    Checker
	calls    Sender
	log      *slog.Logger
	now      func() time.Time
	// recheckEvery is RecheckEvery outside a test.
	recheckEvery time.Duration

	mu      sync.Mutex
	checked map[string]checked
}

// checked is a session's last check: the record it answered, and when.
type checked struct {
	record string
	at     time.Time
}

// NewHost serves the preview hosts below host, and a bot's screen to
// the pages of console, the console's origin, empty where there is
// none.
func NewHost(host, console string, sessions *Sessions, check Checker, calls Sender, log *slog.Logger) *Host {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Host{host: host, console: console, sessions: sessions, check: check, calls: calls, log: log, now: time.Now,
		recheckEvery: RecheckEvery, checked: map[string]checked{}}
}

// Serves answers whether r is for a preview host.
func (h *Host) Serves(r *http.Request) bool {
	_, ok := ParseHost(h.host, r.Host)
	return ok
}

// ServeHTTP serves one preview host.
func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t, ok := ParseHost(h.host, r.Host)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == SessionPath {
		h.redeem(w, r, t)
		return
	}
	if fromOtherSite(r) && !h.isScreen(r, t) {
		refuse(w, http.StatusForbidden, "The request came from another site.")
		return
	}
	token := sessionToken(r)
	s, ok, err := h.sessions.Find(r.Context(), token, t)
	if err != nil {
		h.fail(w, err)
		return
	}
	if !ok {
		refuse(w, http.StatusUnauthorized, "Open this preview from the bot's page in garam.")
		return
	}
	record, err := h.authorized(r, token, s)
	if err != nil {
		h.fail(w, err)
		return
	}
	if isWebSocket(r) {
		h.socket(w, r, s, token, record)
		return
	}
	h.forward(w, r, s, record)
}

// fromOtherSite reports whether a page of another origin made r, where
// r writes or opens a WebSocket: the preview's cookie is taken from its
// own origin alone, another preview host's pages among the refused
// (ADR-0435), but for the screen [Host.isScreen] names. A WebSocket opens with a GET and writes all the same, so
// it is judged as a POST is.
func fromOtherSite(r *http.Request) bool {
	if isWebSocket(r) {
		judged := r.Clone(r.Context())
		judged.Method = http.MethodPost
		r = judged
	}
	return http.NewCrossOriginProtection().Check(r) != nil
}

// isScreen reports whether r is the console's page opening the screen's
// WebSocket at t: the one request of another origin a preview takes.
func (h *Host) isScreen(r *http.Request, t Target) bool {
	return h.console != "" && r.Header.Get("Origin") == h.console &&
		t.Port == screenPort && r.URL.Path == screenPath && isWebSocket(r)
}

// redeem takes the code of r at t, sets the session's cookie and sends
// the browser to the preview's root.
func (h *Host) redeem(w http.ResponseWriter, r *http.Request, t Target) {
	if r.Method != http.MethodGet {
		refuse(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	token, s, ok, err := h.sessions.Redeem(r.Context(), r.URL.Query().Get("code"), t)
	if err != nil {
		h.fail(w, err)
		return
	}
	if !ok {
		refuse(w, http.StatusUnauthorized, "This preview link was used or has lapsed. Open the preview again from the bot's page in garam.")
		return
	}
	if _, err := h.authorized(r, token, s); err != nil {
		h.fail(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: s.ExpiresAt,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// authorized answers the record s's bot is placed on, asking whether
// its person may read the bot where the last answer is older than
// RecheckEvery. A refusal ends the session.
func (h *Host) authorized(r *http.Request, token string, s Session) (string, error) {
	key := tokenKey(token)
	now := h.now()
	h.mu.Lock()
	last, ok := h.checked[key]
	h.mu.Unlock()
	if ok && now.Sub(last.at) < h.recheckEvery {
		return last.record, nil
	}
	record, err := h.check(r, s)
	if err != nil {
		h.forget(key)
		if ends(err) {
			if endErr := h.sessions.End(context.WithoutCancel(r.Context()), token); endErr != nil {
				h.log.Warn("a refused preview session could not be ended", "error", endErr)
			}
		}
		return "", err
	}
	h.mu.Lock()
	for k, c := range h.checked {
		if now.Sub(c.at) >= h.recheckEvery {
			delete(h.checked, k)
		}
	}
	h.checked[key] = checked{record: record, at: now}
	h.mu.Unlock()
	return record, nil
}

func (h *Host) forget(key string) {
	h.mu.Lock()
	delete(h.checked, key)
	h.mu.Unlock()
}

// ends answers whether a check's error ends the session rather than
// failing one request.
func ends(err error) bool {
	switch errorx.KindOf(err) {
	case errorx.KindUnauthenticated, errorx.KindPermissionDenied, errorx.KindNotFound:
		return true
	}
	return false
}

// forward passes r to the guest port as the port proxy call and relays
// the answer, taken only from the Sandbox the host names.
func (h *Host) forward(w http.ResponseWriter, r *http.Request, s Session, record string) {
	out, err := http.NewRequestWithContext(r.Context(), r.Method, callURL(s, "proxy", r.URL).String(), r.Body)
	if err != nil {
		h.fail(w, err)
		return
	}
	out.ContentLength = r.ContentLength
	out.Header = passedHeaders(r.Header)
	resp, err := h.calls.Send(r.Context(), record, out)
	if err != nil {
		h.fail(w, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if !fromSandbox(resp, s.Target) {
		refuse(w, http.StatusBadGateway, "The workspace this preview was opened for did not answer.")
		return
	}
	header := w.Header()
	for name, values := range answerHeaders(resp.Header) {
		header[name] = values
	}
	w.WriteHeader(resp.StatusCode)
	stream(w, resp.Body)
}

// socket opens a WebSocket to the guest port as the socket call
// (v1alpha2 CH-13): the browser's handshake is answered 101 only on the
// call's 200, and the bytes then pass both ways until either side ends,
// the session lapses or its person may no longer read the bot.
func (h *Host) socket(w http.ResponseWriter, r *http.Request, s Session, token, record string) {
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the connection cannot carry a WebSocket")
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Time{})
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	out, err := http.NewRequestWithContext(ctx, http.MethodPost, callURL(s, "socket", r.URL).String(), io.NopCloser(rw.Reader))
	if err != nil {
		writeRaw(conn, http.StatusInternalServerError, "internal error")
		return
	}
	out.ContentLength = -1
	out.Header = passedHeaders(r.Header)
	resp, err := h.calls.Send(ctx, record, out)
	if err != nil {
		status, text := failure(err)
		writeRaw(conn, status, text)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if !fromSandbox(resp, s.Target) {
		writeRaw(conn, http.StatusBadGateway, "The workspace this preview was opened for did not answer.")
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeAnswer(conn, resp)
		return
	}
	if err := switchProtocols(rw.Writer, resp.Header); err != nil {
		return
	}
	go h.watch(ctx, cancel, conn, r, s, token)
	_, _ = io.Copy(conn, resp.Body)
}

// watch ends a WebSocket when its session lapses or is ended, or its
// person may no longer read the bot, asking at least every RecheckEvery.
func (h *Host) watch(ctx context.Context, cancel context.CancelFunc, conn net.Conn, r *http.Request, s Session, token string) {
	ticker := time.NewTicker(h.recheckEvery)
	defer ticker.Stop()
	lapse := time.NewTimer(time.Until(s.ExpiresAt))
	defer lapse.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-lapse.C:
		case <-ticker.C:
			if h.stands(ctx, r, token, s) {
				continue
			}
		}
		cancel()
		_ = conn.Close()
		return
	}
}

// stands reports whether token still opens s and its person may still
// read the bot.
func (h *Host) stands(ctx context.Context, r *http.Request, token string, s Session) bool {
	if _, ok, err := h.sessions.Find(ctx, token, s.Target); err != nil || !ok {
		return false
	}
	_, err := h.authorized(r.WithContext(ctx), token, s)
	return err == nil
}

// callURL is the call on s's workspace for the browser's u: the port
// proxy's or the socket's, at u's path and query.
func callURL(s Session, call string, u *url.URL) *url.URL {
	ws := v1alpha2.Workspace{Bot: s.Bot, Attachment: s.Workspace}
	prefix := "ports/" + strconv.Itoa(s.Target.Port) + "/" + call + "/"
	out := ws.URL(prefix+strings.TrimPrefix(u.Path, "/"), nil)
	if u.RawPath != "" {
		out.RawPath = strings.TrimSuffix(out.Path, strings.TrimPrefix(u.Path, "/")) + strings.TrimPrefix(u.RawPath, "/")
	}
	out.RawQuery = u.RawQuery
	return out
}

// hopHeaders are the headers of one connection, never passed on
// (RFC 9110 §7.6.1), with the WebSocket's upgrade.
var hopHeaders = []string{"Connection", "Keep-Alive", "Proxy-Connection", "Proxy-Authenticate",
	"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

// passedHeaders are the browser's headers as the workspace receives
// them: no header of the connection, no Authorization, and no cookie of
// garam's, the preview session's among them (garam root ADR-0343
// decision 3). garam's own cookies are host-only on its hosts and never
// reach a preview host; a cookie of that name that does is taken off
// all the same.
func passedHeaders(in http.Header) http.Header {
	out := in.Clone()
	for _, name := range strings.Split(in.Get("Connection"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			out.Del(name)
		}
	}
	for _, name := range hopHeaders {
		out.Del(name)
	}
	out.Del("Authorization")
	out.Del("Cookie")
	var kept []string
	for _, c := range (&http.Request{Header: in}).Cookies() {
		if !garamCookie(c.Name) {
			kept = append(kept, c.String())
		}
	}
	if len(kept) > 0 {
		out.Set("Cookie", strings.Join(kept, "; "))
	}
	return out
}

// answerHeaders are the workspace's answer headers as the browser
// receives them: no header of the connection, no Sandbox header and no
// cookie of garam's names, so a guest can neither replace nor shadow
// the preview session.
func answerHeaders(in http.Header) http.Header {
	out := in.Clone()
	for _, name := range hopHeaders {
		out.Del(name)
	}
	out.Del(v1alpha2.SandboxHeader)
	out.Del("Set-Cookie")
	for _, line := range in.Values("Set-Cookie") {
		if c, err := http.ParseSetCookie(line); err != nil || garamCookie(c.Name) {
			continue
		}
		out.Add("Set-Cookie", line)
	}
	return out
}

// garamCookie answers whether name is one of garam's cookies, which are
// all named garam_ (garam_session, garam_preview and the sign-in flow's).
func garamCookie(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "garam_")
}

// fromSandbox answers whether resp came from the Sandbox t names
// (v1alpha2 CH-14).
func fromSandbox(resp *http.Response, t Target) bool {
	key, ok := SandboxKey(resp.Header.Get(v1alpha2.SandboxHeader))
	return ok && key == t.Sandbox
}

// isWebSocket answers whether r opens a WebSocket (RFC 6455 §4.1).
func isWebSocket(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, token := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

// switchProtocols answers the browser's handshake 101 with the guest's
// handshake answer headers.
func switchProtocols(w *bufio.Writer, answer http.Header) error {
	var b strings.Builder
	b.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n")
	for _, name := range v1alpha2.SocketAnswerHeaders {
		for _, v := range answer.Values(name) {
			b.WriteString(name + ": " + v + "\r\n")
		}
	}
	b.WriteString("\r\n")
	if _, err := w.WriteString(b.String()); err != nil {
		return err
	}
	return w.Flush()
}

// writeAnswer writes resp to a hijacked connection whose handshake the
// guest refused, as the port proxy relays one.
func writeAnswer(conn net.Conn, resp *http.Response) {
	answer := &http.Response{
		StatusCode: resp.StatusCode, ProtoMajor: 1, ProtoMinor: 1, Header: answerHeaders(resp.Header),
		Body: resp.Body, ContentLength: resp.ContentLength, Close: true,
	}
	answer.Header.Del("Sec-Websocket-Accept")
	_ = answer.Write(conn)
}

// writeRaw writes a plain refusal to a hijacked connection.
func writeRaw(conn net.Conn, status int, text string) {
	answer := &http.Response{
		StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Close: true,
		Header:        http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		Body:          io.NopCloser(strings.NewReader(text + "\n")),
		ContentLength: int64(len(text) + 1),
	}
	_ = answer.Write(conn)
}

// stream copies an answer's body to w, flushing as it arrives, so a
// stream of events reaches the browser as the guest writes it.
func stream(w http.ResponseWriter, body io.Reader) {
	rc := http.NewResponseController(w)
	buf := make([]byte, 32*1024)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = rc.Flush()
		}
		if err != nil {
			return
		}
	}
}

// fail answers a request that could not be served.
func (h *Host) fail(w http.ResponseWriter, err error) {
	status, text := failure(err)
	if status >= http.StatusInternalServerError && !errors.Is(err, livechannel.ErrNotConnected) {
		h.log.Warn("a preview request failed", "error", err)
	}
	refuse(w, status, text)
}

// failure is the status and sentence an error is answered with. No
// sentence carries the error's own text.
func failure(err error) (int, string) {
	switch {
	case errors.Is(err, livechannel.ErrNotConnected):
		return http.StatusServiceUnavailable, "The bot's cluster is not connected to garam now."
	case errors.Is(err, context.Canceled):
		return http.StatusServiceUnavailable, "The request ended."
	}
	switch errorx.KindOf(err) {
	case errorx.KindUnauthenticated:
		return http.StatusUnauthorized, "Open this preview from the bot's page in garam."
	case errorx.KindPermissionDenied, errorx.KindNotFound:
		return http.StatusForbidden, "You may not see this bot's workspace."
	case errorx.KindUnavailable:
		return http.StatusServiceUnavailable, "The preview cannot be reached now."
	}
	return http.StatusBadGateway, "The preview cannot be reached now."
}

// refuse answers a plain refusal.
func refuse(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, text, status)
}

// sessionToken is the preview session's token r presents.
func sessionToken(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// tokenKey is what the check cache keeps of a token.
func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
