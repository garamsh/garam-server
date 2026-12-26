package api_test

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// filesCowork answers the organization's files as the store orders
// them, the latest changed first and then by the greater ID.
type filesCowork struct {
	*botCowork
	files map[string]document.Node
}

func (s filesCowork) Files(_ context.Context, _ grn.GRN, after document.Cursor, limit int) ([]document.Node, error) {
	older := func(a, b document.Node) int {
		return cmp.Or(b.ChangedAt.Compare(a.ChangedAt), cmp.Compare(b.ID, a.ID))
	}
	var out []document.Node
	for _, n := range s.files {
		if after.ID == "" || older(document.Node{ID: after.ID, ChangedAt: after.At}, n) < 0 {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, older)
	return out[:min(len(out), limit)], nil
}

func (s filesCowork) PageTitles(_ context.Context, _ grn.GRN, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = s.nodes[id].Title
	}
	return out, nil
}

type filesFixture struct {
	f      *registrationFixture
	store  filesCowork
	asked  *int
	hidden map[string]bool
}

var filesStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// newFilesFixture holds count files, pageID(1) the latest changed.
func newFilesFixture(t *testing.T, count int) filesFixture {
	t.Helper()
	f, bot, _, _ := newBotCoworkFixture(t)
	x := filesFixture{f: f, store: filesCowork{botCowork: bot, files: map[string]document.Node{}}, asked: new(int), hidden: map[string]bool{}}
	for i := range count {
		x.put(document.Node{ID: pageID(i + 1), Title: "scan.pdf", ChangedAt: filesStart.Add(-time.Duration(i) * time.Microsecond)})
	}
	f.server.WithCowork(x.store)
	f.probe = func(q policydecision.Question) bool {
		if q.Action == org.ActionDocumentRead {
			*x.asked++
		}
		return !x.hidden[q.Resource.Identifier]
	}
	return x
}

func (x filesFixture) put(n document.Node) {
	n.Kind, n.Version = document.NodeFile, 1
	x.store.files[n.ID], x.store.nodes[n.ID] = n, n
}

