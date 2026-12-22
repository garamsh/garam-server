package api_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

const editBody = `{"version":1,"note":"tidy","blocks":[{"block":"1:2","was":"two","text":"TWO"}]}`

// readsAllBut answers the questions nobody acts on as the policy
// service does for a caller who may read every page but the one named.
func readsAllBut(f *registrationFixture, page string) func(policydecision.Question) bool {
	return func(q policydecision.Question) bool {
		return q.Resource.Identifier != page && f.allowed[permission{q.Subject, q.Action}]
	}
}

func TestEditCoworkPage_AnswersAppliedOrRetryAndWakesWhomItNewlyMentions(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)
	other, _ := f.activeBot(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	path := f.path("/cowork/pages/" + liveID + "/edits")

	store.answer = document.EditAnswer{Version: 2}
	body := `{"version":1,"cause":"` + liveID + `","blocks":[{"text":"for [@Other](person:` + other.Grn + `)"}]}`
	rec := f.bearerDo(t, "POST", path, body, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"outcome":"applied","version":2}`, rec.Body.String())
	require.Len(t, store.edited, 1)
	assert.Equal(t, document.Cause{Kind: document.CauseItem, Page: liveID}, store.edited[0].Why)
	require.Len(t, f.store.mail, 1)
	assert.Equal(t, other.Grn, f.store.mail[0].Bot.String())
	assert.Zero(t, store.writes, "the store counts a bot's edits as it writes them")

	until := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	store.answer = document.EditAnswer{Reason: document.RetryWriting, RetryAt: until, Blocks: []string{"1:2"}}
	rec = f.bearerDo(t, "POST", path, body, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"outcome":"retry","reason":"writing","retryAt":"2026-12-22T01:02:03Z","blocks":["1:2"]}`, rec.Body.String())
	assert.Len(t, f.store.mail, 1, "an edit that was not applied wakes nobody")
}

