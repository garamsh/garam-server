package api_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/grn"
)

// awaitReceiving blocks until the fixture's server is delivering what
// the relay announces. Announcing before it does would reach nobody for
// a reason that has nothing to do with who is watching.
func (f *fixture) awaitReceiving(t *testing.T) {
	t.Helper()
	select {
	case <-f.relay.ready:
	case <-time.After(time.Second):
		t.Fatal("the server is not delivering announced events")
	}
}

// forward announces one turn event as the machine listener does when an
// adapter forwards it — from another process, over the relay.
func (f *fixture) forward(t *testing.T, bot grn.GRN, kind, body string) {
	t.Helper()
	e, err := watch.NewEvent(kind, body)
	require.NoError(t, err)
	require.NoError(t, f.relay.Announce(context.Background(), bot, e, nil))
}

// open holds a request open the way a browser watching a bot does,
// and returns the response with a reader over the stream. The returned
// function ends the request as leaving the page does.
func open(t *testing.T, base, path string, cookie *http.Cookie) (*http.Response, *bufio.Reader, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+versioned(path), nil)
	require.NoError(t, err)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		require.NoError(t, err)
	}
	leave := func() {
		cancel()
		_ = resp.Body.Close()
	}
	t.Cleanup(leave)
	return resp, bufio.NewReader(resp.Body), leave
}

// nextFrame reads one server-sent frame: everything up to the blank line
// that ends it. A comment is a frame of its own, which is what a stream
// with nothing on it carries.
func nextFrame(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	type read struct {
		frame string
		err   error
	}
	done := make(chan read, 1)
	go func() {
		var frame strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				done <- read{err: err}
				return
			}
			if line == "\n" {
				done <- read{frame: frame.String()}
				return
			}
			frame.WriteString(line)
		}
	}()
	select {
	case got := <-done:
		require.NoError(t, got.err)
		return got.frame
	case <-time.After(2 * time.Second):
		t.Fatal("nothing arrived on the stream")
		return ""
	}
}

// watchers sets up an org holding one bot, a member granted the watch
// and a member granted only the read, and returns the org, the bot and
// the two cookies.
func watchers(t *testing.T, f *fixture) (string, grn.GRN, *http.Cookie, *http.Cookie) {
	t.Helper()
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	f.permit(
		permission{userGRNOf("watcher-sub"), org.ActionBotWatch},
		permission{userGRNOf("watcher-sub"), org.ActionBotRead},
		permission{userGRNOf("reader-sub"), org.ActionBotRead},
	)
	watcher := f.sessionCookieFor(t, "watcher-sub", "Watcher")
	reader := f.sessionCookieFor(t, "reader-sub", "Reader")
	for _, subject := range []string{"watcher-sub", "reader-sub"} {
		require.NoError(t, f.orgs.AddMember(testCtx(t),
			org.NewMembership(orgGRNOf(slug), userGRNOf(subject), org.RoleMember)))
	}
	return slug, seedBot(t, f, slug), watcher, reader
}

// TestWatchBot_SurvivesTheServersReadTimeout holds a stream open past
// a server's ReadTimeout and requires an event forwarded after the bound
// to still arrive: the bound is on reading a request, not on how long a
// handler may run. The stalled client below is the control — without it
// this passes on a server that set no bound at all.
func TestWatchBot_SurvivesTheServersReadTimeout(t *testing.T) {
	const bound = 300 * time.Millisecond
	const keepAliveFrame = ": keepalive\n"

	f := newFixture(t)
	slug, held, watcher, _ := watchers(t, f)
	server := httptest.NewUnstartedServer(f.handler)
	server.Config.ReadTimeout = bound
	server.Start()
	t.Cleanup(server.Close)
	f.awaitReceiving(t)

	path := "/orgs/" + slug + "/bots/" + held.Identifier + "/watch"
	resp, stream, _ := open(t, server.URL, path, watcher)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	// Well past the bound, and past it before anything is forwarded, so
	// nothing below can have been in flight when it expired.
	time.Sleep(4 * bound)
	f.forward(t, held, "turn.output", "after the bound")
	// A keep-alive written after the bound is already the answer — the
	// handler is still writing — but the forwarded event is what says
	// the stream still carries what it is for.
	frame := nextFrame(t, stream)
	for frame == strings.TrimSuffix(keepAliveFrame, "\n") || frame == keepAliveFrame {
		frame = nextFrame(t, stream)
	}
	assert.Equal(t, "event: turn.output\ndata: after the bound\n", frame,
		"the stream died at the read bound; a watch outlives it by design (ADR-0022)")

	// The control: the same server disconnects a client that stalls
	// mid-body, so the bound above was in force rather than absent.
	conn, err := net.Dial("tcp", strings.TrimPrefix(server.URL, "http://"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	_, err = conn.Write([]byte("POST /auth/password/register HTTP/1.1\r\n" +
		"Host: garam\r\nContent-Type: application/json\r\nContent-Length: 200\r\n\r\n" +
		`{"username":"a"`))
	require.NoError(t, err)
	start := time.Now()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(10*bound)))
	_, err = conn.Read(make([]byte, 512))
	require.NoError(t, err, "the stalled client was not disconnected, so no bound is in force")
	assert.Less(t, time.Since(start), 8*bound, "the stall outlived the bound")
}