func (x filesFixture) list(t *testing.T, query string) apigen.CoworkPageList {
	t.Helper()
	rec := x.f.do(t, "GET", x.f.path("/cowork/pages?files=true"+query), "", x.f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeBody[apigen.CoworkPageList](t, rec)
}

// all reads the list to its end, calling between after each answer.
func (x filesFixture) all(t *testing.T, between func()) []apigen.CoworkPage {
	t.Helper()
	var out []apigen.CoworkPage
	query := ""
	for range 100 {
		list := x.list(t, query)
		out = append(out, list.Pages...)
		if list.NextPageToken == nil {
			return out
		}
		query = "&pageToken=" + *list.NextPageToken
		between()
	}
	require.Fail(t, "the list did not end")
	return nil
}

func ids(pages []apigen.CoworkPage) []string {
	out := make([]string, len(pages))
	for i, p := range pages {
		out[i] = p.Id
	}
	return out
}

func TestCoworkFiles_ReadsOnPastTwoThousandFilesEachOnce(t *testing.T) {
	x := newFilesFixture(t, 2101)

	got := ids(x.all(t, func() {}))

	require.Len(t, got, 2101)
	for i, id := range got {
		require.Equal(t, pageID(i+1), id)
	}
}

func TestCoworkFiles_OfOneTimeAreNeitherSkippedNorRepeated(t *testing.T) {
	x := newFilesFixture(t, 0)
	for i := range 5 {
		x.put(document.Node{ID: pageID(i + 1), ChangedAt: filesStart})
	}

	first := x.list(t, "&pageSize=2")
	require.NotNil(t, first.NextPageToken)
	second := x.list(t, "&pageSize=2&pageToken="+*first.NextPageToken)
	require.NotNil(t, second.NextPageToken)
	third := x.list(t, "&pageSize=2&pageToken="+*second.NextPageToken)

	assert.Equal(t, []string{pageID(5), pageID(4), pageID(3), pageID(2), pageID(1)},
		slices.Concat(ids(first.Pages), ids(second.Pages), ids(third.Pages)))
	assert.Nil(t, third.NextPageToken)
}

func TestCoworkFiles_AnswersNoFileNorTitleTheCallerMayNotRead(t *testing.T) {
	x := newFilesFixture(t, 0)
	shown, secret := pageID(101), pageID(102)
	x.store.nodes[shown] = document.Node{ID: shown, Title: "Shown"}
	x.store.nodes[secret] = document.Node{ID: secret, Title: "Secret"}
	x.put(document.Node{ID: pageID(1), Title: "a.pdf", Parent: shown, ChangedAt: filesStart.Add(3 * time.Second)})
	x.put(document.Node{ID: pageID(2), Title: "b.pdf", Parent: secret, ChangedAt: filesStart.Add(2 * time.Second)})
	x.put(document.Node{ID: pageID(3), Title: "payroll.pdf", ChangedAt: filesStart.Add(time.Second)})
	x.hidden[secret], x.hidden[pageID(3)] = true, true

	list := x.list(t, "")

	require.Equal(t, []string{pageID(1), pageID(2)}, ids(list.Pages))
	require.NotNil(t, list.Pages[0].ParentTitle)
	assert.Equal(t, "Shown", *list.Pages[0].ParentTitle)
	assert.Nil(t, list.Pages[1].ParentTitle)
	assert.Nil(t, list.NextPageToken)
}

func TestCoworkFiles_FillsAPageWithTheFilesTheCallerMayRead(t *testing.T) {
	x := newFilesFixture(t, 30)
	for i := 0; i < 30; i += 2 {
		x.hidden[pageID(i+1)] = true
	}

	list := x.list(t, "&pageSize=10")

	require.Len(t, list.Pages, 10)
	assert.Equal(t, pageID(2), list.Pages[0].Id)
	assert.Equal(t, pageID(20), list.Pages[9].Id)
}

func TestCoworkFiles_AsksOfABoundedNumberAndReadsOnPastThoseItMayNot(t *testing.T) {
	x := newFilesFixture(t, 61)
	for i := range 60 {
		x.hidden[pageID(i+1)] = true
	}

	list := x.list(t, "&pageSize=10")

	assert.Empty(t, list.Pages)
	require.NotNil(t, list.NextPageToken)
	// Three batches of ten, and the right to read the organization's.
	assert.LessOrEqual(t, *x.asked, 31)
	assert.Equal(t, []string{pageID(61)}, ids(x.all(t, func() {})))
}

func TestCoworkFiles_EndsThoughFilesChangeWhileItIsRead(t *testing.T) {
	x := newFilesFixture(t, 450)
	changes := 0

	got := ids(x.all(t, func() {
		// The file just answered and one not yet reached both change.
		changes++
		for _, id := range []string{pageID(1), pageID(451 - changes)} {
			n := x.store.files[id]
			n.ChangedAt = filesStart.Add(time.Duration(changes) * time.Second)
			x.put(n)
		}
	}))

	seen := map[string]bool{}
	for _, id := range got {
		require.False(t, seen[id], "%s was answered twice", id)
		seen[id] = true
	}
	assert.Len(t, got, 450-changes)
}

func TestCoworkFiles_TakesNoOtherFilterNorAForgedToken(t *testing.T) {
	x := newFilesFixture(t, 1)
	for _, query := range []string{
		"&parent=" + pageID(1), "&trashed=true", "&recent=true", "&withoutFiles=true",
		"&pageSize=-1", "&pageToken=nonsense",
		"&pageToken=" + listfilter.At(filesStart, "not-an-id").Token(),
	} {
		rec := x.f.do(t, "GET", x.f.path("/cowork/pages?files=true"+query), "", x.f.member)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", query, rec.Body)
	}
}

func TestCoworkFiles_AreNoRunsOfAnErrandToRead(t *testing.T) {
	e := newErrandFixture(t)

	control := e.ask(t, "GET", e.f.path("/cowork/pages?parent="+e.page))
	rec := e.ask(t, "GET", e.f.path("/cowork/pages?files=true&parent="+e.page))

	assert.Equal(t, http.StatusOK, control.Code, control.Body.String())
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}
