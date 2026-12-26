package api_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
)

const screen = "3f1a2b4c-0000-4000-8000-000000000001"

func cursorPath(f *registrationFixture, id string) string {
	return f.path("/cowork/nodes/" + id + "/live/cursor")
}

func placed(connection, at string) string {
	return fmt.Sprintf(`{"connection":%q,"at":%q,"name":"Somebody Else","color":9}`,
		connection, base64.StdEncoding.EncodeToString([]byte(at)))
}

func told(t *testing.T, feed feedStub) document.Caret {
	t.Helper()
	select {
	case e := <-feed.events:
		require.NotNil(t, e.Caret)
		return *e.Caret
	default:
		require.FailNow(t, "nothing was announced")
		return document.Caret{}
	}
}

func TestCoworkCursor_ThePersonIsNamedByTheServerAndScreensByPersonAndID(t *testing.T) {
	f, _, feed := newLiveFixture(t)
	path := cursorPath(f, liveID)

	rec := f.do(t, "PUT", path, placed(screen, "here"), f.member)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	mine := told(t, feed)
	assert.Equal(t, userGRNOf("member-sub").String(), mine.Person)
	assert.Equal(t, "name of "+userGRNOf("member-sub").String(), mine.Name, "no name the sender wrote")
	assert.True(t, mine.Color >= 0 && mine.Color < 6, "nor a colour")
	assert.Equal(t, []byte("here"), mine.At)
	assert.NotEqual(t, screen, mine.Connection)

	f.allowed[permission{userGRNOf("reader-sub"), org.ActionDocumentWrite}] = true
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", path, placed(screen, "there"), f.reader).Code)
	theirs := told(t, feed)
	assert.NotEqual(t, mine.Connection, theirs.Connection,
		"two people who send one ID do not move or remove each other's cursor")

	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", path, fmt.Sprintf(`{"connection":%q}`, screen), f.member).Code)
	gone := told(t, feed)
	assert.Equal(t, mine.Connection, gone.Connection, "one person's screen stays one")
	assert.Empty(t, gone.At)
}

func TestCoworkCursor_OnlyAnEditorWithAPlaceOfTwoHundredBytesSends(t *testing.T) {
	f, stub, feed := newLiveFixture(t)
	path := cursorPath(f, liveID)
	f.allowed[permission{userGRNOf("reader-sub"), org.ActionDocumentRead}] = true

	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path, placed(screen, "x"), f.reader).Code,
		"reading a page is not enough to be seen on it")
	assert.Equal(t, http.StatusNoContent, f.do(t, "PUT", path, placed(screen, strings.Repeat("a", 200)), f.member).Code)
	told(t, feed)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", path, placed(screen, strings.Repeat("a", 201)), f.member).Code)
	assert.Equal(t, http.StatusBadRequest,
		f.do(t, "PUT", path, placed("00000000-0000-0000-0000-000000000000", "x"), f.member).Code)

	stub.refused = document.ErrNotLive
	other := cursorPath(f, "0e5f6a10-0000-4000-8000-0000000000b2")
	f.server.WithLive(stub, feed)
	assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", other, placed(screen, "x"), f.member).Code,
		"only a page or a canvas has places in it")
	assert.Empty(t, feed.events)
}

func TestCoworkCursor_FiveASecondFromAConnectionAndTwentyFromAPerson(t *testing.T) {
	f, _, feed := newLiveFixture(t)
	path := cursorPath(f, liveID)
	send := func(connection string) int {
		rec := f.do(t, "PUT", path, placed(connection, "x"), f.member)
		if rec.Code == http.StatusNoContent {
			told(t, feed)
		}
		return rec.Code
	}
	start := time.Now()
	for range 5 {
		require.Equal(t, http.StatusNoContent, send(screen))
	}
	assert.Equal(t, http.StatusTooManyRequests, send(screen), "the sixth of one connection")

	sent := 6
	for i := 2; sent < 20; i++ {
		require.Equal(t, http.StatusNoContent, send(fmt.Sprintf("3f1a2b4c-0000-4000-8000-0000000000%02d", i)))
		sent++
	}
	code := send("3f1a2b4c-0000-4000-8000-000000000099")
	if time.Since(start) < time.Second {
		assert.Equal(t, http.StatusTooManyRequests, code, "a new ID does not get round the person's bound")
	}
}

// TestCoworkCursor_WhetherAPersonMaySendIsAskedOnceASecondAsAProbe holds
// that a moving cursor neither asks the policy service at every place
// nor records a decision.
func TestCoworkCursor_WhetherAPersonMaySendIsAskedOnceASecondAsAProbe(t *testing.T) {
	f, _, feed := newLiveFixture(t)
	path := cursorPath(f, liveID)
	var recorded, probed atomic.Int32
	f.grants = func(q policydecision.Question) bool {
		if q.Action == org.ActionDocumentWrite {
			recorded.Add(1)
		}
		return true
	}
	f.probe = func(q policydecision.Question) bool {
		if q.Action == org.ActionDocumentWrite {
			probed.Add(1)
		}
		return true
	}
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", path, placed(screen, "a"), f.member).Code)
	told(t, feed)
	first := probed.Load()
	require.Positive(t, first)
	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", path, placed(screen, "b"), f.member).Code)
	told(t, feed)
	assert.Equal(t, first, probed.Load(), "the answer is held")
	assert.Zero(t, recorded.Load(), "and it is asked as a probe")
}

