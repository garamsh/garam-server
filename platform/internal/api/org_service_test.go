package api_test

import (
	"context"
	"errors"

	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// switchStub has every service on until off is set.
type switchStub struct{ off atomic.Bool }

func (s *switchStub) On(context.Context, grn.GRN, string) (bool, error) { return !s.off.Load(), nil }

func (s *switchStub) Changes(context.Context, grn.GRN) (map[string]orgservice.Change, error) {
	return nil, nil
}

func (s *switchStub) Set(context.Context, grn.GRN, string, bool, string) error { return nil }

// A live stream of a page ends once Cowork is turned off, whichever of
// its three looks meets it first: the keep-alive, the recheck and the
// one before an update is written.
func TestOrgService_ALiveStreamEndsWithCoworkOff(t *testing.T) {
	const soon, never = 20 * time.Millisecond, time.Hour
	for name, c := range map[string]struct {
		keepAlive, recheck time.Duration
		event              bool
	}{
		"at a keep-alive":  {keepAlive: soon, recheck: never},
		"at a recheck":     {keepAlive: never, recheck: soon},
		"before an update": {keepAlive: never, recheck: never, event: true},
	} {
		t.Run(name, func(t *testing.T) {
			keepAlive, recheck := api.SetLiveKeepAlive(c.keepAlive), api.SetLiveRecheck(c.recheck)
			held := api.SetLiveAnswerHeld(0)
			t.Cleanup(func() {
				api.SetLiveKeepAlive(keepAlive)
				api.SetLiveRecheck(recheck)
				api.SetLiveAnswerHeld(held)
			})
			f, _, feed := newLiveFixture(t)
			services := &switchStub{}
			f.server.WithServices(services)
			srv := httptest.NewServer(f.handler)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(f.path("/cowork/nodes/"+liveID+"/live/stream")), nil)
			require.NoError(t, err)
			req.AddCookie(f.member)
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer func() { _ = res.Body.Close() }()
			require.Equal(t, http.StatusOK, res.StatusCode)

			services.off.Store(true)
			if c.event {
				feed.events <- document.LiveEvent{Update: []byte{7}, Revision: 6}
			}
			body, err := io.ReadAll(res.Body)
			assert.NoError(t, err, "the server ends the stream; the reader did not give up")
			assert.NotContains(t, string(body), "event: update")
		})
	}
}

// failedTasks cannot read whether an organization's tasks are moved.
type failedTasks struct{ task.Repository }

func (failedTasks) Open(context.Context, grn.GRN) error { return errors.New("the database is away") }

// A switch asked while the tasks' state is not read fails, and does not
// say the tasks are not moved.
func TestOrgService_AStateOfTasksNotReadIsAnError(t *testing.T) {
	e := newErrandFixture(t)
	e.f.allowed[permission{userGRNOf("member-sub"), org.ActionOrgUpdate}] = true
	e.f.server.WithServices(&switchStub{}).WithTasks(failedTasks{})
	req := httptest.NewRequest(http.MethodPut, versioned("/orgs/"+e.f.slug+"/services"), strings.NewReader(`{"name":"cowork","on":false}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(e.f.member)
	rec := httptest.NewRecorder()
	e.f.handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
}