// TestWatchBot_CarriesWhatIsForwardedWhileTheStreamIsOpen is the whole
// path a person watching sees: an event forwarded to the other process
// arrives here, and one forwarded before anyone was watching does not.
// The second is the control — a stream handed everything ever announced
// would read exactly like this one without it.
func TestWatchBot_CarriesWhatIsForwardedWhileTheStreamIsOpen(t *testing.T) {
	f := newFixture(t)
	slug, held, watcher, _ := watchers(t, f)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	f.awaitReceiving(t)

	// Nobody is watching yet. The event is announced, reaches no stream,
	// and is not kept for the one that opens next (ADR-0022).
	f.forward(t, held, "turn.start", "before anyone looked")
	require.Zero(t, f.leases.held(), "a bot nobody watches left a watch behind")

	path := "/orgs/" + slug + "/bots/" + held.Identifier + "/watch"
	resp, stream, leave := open(t, server.URL, path, watcher)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	assert.Equal(t, 1, f.leases.held(), "the open stream is not counted")
	assert.Equal(t, ": keepalive\n", nextFrame(t, stream), "the stream says nothing as it opens")

	f.forward(t, held, "turn.output", "first line\nsecond line")
	// A body spanning lines is one data line per line, because a newline
	// written into one would end the event where the bot did not.
	assert.Equal(t, "event: turn.output\ndata: first line\ndata: second line\n", nextFrame(t, stream),
		"the first frame was not the event forwarded after the stream opened")

	// A stream with nothing on it still says so, which is what tells a
	// quiet bot from a connection that is gone.
	assert.Equal(t, ": keepalive\n", nextFrame(t, stream))

	// A second person watching the same bot gets their own stream, and
	// the first is undisturbed.
	secondResp, secondStream, _ := open(t, server.URL, path, watcher)
	require.Equal(t, http.StatusOK, secondResp.StatusCode)
	assert.Equal(t, 2, f.leases.held())
	assert.Equal(t, ": keepalive\n", nextFrame(t, secondStream))
	f.forward(t, held, "turn.output", "both")
	assert.Contains(t, nextFrame(t, stream), "data: both")
	assert.Contains(t, nextFrame(t, secondStream), "data: both")

	// Leaving the page ends the watch, so nothing is counted for the
	// bot once its last watcher is gone.
	leave()
	assert.Eventually(t, func() bool { return f.leases.held() == 1 }, time.Second, 10*time.Millisecond,
		"a watch outlived the stream it belonged to")
}

// TestWatchBot_RefusesACallerGrantedOnlyTheRead covers the grant
// ADR-0022 keeps separate. The same caller reading the same bot is the
// control: it is what stops being answered if the refusal comes from the
// session, the membership or the org rather than from the action.
func TestWatchBot_RefusesACallerGrantedOnlyTheRead(t *testing.T) {
	f := newFixture(t)
	slug, held, watcher, reader := watchers(t, f)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)

	path := "/orgs/" + slug + "/bots/" + held.Identifier + "/watch"
	refused, _, _ := open(t, server.URL, path, reader)
	assert.Equal(t, http.StatusForbidden, refused.StatusCode)
	assert.Zero(t, f.leases.held(), "a refused caller opened a watch")

	answered := f.do(t, "GET", "/orgs/"+slug+"/bots/"+held.Identifier, "", reader)
	require.Equal(t, http.StatusOK, answered.Code, "the read is refused too, so the refusal above proves nothing")

	granted, _, _ := open(t, server.URL, path, watcher)
	assert.Equal(t, http.StatusOK, granted.StatusCode)
}

