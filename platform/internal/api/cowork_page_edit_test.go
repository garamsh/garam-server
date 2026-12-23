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

func TestEditCoworkPage_AnswersAppliedOrRetryAndWakesNoBot(t *testing.T) {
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
	assert.Empty(t, f.store.mail, "a mention wakes no bot (garam ADR-0377)")
	assert.Zero(t, store.writes, "the store counts a bot's edits as it writes them")

	until := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	store.answer = document.EditAnswer{Reason: document.RetryWriting, RetryAt: until, Blocks: []string{"1:2"}}
	rec = f.bearerDo(t, "POST", path, body, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"outcome":"retry","reason":"writing","retryAt":"2026-12-22T01:02:03Z","blocks":["1:2"]}`, rec.Body.String())

	store.answer = document.EditAnswer{Reason: document.RetryFull, RetryAt: until}
	rec = f.bearerDo(t, "POST", path, body, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"outcome":"retry","retryAt":"2026-12-22T01:02:03Z"}`, rec.Body.String())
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

type pageCall struct{ method, path, body, action string }

// historyCalls are the operations on a page's blocks and its past.
func historyCalls(who string) []pageCall {
	return []pageCall{
		{"GET", "/blocks", "", org.ActionDocumentRead},
		{"POST", "/edits", editBody, org.ActionDocumentWrite},
		{"POST", "/revert", `{"version":1}`, org.ActionDocumentWrite},
		{"POST", "/take-back", `{"principal":"` + who + `","since":1}`, org.ActionDocumentWrite},
		{"PUT", "/versions/1/name", `{"name":"v"}`, org.ActionDocumentWrite},
	}
}

// TestCoworkPageHistory_ADelegatedBotHoldsNoMoreThanItsOwner holds that
// each operation a bot makes by its delegated token is asked with its
// owner as the subject and the bot as the actor, and is refused where
// the owner may not, and that the token reads no inbox.
func TestCoworkPageHistory_ADelegatedBotHoldsNoMoreThanItsOwner(t *testing.T) {
	d := newDelegatedRead(t, deskSession{})
	store := newBotCowork()
	store.versions = []document.NodeVersion{{Version: 1, Kind: "edit"}}
	store.answer = document.EditAnswer{Version: 2}
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	d.f.server.WithCowork(store).WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	owner := userGRNOf("member-sub")
	both := func(q policydecision.Question) bool {
		*d.asked = append(*d.asked, q)
		return d.f.allowed[permission{q.Subject, q.Action}] && d.f.allowed[permission{q.Actor, q.Action}]
	}
	d.f.probe, d.f.grants = both, both
	for _, action := range []string{org.ActionDocumentRead, org.ActionDocumentWrite} {
		d.f.allowed[permission{d.bot, action}] = true
	}
	send := func(c pageCall) int {
		return d.send(t, c.method, d.f.path("/cowork/pages/"+liveID+c.path), c.body, d.issueFor(t, d.bot, c.action), d.proving).Code
	}
	for _, c := range historyCalls(owner.String()) {
		d.f.allowed[permission{owner, c.action}] = false
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, send(c), c.path)
	}
	assert.Empty(t, store.edited)
	assert.Empty(t, store.grants)

	for _, c := range historyCalls(owner.String()) {
		d.f.allowed[permission{owner, c.action}] = true
		assert.Equal(t, http.StatusOK, send(c), "control: "+c.path)
	}
	require.NotEmpty(t, *d.asked)
	for _, q := range *d.asked {
		assert.Equal(t, owner, q.Subject, q.Action)
		assert.Equal(t, d.bot, q.Actor, q.Action)
	}

	rec := d.send(t, "GET", "/me/cowork/notices", "", d.issueFor(t, d.bot, org.ActionDocumentRead), d.proving)
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, rec.Code, rec.Body.String())
}

