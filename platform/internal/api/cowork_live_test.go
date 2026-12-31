package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// liveStub answers the live store the routes read.
type liveStub struct {
	pushed  []byte
	editor  string
	refused error
	writing []document.WritingMark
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

func (s *liveStub) Writing(context.Context, grn.GRN, string) ([]document.WritingMark, error) {
	return s.writing, s.refused
}

func (s *liveStub) CheckLive(context.Context, grn.GRN, string) error { return s.refused }

// feedStub follows through one channel the test sends on.
type feedStub struct{ events chan document.LiveEvent }

func (f feedStub) Follow(context.Context, string) (<-chan document.LiveEvent, func()) {
	return f.events, func() {}
}

// AnnounceCaret hands the place back to the one follower, as the feed of
// a single process would.
func (f feedStub) AnnounceCaret(_ context.Context, _ string, c document.Caret) error {
	f.events <- document.LiveEvent{Caret: &c}
	return nil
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
	assert.Contains(t, res.Header.Get("Cache-Control"), "no-transform")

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
	var lost atomic.Bool
	f.grants = func(q policydecision.Question) bool {
		return !lost.Load() && q.Subject == userGRNOf("member-sub") && q.Action == org.ActionDocumentRead
	}
	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentRead})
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

	lost.Store(true)
	_, err = io.Copy(io.Discard, res.Body)
	assert.NoError(t, err, "the server ends the stream; the reader did not give up")
	assert.NoError(t, ctx.Err(), "and it did so before the test's own deadline")
}

// TestCoworkLive_ALostPageEndsItsStreamBeforeTheNextKeepAlive holds that
// a stream does not wait for its keep-alive to find that the page was
// taken from its reader.
func TestCoworkLive_ALostPageEndsItsStreamBeforeTheNextKeepAlive(t *testing.T) {
	f, _, _ := newLiveFixture(t)
	var lost atomic.Bool
	f.grants = func(q policydecision.Question) bool {
		return !lost.Load() && q.Subject == userGRNOf("member-sub") && q.Action == org.ActionDocumentRead
	}
	delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentRead})
	keepAlive := api.SetLiveKeepAlive(time.Hour)
	recheck := api.SetLiveRecheck(20 * time.Millisecond)
	t.Cleanup(func() { api.SetLiveKeepAlive(keepAlive); api.SetLiveRecheck(recheck) })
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

	lost.Store(true)
	_, err = io.Copy(io.Discard, res.Body)
	assert.NoError(t, err, "the server ends the stream; the reader did not give up")
	assert.NoError(t, ctx.Err(), "and it did so before the test's own deadline")
}

// switchedBots is noPersonalBots where off switches every bot off.
type switchedBots struct {
	noPersonalBots
	off *atomic.Bool
}

func (b switchedBots) SwitchedOff(context.Context, grn.GRN, grn.GRN) (bool, error) {
	return b.off.Load(), nil
}

// switchedRecords is switchedBots as the whole store of bot records.
type switchedRecords struct {
	switchedBots
	*memoryBotRecords
}

func (r switchedRecords) GetPersonal(ctx context.Context, bot grn.GRN) (botrecord.PersonalBot, error) {
	return r.switchedBots.GetPersonal(ctx, bot)
}

func (r switchedRecords) SwitchedOff(ctx context.Context, organization, bot grn.GRN) (bool, error) {
	return r.switchedBots.SwitchedOff(ctx, organization, bot)
}

