package api_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

const (
	noticeSecret = "00000000-0000-4000-8000-00000000beef"
	noticeOpen   = "00000000-0000-4000-8000-00000000cafe"
	noticeShare  = "00000000-0000-4000-8000-00000000fade"
	noticeSaid   = "00000000-0000-4000-8000-00000000face"
	noticeThread = "00000000-0000-4000-8000-00000000babe"
)

var noticeAt = time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)

func tellAll(f *registrationFixture, store *botCowork, by string) grn.GRN {
	acme := orgGRNOf(f.slug)
	store.notices = []document.Notice{
		{ID: "n4", Page: noticeSecret, Title: "Hidden budget", Org: acme, OrgName: "acme", By: by, ByName: "Loa", Kind: document.NoticeReview, At: noticeAt.Add(3 * time.Hour)},
		{ID: "n3", Page: noticeOpen, Title: "Plan", Org: acme, OrgName: "acme", By: by, ByName: "Loa", Kind: document.NoticeMentioned, At: noticeAt.Add(2 * time.Hour)},
		{ID: "n2", Share: noticeShare, Comment: noticeSaid, Thread: noticeThread, Title: "Mine", By: userGRNOf("reader-sub").String(), ByName: "Reader", Kind: document.NoticeReplied, At: noticeAt.Add(time.Hour)},
		{ID: "n1", Page: noticeOpen, Title: "Plan", Org: acme, OrgName: "acme", By: by, ByName: "Loa", Kind: document.NoticeDone, At: noticeAt, Read: true},
	}
	return acme
}

// TestListMyCoworkNotices_AnswersOnlyThePagesStillReadAndCountsThem
// holds the notices' reach: one of a page the caller may not read is
// neither listed nor counted, one of a copy the store answered for is,
// and the count is of the whole list whatever page is asked for.
func TestListMyCoworkNotices_AnswersOnlyThePagesStillReadAndCountsThem(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	tellAll(f, store, bot.Grn)
	f.probe = readsAllBut(f, noticeSecret)
	list := func(query string) apigen.CoworkNoticeList {
		rec := f.do(t, "GET", "/me/cowork/notices"+query, "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "Hidden budget")
		return decodeBody[apigen.CoworkNoticeList](t, rec)
	}
	all := list("")
	require.Len(t, all.Notices, 3)
	assert.Nil(t, all.NextPageToken)
	assert.Equal(t, 2, all.Unread)
	page, slug, name, share, said, thread := noticeOpen, f.slug, "acme", noticeShare, noticeSaid, noticeThread
	assert.Equal(t, apigen.CoworkNotice{
		Id: "n3", Page: &page, Org: &slug, OrgName: &name, Title: "Plan", Kind: "mentioned",
		By: apigen.CoworkTaskPerson{Id: bot.Grn, Name: "Loa", Bot: true}, At: noticeAt.Add(2 * time.Hour),
	}, all.Notices[0])
	assert.Equal(t, apigen.CoworkNotice{
		Id: "n2", Share: &share, Comment: &said, Thread: &thread, Title: "Mine", Kind: "replied",
		By: apigen.CoworkTaskPerson{Id: userGRNOf("reader-sub").String(), Name: "Reader"}, At: noticeAt.Add(time.Hour),
	}, all.Notices[1])
	assert.True(t, all.Notices[2].Read)

	first := list("?pageSize=1")
	require.Len(t, first.Notices, 1)
	require.NotNil(t, first.NextPageToken)
	assert.Equal(t, 2, first.Unread, "the count is of the whole list")
	next := list("?pageSize=5&pageToken=" + *first.NextPageToken)
	require.Len(t, next.Notices, 2)
	assert.Equal(t, "n2", next.Notices[0].Id)

	rec := f.do(t, "GET", "/me/org-mail", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.OrgMailList](t, rec).Mail, "the mail holds no page's notice")

	store.notices = nil
	rec = f.do(t, "GET", "/me/cowork/notices", "", f.member)
	assert.JSONEq(t, `{"notices":[],"unread":0,"outsideOrgs":"read","orgs":[{"org":"`+f.slug+`","name":"acme","state":"read"}]}`, rec.Body.String())
}