// sseEvents reads the names and data of a stream's events until it ends.
func sseEvents(res *http.Response) <-chan [2]string {
	out := make(chan [2]string, 16)
	go func() {
		defer close(out)
		lines := bufio.NewScanner(res.Body)
		name := ""
		for lines.Scan() {
			line := lines.Text()
			if rest, ok := strings.CutPrefix(line, "event: "); ok {
				name = rest
			}
			if rest, ok := strings.CutPrefix(line, "data: "); ok {
				out <- [2]string{name, rest}
			}
		}
	}()
	return out
}

func openStream(t *testing.T, ctx context.Context, f *registrationFixture, id string, sign func(*http.Request)) (*http.Response, func()) {
	t.Helper()
	srv := httptest.NewServer(f.handler)
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(f.path("/cowork/nodes/"+id+"/live/stream")), nil)
	require.NoError(t, err)
	sign(req)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode)
	return res, func() { _ = res.Body.Close(); srv.Close() }
}

func TestCoworkCursor_APersonsStreamIsSentThePlace(t *testing.T) {
	f, _, _ := newLiveFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, done := openStream(t, ctx, f, liveID, func(r *http.Request) { r.AddCookie(f.member) })
	defer done()

	require.Equal(t, http.StatusNoContent, f.do(t, "PUT", cursorPath(f, liveID), placed(screen, "here"), f.member).Code)
	e := <-sseEvents(res)
	assert.Equal(t, "cursor", e[0])
	var got apigen.CoworkLiveCursor
	require.NoError(t, json.Unmarshal([]byte(e[1]), &got))
	require.NotNil(t, got.At)
	assert.Equal(t, []byte("here"), *got.At)
	assert.Equal(t, userGRNOf("member-sub").String(), got.Person)
}

// TestCoworkCursor_ABotNeitherSendsNorIsSentAPlace holds that a place
// stays between people's own screens.
func TestCoworkCursor_ABotNeitherSendsNorIsSentAPlace(t *testing.T) {
	d := newDelegatedReadHolding(t, deskSession{cut: &atomic.Bool{}}, noPersonalBots{})
	d.f.grants = func(policydecision.Question) bool { return true }
	feed := feedStub{events: make(chan document.LiveEvent, 4)}
	d.f.server.WithLive(&liveStub{}, feed)
	_, token := d.f.activeBotCredential(t, d.registered)
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	srv := httptest.NewServer(d.f.handler)
	defer srv.Close()
	req, err := http.NewRequestWithContext(ctx, "PUT", srv.URL+versioned(cursorPath(d.f, planID)), strings.NewReader(placed(screen, "x")))
	require.NoError(t, err)
	bearer(req)
	refused, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = refused.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, refused.StatusCode)

	res, done := openStream(t, ctx, d.f, planID, bearer)
	defer done()
	feed.events <- document.LiveEvent{Caret: &document.Caret{Connection: "c", Person: "p"}}
	feed.events <- document.LiveEvent{Update: []byte{1}, Revision: 2}
	assert.Equal(t, "update", (<-sseEvents(res))[0], "the place before it was not written")
}

// TestCoworkCursor_AStreamThatLostThePageIsSentNothingMore holds that the
// question is asked again before an event and not only at a keep-alive,
// and that one that cannot be answered closes the stream too.
func TestCoworkCursor_AStreamThatLostThePageIsSentNothingMore(t *testing.T) {
	prev := api.SetLiveAnswerHeld(0)
	t.Cleanup(func() { api.SetLiveAnswerHeld(prev) })
	for name, lose := range map[string]func(f *registrationFixture){
		"the read is taken": func(f *registrationFixture) {
			delete(f.allowed, permission{userGRNOf("member-sub"), org.ActionDocumentRead})
		},
		"the policy service does not answer": func(f *registrationFixture) {
			f.fault = errorx.New(errorx.KindUnavailable, "no answer")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _, feed := newLiveFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, done := openStream(t, ctx, f, liveID, func(r *http.Request) { r.AddCookie(f.member) })
			defer done()
			events := sseEvents(res)
			feed.events <- document.LiveEvent{Caret: &document.Caret{Connection: "c", Person: "p"}}
			require.Equal(t, "cursor", (<-events)[0], "control: it is written while it may be")

			lose(f)
			feed.events <- document.LiveEvent{Caret: &document.Caret{Connection: "c", Person: "p"}}
			_, more := <-events
			assert.False(t, more, "nothing more is written")
			assert.NoError(t, ctx.Err(), "and the server ended the stream, long before a keep-alive")
		})
	}
}