func TestEditCoworkPage_RefusesAnEditThatIsNotWellFormedOrNamesAPageTheCallerDoesNotRead(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	path := f.path("/cowork/pages/" + liveID + "/edits")
	for name, body := range map[string]string{
		"no version": `{"version":0,"blocks":[{"text":"x"}]}`,
		"no blocks":  `{"version":1,"blocks":[]}`,
		"two lines":  `{"version":1,"blocks":[{"text":"a\nb"}]}`,
		"a note":     `{"version":1,"note":"` + strings.Repeat("x", 201) + `","blocks":[{"text":"x"}]}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.bearerDo(t, "POST", path, body, token).Code, name)
	}
	rec := f.bearerDo(t, "POST", path, `{"version":1,"cause":"00000000-0000-4000-8000-00000000dead","blocks":[{"text":"x"}]}`, token)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a cause that is not there")
	assert.Empty(t, store.edited)
}

// TestCoworkPageHistory_AsksToWriteThePage holds that the operations
// that change a page ask document.write on it, and the blocks its read.
func TestCoworkPageHistory_AsksToWriteThePage(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	reader := userGRNOf("reader-sub")
	f.allowed[permission{reader, org.ActionDocumentWrite}] = false
	base := f.path("/cowork/pages/" + liveID)
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/edits", editBody}, {"POST", "/revert", `{"version":1}`},
		{"POST", "/take-back", `{"principal":"` + reader.String() + `","since":1}`}, {"PUT", "/versions/1/name", `{"name":"v"}`},
	} {
		assert.Equal(t, http.StatusForbidden, f.do(t, c.method, base+c.path, c.body, f.reader).Code, c.path)
	}
	f.allowed[permission{reader, org.ActionDocumentRead}] = false
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", base+"/blocks", "", f.reader).Code)
	assert.Empty(t, store.edited)
}

func TestCoworkBot_AWritePastSixtyAMinuteIsRefusedAndAPersonsIsNotCounted(t *testing.T) {
	f, store, _, token := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	store.admits = 2
	patch := `{"body":"x","version":1}`
	require.Equal(t, http.StatusCreated, f.bearerDo(t, "POST", f.path("/cowork/pages"), `{"title":"a"}`, token).Code)
	require.Equal(t, http.StatusOK, f.bearerDo(t, "PATCH", f.path("/cowork/pages/"+liveID), patch, token).Code)
	require.Equal(t, http.StatusOK, f.bearerDo(t, "GET", f.path("/cowork/pages/"+liveID), "", token).Code, "a read is not counted")
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/cowork/pages", `{"title":"b"}`}, {"PATCH", "/cowork/pages/" + liveID, patch},
		{"PATCH", "/cowork/pages/" + liveID + "/properties", `{"version":1,"properties":{}}`},
	} {
		rec := f.bearerDo(t, c.method, f.path(c.path), c.body, token)
		assert.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "60 times a minute")
	}
	counted := store.writes
	require.Equal(t, http.StatusOK, f.do(t, "PATCH", f.path("/cowork/pages/"+liveID), patch, f.member).Code)
	assert.Equal(t, counted, store.writes)
}

// TestCoworkLive_TheStreamTellsOfMarksAndOfPagesTheReaderMayRead holds
// the two events beside an update: a mark carries whose, which blocks
// and until when, and never what is in them, and a page under the one
// streamed is named only to who may read it.
func TestCoworkLive_TheStreamTellsOfMarksAndOfPagesTheReaderMayRead(t *testing.T) {
	const secret, open = "00000000-0000-4000-8000-00000000beef", "00000000-0000-4000-8000-00000000cafe"
	f, stub, feed := newLiveFixture(t)
	f.probe = readsAllBut(f, secret)
	until := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	stub.writing = []document.WritingMark{{By: "b1", Blocks: []string{"1:2"}, Until: until}}
	srv := httptest.NewServer(f.handler)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+versioned(f.path("/cowork/nodes/"+liveID+"/live/stream")), nil)
	require.NoError(t, err)
	req.AddCookie(f.member)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	feed.events <- document.LiveEvent{Page: &document.PageChange{ID: secret, Version: 3}}
	feed.events <- document.LiveEvent{Page: &document.PageChange{ID: open, Version: 4}}
	feed.events <- document.LiveEvent{Writing: &document.WritingMark{By: "b2", Blocks: []string{"first"}, Until: until}}
	lines := bufio.NewScanner(res.Body)
	var got []string
	for len(got) < 6 && lines.Scan() {
		if line := lines.Text(); line != "" && !strings.HasPrefix(line, ":") {
			got = append(got, line)
		}
	}
	assert.Equal(t, []string{
		"event: writing", `data: {"by":"b1","blocks":["1:2"],"until":"2026-12-22T01:02:03Z"}`,
		"event: page", `data: {"page":"` + open + `","version":4}`,
		"event: writing", `data: {"by":"b2","blocks":["first"],"until":"2026-12-22T01:02:03Z"}`,
	}, got)
}

func TestListMyOrgMail_HoldsWhatOthersChangesTellAndOnlyOfPagesStillRead(t *testing.T) {
	const secret, open = "00000000-0000-4000-8000-00000000beef", "00000000-0000-4000-8000-00000000cafe"
	f, store, bot, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	acme := orgGRNOf(f.slug)
	f.probe = readsAllBut(f, secret)
	at := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	store.notices = []document.Notice{
		{ID: "n2", Page: secret, Title: "Hidden budget", Org: acme, OrgName: "acme", By: bot.Grn, ByName: "Loa", Kind: document.NoticeReview, At: at.Add(time.Hour)},
		{ID: "n1", Page: open, Title: "Plan", Org: acme, OrgName: "acme", By: bot.Grn, ByName: "Loa", Kind: document.NoticeMentioned, At: at},
	}
	rec := f.do(t, "GET", "/me/org-mail", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "Hidden budget")
	list := decodeBody[apigen.OrgMailList](t, rec).Mail
	require.Len(t, list, 1)
	assert.Equal(t, apigen.OrgMail{
		Id: "n1", Org: acme.String(), OrgName: "acme", Sender: bot.Grn, SenderName: "Loa",
		Subject: "You are mentioned in Plan", Body: "Loa mentioned you in [Plan](node:" + open + ").", SentAt: at,
	}, list[0])
}