// TestListMyCoworkNotices_AsksAboutEachPageOnce holds what a read of
// the notices costs: the page listed and the unread count are of the
// same notices, and who may read their pages is asked once for both.
func TestListMyCoworkNotices_AsksAboutEachPageOnce(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	tellAll(f, store, bot.Grn)
	reads := readsAllBut(f, noticeSecret)
	asked := map[string]int{}
	f.probe = func(q policydecision.Question) bool {
		if q.Action == org.ActionDocumentRead {
			asked[q.Resource.Identifier]++
		}
		return reads(q)
	}

	rec := f.do(t, "GET", "/me/cowork/notices", "", f.member)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, map[string]int{noticeSecret: 1, noticeOpen: 1}, asked)
}

// tellMany tells of n notices, the newest first, of a page the caller
// may not read where hidden says so of its position.
func tellMany(f *registrationFixture, store *botCowork, n int, hidden func(int) bool) []string {
	acme := orgGRNOf(f.slug)
	var readable []string
	store.notices = nil
	for i := range n {
		id, page := fmt.Sprintf("n%04d", i), noticeOpen
		if hidden(i) {
			page = noticeSecret
		} else {
			readable = append(readable, id)
		}
		store.notices = append(store.notices, document.Notice{
			ID: id, Page: page, Org: acme, OrgName: "acme", ByName: "Loa",
			Kind: document.NoticeMentioned, At: noticeAt.Add(-time.Duration(i) * time.Second),
		})
	}
	return readable
}

// TestListMyCoworkNotices_PagesToTheEndPastThoseLeftOut holds that a
// read that goes on past a batch misses no notice and repeats none.
func TestListMyCoworkNotices_PagesToTheEndPastThoseLeftOut(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	readable := tellMany(f, store, 700, func(i int) bool { return i%3 == 0 })
	f.probe = readsAllBut(f, noticeSecret)

	var listed []string
	query := "?org=" + f.slug
	for range len(readable) {
		rec := f.do(t, "GET", "/me/cowork/notices"+query, "", f.member)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		page := decodeBody[apigen.CoworkNoticeList](t, rec)
		for _, n := range page.Notices {
			listed = append(listed, n.Id)
		}
		if page.NextPageToken == nil {
			break
		}
		query = "?org=" + f.slug + "&pageToken=" + *page.NextPageToken
	}

	assert.Equal(t, readable, listed)
}

// TestListMyCoworkNotices_GrowsItsBatchesWhereMostAreLeftOut holds what
// getting past many notices costs: each read asks for twice as many as
// the one before, up to a bound.
func TestListMyCoworkNotices_GrowsItsBatchesWhereMostAreLeftOut(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	readable := tellMany(f, store, 1800, func(i int) bool { return i < 1799 })
	f.probe = readsAllBut(f, noticeSecret)

	rec := f.do(t, "GET", "/me/cowork/notices?org="+f.slug, "", f.member)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.CoworkNoticeList](t, rec)
	require.Len(t, list.Notices, 1)
	assert.Equal(t, readable[0], list.Notices[0].Id)
	// The page and the count first, then the reads that go on.
	assert.Equal(t, []int{101, 200, 101, 202, 404, 500, 500}, store.noticeMaxes)
}

