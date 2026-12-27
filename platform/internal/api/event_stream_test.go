package api_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/watch"
)

// quietStream is a stream over which nothing happens once it is open.
type quietStream func(t *testing.T) (handler http.Handler, path string, who *http.Cookie)

// quietStreams are the streams `serve api` writes itself, each with
// every timer of its own set past the test.
var quietStreams = map[string]quietStream{
	"the bot watch": func(t *testing.T) (http.Handler, string, *http.Cookie) {
		f := newFixture(t)
		slug, held, watcher, _ := watchers(t, f)
		f.awaitReceiving(t)
		return f.handler, "/orgs/" + slug + "/bots/" + held.Identifier + "/watch", watcher
	},
	"the live page": func(t *testing.T) (http.Handler, string, *http.Cookie) {
		f, _, _ := newLiveFixture(t)
		return f.handler, f.path("/cowork/nodes/" + liveID + "/live/stream"), f.member
	},
	"the chat's work": func(t *testing.T) (http.Handler, string, *http.Cookie) {
		f := newWorksFixture(t)
		f.server.WithChatWorks(f.works, time.Hour, time.Hour, time.Hour)
		return f.handler, f.path("/chat/work-stream?with=" + f.bot), f.member
	},
	"presence": func(t *testing.T) (http.Handler, string, *http.Cookie) {
		f := newPresenceFixture(t)
		changes := toldChanges(make(chan struct{}))
		f.server.WithPresenceStream(presence.NewBoard(f.store, changes, time.Millisecond), time.Hour, time.Hour)
		return f.handler, f.path("/presence/stream"), f.member
	},
}

func TestEventStreams_AQuietOneSaysALineAndOutlivesTheReadBound(t *testing.T) {
	const bound = 200 * time.Millisecond
	for name, open := range quietStreams {
		t.Run(name, func(t *testing.T) {
			handler, path, who := open(t)
			ended := make(chan struct{})
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(ended)
				handler.ServeHTTP(w, r)
			}))
			srv.Config.ReadTimeout = bound
			srv.Start()
			t.Cleanup(srv.Close)
			ctx, leave := context.WithTimeout(context.Background(), 5*time.Second)
			defer leave()
			req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(path), nil)
			require.NoError(t, err)
			req.AddCookie(who)
			res, err := srv.Client().Do(req)
			require.NoError(t, err)
			defer func() { _ = res.Body.Close() }()
			require.Equal(t, http.StatusOK, res.StatusCode)

			// Nothing has happened, and the keep-alive is far off.
			line, err := bufio.NewReader(res.Body).ReadString('\n')
			require.NoError(t, err)
			assert.Equal(t, ": keepalive\n", line)

			select {
			case <-ended:
				require.FailNow(t, "the stream ended on its own")
			case <-time.After(3 * bound):
			}
			leave()
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				require.FailNow(t, "the stream outlived its reader")
			}
		})
	}
}

// The console's proxy ends a response silent for 30 seconds, so a
// keep-alive at half of that is in time however late it is written.
func TestEventStreams_BeatWellWithinWhatTheProxyAllows(t *testing.T) {
	const within = 15 * time.Second
	live := api.SetLiveKeepAlive(within)
	api.SetLiveKeepAlive(live)

	assert.LessOrEqual(t, presence.Beat, within, "presence and the chat's work")
	assert.LessOrEqual(t, live, within, "the live page")
	assert.LessOrEqual(t, api.RemoteBeat, within, "a remote device's stream")
	assert.LessOrEqual(t, watch.DefaultLease/3, within, "the bot watch")
}