// TestCoworkPages_ADelegatedBotsListAndRoleAreItsOwnersToo holds that
// the pages a list shows, and the role it says of them, are asked with
// the owner and the bot, as the page's own read is.
func TestCoworkPages_ADelegatedBotsListAndRoleAreItsOwnersToo(t *testing.T) {
	const secret = "00000000-0000-4000-8000-00000000beef"
	d := newDelegatedRead(t, deskSession{})
	store := newBotCowork()
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	store.trash = []document.Node{{ID: liveID, Title: "Plan"}, {ID: secret, Title: "Hidden budget"}}
	d.f.server.WithCowork(store)
	owner := userGRNOf("member-sub")
	d.f.probe = func(q policydecision.Question) bool {
		*d.asked = append(*d.asked, q)
		// The bot alone may do anything; its owner reads one page.
		return q.Actor == d.bot && q.Subject == owner && q.Resource.Identifier == liveID && q.Action == org.ActionDocumentRead
	}
	rec := d.send(t, "GET", d.f.path("/cowork/pages?trashed=true"), "", d.issue(t), d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	pages := decodeBody[apigen.CoworkPageList](t, rec).Pages
	require.Len(t, pages, 1, "a page the owner does not read is not listed")
	assert.Equal(t, liveID, pages[0].Id)
	assert.Equal(t, apigen.CoworkShareRole("view"), pages[0].Access.Role, "nor is a role the owner does not hold")
	for _, q := range *d.asked {
		assert.Equal(t, owner, q.Subject)
		assert.Equal(t, d.bot, q.Actor)
	}
}

// TestCoworkPageVersions_ACauseNamesAPageOnlyToWhoReadsIt holds that
// the item a change was for is left out for a caller who may not read
// it, by each route that answers a version.
func TestCoworkPageVersions_ACauseNamesAPageOnlyToWhoReadsIt(t *testing.T) {
	const secret, open = "00000000-0000-4000-8000-00000000beef", "00000000-0000-4000-8000-00000000cafe"
	f, store, bot, _ := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	base := f.path("/cowork/pages/" + liveID + "/versions")
	for _, c := range []pageCall{{"GET", "", "", ""}, {"GET", "/1", "", ""}, {"PUT", "/1/name", `{"name":"v"}`, ""}} {
		store.versions = []document.NodeVersion{{Version: 1, Kind: "edit", Causes: []document.Change{
			{By: bot.Grn, Why: document.Cause{Kind: document.CauseItem, Page: secret, Note: "first"}},
			{By: bot.Grn, Why: document.Cause{Kind: document.CauseItem, Page: open}},
		}}}
		f.probe = readsAllBut(f, secret)
		rec := f.do(t, c.method, base+c.path, c.body, f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), secret, c.path)
		assert.Contains(t, rec.Body.String(), open, c.path)
		assert.Contains(t, rec.Body.String(), "first", "the change is still told")
	}
}