// TestListMyCoworkNotices_CopiesThatFailLeaveTheOrganizationsNotices
// holds that the copies, which are of no organization, cost the list
// only themselves.
func TestListMyCoworkNotices_CopiesThatFailLeaveTheOrganizationsNotices(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	tellAll(f, store, bot.Grn)
	f.probe = readsAllBut(f, noticeSecret)
	store.copiesErr = errors.New("down")

	rec := f.do(t, "GET", "/me/cowork/notices", "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.CoworkNoticeList](t, rec)
	require.Len(t, got.Notices, 2)
	assert.Equal(t, "n3", got.Notices[0].Id)
	assert.Equal(t, "n1", got.Notices[1].Id)
	require.NotNil(t, got.OutsideOrgs)
	assert.Equal(t, apigen.OrgReadUnavailable, *got.OutsideOrgs)
}

// TestListMyCoworkNotices_DrawTheBotOfAnErrand holds ADR-0395 decision
// 19 of a notice.
func TestListMyCoworkNotices_DrawTheBotOfAnErrand(t *testing.T) {
	f, store, bot, _ := newBotCoworkFixture(t)
	f.server.WithOrgEvents(&memoryOrgEvents{orgs: &memoryOrgs{}})
	tellAll(f, store, bot.Grn)
	f.probe = nil
	store.notices[0].By, store.notices[0].ByName, store.notices[0].ByLook = "grn:root/iam/bot/scout", "Scout", scoutLook

	got := decodeBody[apigen.CoworkNoticeList](t, f.do(t, "GET", "/me/cowork/notices", "", f.member)).Notices
	require.Greater(t, len(got), 1)
	assert.Equal(t, "Scout", got[0].By.Name)
	assert.True(t, got[0].By.Bot)
	drawnAsScout(t, got[0].By.Look)
	assert.Nil(t, got[1].By.Look, "nobody else has one")
}

// TestReadMyCoworkNotices_TakesNamesOrAnEndAndNotBoth holds the two
// ways to mark notices read.
func TestReadMyCoworkNotices_TakesNamesOrAnEndAndNotBoth(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	for _, body := range []string{`{}`, `{"ids":[]}`, `{"ids":["n1"],"upTo":"n2"}`} {
		rec := f.do(t, "POST", "/me/cowork/notices/read", body, f.member)
		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
		assert.Contains(t, rec.Body.String(), "cowork.notices_read", body)
	}
	assert.Empty(t, store.read)
	for _, body := range []string{`{"ids":["n1"]}`, `{"upTo":"n2"}`} {
		rec := f.do(t, "POST", "/me/cowork/notices/read", body, f.member)
		assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	}
	assert.Equal(t, []document.NoticesRead{{IDs: []string{"n1"}}, {UpTo: "n2"}}, store.read)
	assert.Equal(t, []grn.GRN{userGRNOf("member-sub"), userGRNOf("member-sub")}, store.readBy)
}

// TestBotCoworkNotices_AreItsOwnAndItsOwnersToRead holds whose a bot's
// notices are: the bot and its owner list them, nobody else learns the
// bot has any, what its owner may not read is left out, and the bot
// alone marks them.
func TestBotCoworkNotices_AreItsOwnAndItsOwnersToRead(t *testing.T) {
	f, store, bot, token := newBotCoworkFixture(t)
	_, otherToken := f.activeBot(t)
	tellAll(f, store, userGRNOf("reader-sub").String())
	f.probe = readsAllBut(f, noticeSecret)
	path := f.botPath(bot, "/cowork/notices")

	for name, rec := range map[string]int{
		"another member": f.do(t, "GET", path, "", f.reader).Code,
		"an admin":       f.do(t, "GET", path, "", f.admin).Code,
	} {
		assert.Equal(t, http.StatusNotFound, rec, name)
	}
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, f.bearerDo(t, "GET", path, "", otherToken).Code)

	for name, body := range map[string]string{
		"the bot":   f.bearerDo(t, "GET", path+"?unread=true", "", token).Body.String(),
		"its owner": f.do(t, "GET", path+"?unread=true", "", f.member).Body.String(),
	} {
		assert.NotContains(t, body, "Hidden budget", name)
		assert.NotContains(t, body, `"n1"`, "%s asked for the unread", name)
		assert.Contains(t, body, `"n3"`, name)
	}

	rec := f.do(t, "POST", path+"/read", `{"ids":["n3"]}`, f.member)
	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}, rec.Code, "its owner marks none")
	assert.Empty(t, store.read)
	rec = f.bearerDo(t, "POST", path+"/read", `{"ids":["n3"]}`, token)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, []grn.GRN{mustGRN(t, bot.Grn)}, store.readBy)

	f.allowed[permission{userGRNOf("member-sub"), org.ActionDocumentRead}] = false
	f.probe = nil
	rec = f.do(t, "GET", path, "", f.member)
	assert.NotContains(t, rec.Body.String(), `"n3"`, "an owner who may read none is shown none")
}
