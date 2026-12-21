package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// liveStub answers the live store the routes read.
type liveStub struct {
	pushed  []byte
	editor  string
	refused error
}

func (s *liveStub) JoinLive(_ context.Context, _ grn.GRN, _ string) (document.LiveSync, error) {
	return document.LiveSync{Update: []byte{1, 2}, Revision: 4}, s.refused
}

func (s *liveStub) PushLive(_ context.Context, _ grn.GRN, editor, id string, update []byte) (document.LivePush, error) {
	s.pushed, s.editor = update, editor
	return document.LivePush{Node: document.Node{ID: id, Title: "Plan", Kind: document.NodePage, Body: "hi"}, Revision: 5}, s.refused
}

func (s *liveStub) LiveSince(_ context.Context, _ grn.GRN, _ string, vector []byte) (document.LiveSync, error) {
	return document.LiveSync{Update: append([]byte{9}, vector...), Revision: 5}, s.refused
}

func (s *liveStub) CheckLive(context.Context, grn.GRN, string) error { return s.refused }

// feedStub follows through one channel the test sends on.
type feedStub struct{ events chan document.LiveEvent }

func (f feedStub) Follow(context.Context, string) (<-chan document.LiveEvent, func()) {
	return f.events, func() {}
}

// liveID is the page the live routes are asked of.
const liveID = "0e5f6a10-0000-4000-8000-0000000000a1"

func newLiveFixture(t *testing.T) (*registrationFixture, *liveStub, feedStub) {
	t.Helper()
	f := newRegistrationFixture(t)
	store := newBotCowork()
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage}
	f.server.WithCowork(store)
	stub, feed := &liveStub{}, feedStub{events: make(chan document.LiveEvent, 4)}
	f.server.WithLive(stub, feed)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentWrite}] = true
	return f, stub, feed
}

func TestCoworkLive_JoinPushAndCatchUpAnswerAsTheStoreDoes(t *testing.T) {
	f, stub, _ := newLiveFixture(t)
	base := f.path("/cowork/nodes/" + liveID + "/live")

	rec := f.do(t, "GET", base, "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	joined := decodeBody[apigen.CoworkLiveSync](t, rec)
	assert.Equal(t, []byte{1, 2}, joined.Update)
	assert.Equal(t, int64(4), joined.Revision)

	rec = f.do(t, "POST", base+"/updates", `{"update":"AwQ="}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []byte{3, 4}, stub.pushed)
	assert.Equal(t, userGRNOf("member-sub").String(), stub.editor, "the update is the signed-in editor's")
	assert.Equal(t, int64(5), decodeBody[apigen.CoworkLivePush](t, rec).Revision)

	rec = f.do(t, "POST", base+"/since", `{"stateVector":"BQ=="}`, f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []byte{9, 5}, decodeBody[apigen.CoworkLiveSync](t, rec).Update)

	rec = f.do(t, "POST", base+"/updates", `{"update":""}`, f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "join again from its state")
}

func TestCoworkLive_ARefusalKeepsItsCodeAndWritingIsRequired(t *testing.T) {
	f, stub, _ := newLiveFixture(t)
	base := f.path("/cowork/nodes/" + liveID + "/live")

	stub.refused = document.ErrNotLive
	rec := f.do(t, "GET", base, "", f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "only a page or a canvas")

	stub.refused = document.ErrLiveUpdate
	rec = f.do(t, "POST", base+"/updates", `{"update":"AwQ="}`, f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "join again from its state")

	stub.refused = nil
	for _, c := range []struct{ method, path, body string }{
		{"GET", base, ""}, {"POST", base + "/updates", `{"update":"AwQ="}`},
		{"POST", base + "/since", `{"stateVector":"BQ=="}`}, {"GET", base + "/stream", ""},
	} {
		rec = f.do(t, c.method, c.path, c.body, f.reader)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%s %s needs iam:document.read, and a page the caller may not read is not found", c.method, c.path)
	}

	f.allowed[permission{userGRNOf("reader-sub"), org.ActionDocumentRead}] = true
	rec = f.do(t, "POST", base+"/updates", `{"update":"AwQ="}`, f.reader)
	assert.Equal(t, http.StatusForbidden, rec.Code, "a page the caller may read and not write is refused its push")
	assert.Equal(t, http.StatusOK, f.do(t, "GET", base, "", f.reader).Code)
}

func TestCoworkLive_TheStreamWritesEachUpdateWithItsRevision(t *testing.T) {
	f, _, feed := newLiveFixture(t)
	srv := httptest.NewServer(f.handler)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(f.path("/cowork/nodes/"+liveID+"/live/stream")), nil)
	require.NoError(t, err)
	req.AddCookie(f.member)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	assert.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))

	feed.events <- document.LiveEvent{Update: []byte{7, 8}, Revision: 6}
	lines := bufio.NewScanner(res.Body)
	var id, event, data string
	for lines.Scan() && data == "" {
		line := lines.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		}
	}
	assert.Equal(t, "6", id)
	assert.Equal(t, "update", event)
	var got apigen.CoworkLiveEvent
	require.NoError(t, json.Unmarshal([]byte(data), &got))
	assert.Equal(t, apigen.CoworkLiveEvent{Update: []byte{7, 8}, Revision: 6}, got)
}

// TestCoworkLive_AStreamIsClosedWhenTheReaderLosesThePage holds that a
// stream open when the page's read is taken from the reader ends at the
// next keep-alive instead of carrying the page's updates on.
func TestCoworkLive_AStreamIsClosedWhenTheReaderLosesThePage(t *testing.T) {
	f, _, _ := newLiveFixture(t)
	prev := api.SetLiveKeepAlive(20 * time.Millisecond)
	t.Cleanup(func() { api.SetLiveKeepAlive(prev) })
	srv := httptest.NewServer(f.handler)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(f.path("/cowork/nodes/"+liveID+"/live/stream")), nil)
	require.NoError(t, err)
	req.AddCookie(f.member)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentRead})
	_, err = io.Copy(io.Discard, res.Body)
	assert.NoError(t, err, "the server ends the stream; the reader did not give up")
	assert.NoError(t, ctx.Err(), "and it did so before the test's own deadline")
}