// TestCoworkLive_ADelegatedStreamIsClosedOnceATokensSwitchIsOff holds
// that a stream a bot opened with its delegated token, still allowed by
// the policy, ends at the next keep-alive once the bot is switched off,
// its owner suspended, its run ended, or the session or the key of its
// device taken, and goes on while none is.
func TestCoworkLive_ADelegatedStreamIsClosedOnceATokensSwitchIsOff(t *testing.T) {
	prev := api.SetLiveKeepAlive(20 * time.Millisecond)
	t.Cleanup(func() { api.SetLiveKeepAlive(prev) })
	const clusterKeyWithdrawn, runEnded = "the cluster's key is withdrawn", "the run it is for ended"
	for name, turn := range map[string]func(t *testing.T, d delegatedRead, off, cut, unkeyed *atomic.Bool){
		"the bot is switched off":     func(_ *testing.T, _ delegatedRead, off, _, _ *atomic.Bool) { off.Store(true) },
		"the device's session is cut": func(_ *testing.T, _ delegatedRead, _, cut, _ *atomic.Bool) { cut.Store(true) },
		"the desktop's key is taken":  func(_ *testing.T, _ delegatedRead, _, _, unkeyed *atomic.Bool) { unkeyed.Store(true) },
		clusterKeyWithdrawn:           func(_ *testing.T, _ delegatedRead, _, _, unkeyed *atomic.Bool) { unkeyed.Store(true) },
		runEnded:                      func(_ *testing.T, d delegatedRead, _, _, _ *atomic.Bool) { d.runs.end("one") },
		"the owner is suspended": func(t *testing.T, d delegatedRead, _, _, _ *atomic.Bool) {
			_, err := d.f.orgs.SuspendMember(testCtx(t), orgGRNOf(d.f.slug), userGRNOf("member-sub"), "")
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			off, cut, unkeyed := &atomic.Bool{}, &atomic.Bool{}, &atomic.Bool{}
			d := newDelegatedReadHolding(t, deskSession{cut: cut, unkeyed: unkeyed}, switchedBots{off: off})
			feed := feedStub{events: make(chan document.LiveEvent, 4)}
			d.f.server.WithLive(&liveStub{}, feed)
			srv := httptest.NewServer(d.f.handler)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			path := versioned(d.f.path("/cowork/nodes/" + planID + "/live/stream"))
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
			require.NoError(t, err)
			d.runs.standing["one"] = botrun.Standing{ID: "one", Kind: botrun.KindOwner}
			token := d.issue(t)
			if name == runEnded {
				token = d.issueRun(t, "one", "iam:document.read")
			}
			if name == clusterKeyWithdrawn {
				d.declared.live = true
				d.f.allowed[permission{orgGRNOf(d.f.slug), org.ActionDocumentRead}] = true
				token = d.issueDeclared(t)
			}
			req.Header.Set("Authorization", dpop.TokenType+" "+token)
			claims := dpoptest.Claims(http.MethodGet, "https://garam.test/api"+path, time.Now())
			claims["ath"] = dpop.TokenHash(token)
			req.Header.Set(dpop.Header, d.proving.Sign(t, d.proving.Header(t), claims))
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)

			lines := bufio.NewScanner(res.Body)
			for range 3 {
				require.True(t, lines.Scan(), "control: the stream is kept alive while every switch is on")
			}
			turn(t, d, off, cut, unkeyed)
			for lines.Scan() {
			}
			assert.NoError(t, lines.Err(), "the server ends the stream; the bot did not give up")
			assert.NoError(t, ctx.Err(), "and it did so before the test's own deadline")
		})
	}
}