// TestCoworkPageHistory_ARevertIsMadeWithThePagesTheCallerMayWrite
// holds that every page a revert or a take-back may change is asked
// about, and asked about again where who may change them changed before
// it was made.
func TestCoworkPageHistory_ARevertIsMadeWithThePagesTheCallerMayWrite(t *testing.T) {
	const secret, open = "00000000-0000-4000-8000-00000000beef", "00000000-0000-4000-8000-00000000cafe"
	f, store, _, _ := newBotCoworkFixture(t)
	store.nodes[liveID] = document.Node{ID: liveID, Title: "Plan", Kind: document.NodePage, Version: 1}
	store.under = []string{secret, open}
	f.probe = readsAllBut(f, secret)
	base := f.path("/cowork/pages/" + liveID)
	for _, c := range historyCalls(userGRNOf("member-sub").String())[2:4] {
		store.grants, store.moved = nil, 1
		rec := f.do(t, c.method, base+c.path, c.body, f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		pages := map[string]bool{liveID: true, open: true}
		assert.Equal(t, []document.Grant{{Pages: pages, Stamp: "1"}, {Pages: pages, Stamp: "0"}}, store.grants, c.path)

		store.moved = 100
		rec = f.do(t, c.method, base+c.path, c.body, f.member)
		assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	}
}

// TestCoworkPageHistory_ABotsMemoryIsTakenBackByItAndByItsOwner holds
// garam's ADR-0363 decision 10: the operations reach a page of a bot's
// memory, inside its home, for the bot and for its owner, and for anyone
// else the page is not there, one who may watch the bot too (ADR-0393
// decision 10).
func TestCoworkPageHistory_ABotsMemoryIsTakenBackByItAndByItsOwner(t *testing.T) {
	f, store, bot, token := newBotCoworkFixture(t)
	other, otherToken := f.activeBot(t)
	for _, who := range []string{other.Grn, userGRNOf("admin-sub").String(), userGRNOf("reader-sub").String()} {
		for _, action := range []string{org.ActionDocumentRead, org.ActionDocumentWrite, org.ActionBotWatch} {
			f.allowed[permission{mustGRN(t, who), action}] = true
		}
	}
	body := "for [@Other](person:" + other.Grn + ")"
	page, err := store.Remember(t.Context(), orgGRNOf(f.slug), mustGRN(t, bot.Grn), document.NodeDraft{Title: "Mine", Body: &body})
	require.NoError(t, err)
	store.versions = []document.NodeVersion{{Version: 1, Kind: "edit"}}
	store.answer = document.EditAnswer{Version: 2}
	f.probe = readsAllBut(f, "")
	base := f.path("/cowork/pages/" + page.ID)
	home := "home of " + mustGRN(t, bot.Grn).Identifier
	calls := append(historyCalls(bot.Grn), pageCall{"GET", "/versions", "", ""}, pageCall{"GET", "/versions/1", "", ""})

	for i, c := range calls {
		assert.Equal(t, http.StatusNotFound, f.do(t, c.method, base+c.path, c.body, f.reader).Code, "another member: "+c.path)
		assert.Equal(t, http.StatusNotFound, f.do(t, c.method, base+c.path, c.body, f.admin).Code, "an administrator: "+c.path)
		if i < 5 {
			assert.Equal(t, http.StatusNotFound, f.bearerDo(t, c.method, base+c.path, c.body, otherToken).Code, "another bot: "+c.path)
		}
	}
	for _, who := range []*http.Cookie{f.reader, f.admin} {
		assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/cowork/nodes/"+page.ID+"/file"), "", who).Code, "its file")
	}
	assert.Empty(t, store.reaches, "nothing was reached")

	for i, c := range calls {
		rec := f.do(t, c.method, base+c.path, c.body, f.member)
		assert.Equal(t, http.StatusOK, rec.Code, "its owner: "+c.path+rec.Body.String())
		if i < 5 {
			rec = f.bearerDo(t, c.method, base+c.path, c.body, token)
			assert.Equal(t, http.StatusOK, rec.Code, "the bot: "+c.path+rec.Body.String())
		}
	}
	require.NotEmpty(t, store.reaches)
	for _, reach := range store.reaches {
		assert.Equal(t, home, reach)
	}
	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentWrite}] = false
	assert.Equal(t, http.StatusNotFound, f.do(t, "POST", base+"/revert", `{"version":1}`, f.member).Code,
		"owning the bot is not writing the page")
	assert.Empty(t, f.store.mail, "what a memory says wakes nobody")
}

// TestCoworkPages_APageWithdrawnWhileItIsReadIsNotAnswered holds that a
// page whose read is withdrawn between the question that found it and
// the one that asks its role is left out of a list and is not there on
// its own, and is never answered with a role the API does not name.
func TestCoworkPages_APageWithdrawnWhileItIsReadIsNotAnswered(t *testing.T) {
	const kept, withdrawn = "00000000-0000-4000-8000-00000000cafe", "00000000-0000-4000-8000-00000000beef"
	f, store, _, _ := newBotCoworkFixture(t)
	for _, id := range []string{kept, withdrawn} {
		n := document.Node{ID: id, Title: "Plan", Kind: document.NodePage, Version: 1}
		store.nodes[id] = n
		store.trash = append(store.trash, n)
	}
	reads := map[string]int{}
	f.probe = func(q policydecision.Question) bool {
		if q.Resource.Identifier == withdrawn && q.Action == org.ActionDocumentRead {
			reads[withdrawn]++
			return reads[withdrawn] == 1
		}
		return q.Action == org.ActionDocumentRead
	}

	rec := f.do(t, "GET", f.path("/cowork/pages?trashed=true"), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	pages := decodeBody[apigen.CoworkPageList](t, rec).Pages
	require.Len(t, pages, 1)
	assert.Equal(t, kept, pages[0].Id)
	assert.Equal(t, apigen.CoworkShareView, pages[0].Access.Role)
	require.Equal(t, 2, reads[withdrawn], "listed, then asked its role")

	assert.Equal(t, http.StatusOK, f.do(t, "GET", f.path("/cowork/pages/"+kept), "", f.member).Code)
	assert.Equal(t, http.StatusNotFound, f.do(t, "GET", f.path("/cowork/pages/"+withdrawn), "", f.member).Code)
}