// TestWatchBot_ReportsALeaseItCouldNotDrop covers the end of a
// stream, where the request's context is already done: nothing is
// retried and nobody is answered, the lease lapses on its own, and the
// line is the only record that one was left behind. The watch that ends
// cleanly is the control — it drops its lease, so what the report
// answers is a store that refused rather than a stream that ended.
func TestWatchBot_ReportsALeaseItCouldNotDrop(t *testing.T) {
	reported := captureReports(t)
	f := newFixture(t)
	slug, held, watcher, _ := watchers(t, f)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	f.awaitReceiving(t)
	path := "/orgs/" + slug + "/bots/" + held.Identifier + "/watch"

	resp, _, leave := open(t, server.URL, path, watcher)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	leave()
	require.Eventually(t, func() bool { return f.leases.held() == 0 },
		time.Second, 10*time.Millisecond, "a store that answers drops the lease")

	f.leases.refuseClose()
	resp, _, leave = open(t, server.URL, path, watcher)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	leave()
	assert.Eventually(t, func() bool { return strings.Contains(reported.String(), "watch not closed") },
		time.Second, 10*time.Millisecond, "a lease left behind is reported")
	assert.Equal(t, 1, f.leases.held(), "and it is still held")
}

// TestWatchBot_AnswersNotFoundForABotNobodyReported keeps a stream
// off a GRN no bot answers under: silence on this stream is what a
// bot that has said nothing looks like, so a typed identifier must not
// produce one. The seeded bot is the control.
func TestWatchBot_AnswersNotFoundForABotNobodyReported(t *testing.T) {
	f := newFixture(t)
	slug, held, watcher, _ := watchers(t, f)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)

	missing, _, _ := open(t, server.URL, "/orgs/"+slug+"/bots/0000000000000000/watch", watcher)
	assert.Equal(t, http.StatusNotFound, missing.StatusCode)
	assert.Zero(t, f.leases.held(), "a watch was opened on a bot nobody reported")

	answered, _, _ := open(t, server.URL, "/orgs/"+slug+"/bots/"+held.Identifier+"/watch", watcher)
	assert.Equal(t, http.StatusOK, answered.StatusCode)
}

// TestWatchBot_EndsOnceItsWatcherMayNot: a stream goes on while its
// watcher is signed in and holds the watch, and ends once either is over.
func TestWatchBot_EndsOnceItsWatcherMayNot(t *testing.T) {
	prev := api.SetLiveKeepAlive(20 * time.Millisecond)
	t.Cleanup(func() { api.SetLiveKeepAlive(prev) })
	for name, end := range map[string]func(t *testing.T, f *fixture, watcher *http.Cookie, lost *atomic.Bool){
		"the watcher signs out": func(t *testing.T, f *fixture, watcher *http.Cookie, _ *atomic.Bool) {
			require.Equal(t, http.StatusNoContent, f.do(t, http.MethodPost, "/auth/logout", "", watcher).Code)
		},
		"the watch is taken": func(_ *testing.T, _ *fixture, _ *http.Cookie, lost *atomic.Bool) { lost.Store(true) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			lost := &atomic.Bool{}
			f.answers(func(q policydecision.Question) (bool, error) {
				return !lost.Load() && q.Subject == userGRNOf("watcher-sub") && q.Action == org.ActionBotWatch, nil
			})
			slug, held, watcher, _ := watchers(t, f)
			server := httptest.NewServer(f.handler)
			t.Cleanup(server.Close)
			f.awaitReceiving(t)
			resp, stream, _ := open(t, server.URL, "/orgs/"+slug+"/bots/"+held.Identifier+"/watch", watcher)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			time.Sleep(200 * time.Millisecond)
			f.forward(t, held, "turn.output", "still there")
			for frame := ""; !strings.Contains(frame, "still there"); {
				frame = nextFrame(t, stream)
			}

			end(t, f, watcher, lost)
			ended := make(chan error, 1)
			go func() {
				_, err := io.Copy(io.Discard, stream)
				ended <- err
			}()
			select {
			case err := <-ended:
				require.NoError(t, err)
			case <-time.After(2 * time.Second):
				t.Fatal("the stream goes on")
			}
		})
	}
}