// TestCoworkLive_AStreamIsClosedOnceWhatOpenedItIsNoLongerAccepted holds
// that a stream opened with a session or with a bot's own credential,
// still allowed by the policy, ends at the next keep-alive once the
// session is signed out, the bot is switched off or its registration
// ended, or its owner suspended, and goes on while none is.
func TestCoworkLive_AStreamIsClosedOnceWhatOpenedItIsNoLongerAccepted(t *testing.T) {
	prev := api.SetLiveKeepAlive(20 * time.Millisecond)
	t.Cleanup(func() { api.SetLiveKeepAlive(prev) })
	for name, c := range map[string]struct {
		bot  bool
		turn func(t *testing.T, d delegatedRead, off *atomic.Bool)
	}{
		"the session is signed out": {turn: func(t *testing.T, d delegatedRead, _ *atomic.Bool) {
			require.Equal(t, http.StatusNoContent, d.f.do(t, "POST", "/auth/logout", "", d.f.member).Code)
		}},
		"the bot is switched off": {bot: true, turn: func(_ *testing.T, _ delegatedRead, off *atomic.Bool) { off.Store(true) }},
		"the bot's registration ended": {bot: true, turn: func(t *testing.T, d delegatedRead, _ *atomic.Bool) {
			require.Equal(t, http.StatusNoContent, d.f.do(t, "DELETE", d.f.botPath(d.registered, ""), "", d.f.member).Code)
		}},
		"the bot's owner is suspended": {bot: true, turn: func(t *testing.T, d delegatedRead, _ *atomic.Bool) {
			_, err := d.f.orgs.SuspendMember(testCtx(t), orgGRNOf(d.f.slug), userGRNOf("member-sub"), "")
			require.NoError(t, err)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			off := &atomic.Bool{}
			d := newDelegatedReadHolding(t, deskSession{cut: &atomic.Bool{}}, switchedBots{off: off})
			d.f.server.WithBotRecords(switchedRecords{switchedBots{off: off}, &memoryBotRecords{}}, nil)
			d.f.grants = func(q policydecision.Question) bool { return q.Action == org.ActionDocumentRead }
			d.f.server.WithLive(&liveStub{}, feedStub{events: make(chan document.LiveEvent, 4)})
			srv := httptest.NewServer(d.f.handler)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			path := versioned(d.f.path("/cowork/nodes/" + planID + "/live/stream"))
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
			require.NoError(t, err)
			if c.bot {
				_, token := d.f.activeBotCredential(t, d.registered)
				req.Header.Set("Authorization", "Bearer "+token)
			} else {
				req.AddCookie(d.f.member)
			}
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)
			lines := bufio.NewScanner(res.Body)
			for range 3 {
				require.True(t, lines.Scan(), "control: the stream is kept alive while it is accepted")
			}
			c.turn(t, d, off)
			for lines.Scan() {
			}
			assert.NoError(t, lines.Err(), "the server ends the stream; the caller did not give up")
			assert.NoError(t, ctx.Err(), "and it did so before the test's own deadline")
		})
	}
}

// TestCoworkPage_AnUnreadablePageAndNoPageCostTheSameQuestions holds
// that a write refused on a page the caller may not read, and on an ID
// that names none, ask the policy service as often and answer the same,
// so neither the answer nor its latency tells that the page exists.
func TestCoworkPage_AnUnreadablePageAndNoPageCostTheSameQuestions(t *testing.T) {
	f, _, _ := newLiveFixture(t)
	const noPage = "0e5f6a10-0000-4000-8000-0000000000ff"
	var asked int
	f.grants = func(policydecision.Question) bool { asked++; return false }
	f.probe = func(policydecision.Question) bool { asked++; return false }
	count := func(method, id string) (int, int, string) {
		asked = 0
		rec := f.do(t, method, f.path("/cowork/pages/"+id), `{"version":1,"title":"Taken"}`, f.reader)
		return asked, rec.Code, rec.Body.String()
	}
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		held, heldCode, heldBody := count(method, liveID)
		none, noneCode, noneBody := count(method, noPage)
		assert.Equal(t, http.StatusNotFound, heldCode, method)
		assert.Equal(t, noneCode, heldCode, method)
		assert.Equal(t, noneBody, heldBody, method)
		assert.NotZero(t, held, method)
		assert.Equal(t, none, held, "%s asks the policy service as often", method)
	}
}

// TestCoworkPage_AViewWithoutAFilterOrASortAnswersEmptyLists holds the
// spec's two required lists of a view: a view that has neither answers
// each empty and never null.
func TestCoworkPage_AViewWithoutAFilterOrASortAnswersEmptyLists(t *testing.T) {
	f := newRegistrationFixture(t)
	store := newBotCowork()
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage,
		Sheet: &cowork.Sheet{Views: []cowork.View{{ID: "table", Name: "Table"}}}}
	f.server.WithCowork(store)
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = true
	rec := f.do(t, http.MethodGet, f.path("/cowork/pages/"+liveID), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var page struct {
		Sheet struct{ Views []map[string]json.RawMessage }
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.NotEmpty(t, page.Sheet.Views)
	for _, v := range page.Sheet.Views {
		assert.Equal(t, "[]", string(v["filter"]))
		assert.Equal(t, "[]", string(v["sort"]))
	}
}
