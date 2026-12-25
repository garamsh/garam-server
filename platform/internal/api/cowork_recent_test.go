package api_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// recentCowork answers the latest pages from a list held latest first,
// and the titles of the pages above them.
type recentCowork struct {
	*botCowork
	latest      []document.Node
	drawerReads *int
}

func (s recentCowork) Drawers(context.Context, grn.GRN) ([]string, error) {
	*s.drawerReads++
	return []string{}, nil
}

func (s recentCowork) Recent(_ context.Context, _ grn.GRN, _ []string, after document.Cursor, limit int) ([]document.Node, error) {
	from := 0
	for i, n := range s.latest {
		if n.ID == after.ID {
			from = i + 1
		}
	}
	return slices.Clone(s.latest[from:min(from+limit, len(s.latest))]), nil
}

func (s recentCowork) PageTitles(_ context.Context, _ grn.GRN, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = s.nodes[id].Title
	}
	return out, nil
}

func pageID(n int) string { return fmt.Sprintf("7a000000-0000-4000-8000-%012d", n) }

func recentFixture(t *testing.T, pages ...document.Node) (*registrationFixture, *[]policydecision.Question, map[string]bool) {
	t.Helper()
	f, store, _, _ := newBotCoworkFixture(t)
	for i := range pages {
		if pages[i].Kind == "" {
			pages[i].Kind = document.NodePage
		}
		pages[i].Version = 1
		pages[i].ChangedAt = time.Date(2026, 1, 1, 0, 0, len(pages)-i, 0, time.UTC)
		store.nodes[pages[i].ID] = pages[i]
	}
	f.server.WithCowork(recentCowork{botCowork: store, latest: pages, drawerReads: new(int)})
	asked, hidden := &[]policydecision.Question{}, map[string]bool{}
	f.probe = func(q policydecision.Question) bool {
		*asked = append(*asked, q)
		return !hidden[q.Resource.Identifier]
	}
	return f, asked, hidden
}

func recentList(t *testing.T, f *registrationFixture, query string) []apigen.CoworkPage {
	t.Helper()
	return recentAnswer(t, f, query).Pages
}

func recentAnswer(t *testing.T, f *registrationFixture, query string) apigen.CoworkPageList {
	t.Helper()
	rec := f.do(t, "GET", f.path("/cowork/pages?recent=true"+query), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.CoworkPageList](t, rec)
	assert.Nil(t, list.NextPageToken)
	require.NotNil(t, list.Partial)
	return list
}

func TestCoworkRecent_AnswersNoPageNorTitleTheCallerMayNotRead(t *testing.T) {
	shown, secret := pageID(1), pageID(2)
	f, _, hidden := recentFixture(t,
		document.Node{ID: pageID(3), Title: "Under shown", Parent: shown},
		document.Node{ID: pageID(4), Title: "Under secret", Parent: secret},
		document.Node{ID: shown, Title: "Shown"},
		document.Node{ID: secret, Title: "Secret"},
	)
	hidden[secret] = true

	pages := recentList(t, f, "")
	titles := make([]string, len(pages))
	for i, p := range pages {
		titles[i] = p.Title
	}
	require.Equal(t, []string{"Under shown", "Under secret", "Shown"}, titles)
	require.NotNil(t, pages[0].ParentTitle)
	assert.Equal(t, "Shown", *pages[0].ParentTitle)
	assert.Nil(t, pages[1].ParentTitle)

	// A read withdrawn is gone from the next answer.
	hidden[shown] = true
	pages = recentList(t, f, "")
	require.Len(t, pages, 2)
	assert.Nil(t, pages[0].ParentTitle)
}

func TestCoworkRecent_AsksOfABoundedNumberOfPages(t *testing.T) {
	var many []document.Node
	for i := range 200 {
		many = append(many, document.Node{ID: pageID(i + 1), Title: "Plan"})
	}
	f, asked, hidden := recentFixture(t, many...)
	for _, n := range many {
		hidden[n.ID] = true
	}

	list := recentAnswer(t, f, "&pageSize=10")
	assert.Empty(t, list.Pages)
	assert.True(t, *list.Partial)
	reads := 0
	for _, q := range *asked {
		if q.Action == org.ActionDocumentRead {
			reads++
		}
	}
	// Three batches of ten, and the right to read the organization's.
	assert.LessOrEqual(t, reads, 31)
}

func TestCoworkRecent_ReadsTheDrawersOnceForAllItsBatches(t *testing.T) {
	f, store, _, _ := newBotCoworkFixture(t)
	var many []document.Node
	for i := range 60 {
		n := document.Node{ID: pageID(i + 1), Kind: document.NodePage, Version: 1}
		store.nodes[n.ID] = n
		many = append(many, n)
	}
	reads := new(int)
	f.server.WithCowork(recentCowork{botCowork: store, latest: many, drawerReads: reads})
	f.probe = func(q policydecision.Question) bool { return q.Action != org.ActionDocumentRead }

	recentAnswer(t, f, "")

	assert.Equal(t, 1, *reads)
}

func TestCoworkRecent_SaysAListItStoppedShortIsNotAll(t *testing.T) {
	var pages []document.Node
	for i := range 61 {
		pages = append(pages, document.Node{ID: pageID(i + 1), Title: "Plan"})
	}
	f, _, hidden := recentFixture(t, pages...)
	for _, p := range pages[:60] {
		hidden[p.ID] = true
	}
	// Sixty pages the caller may not read stand before the one they may.
	list := recentAnswer(t, f, "")
	assert.Empty(t, list.Pages)
	assert.True(t, *list.Partial)

	// Three batches that pass the end reach it, and the list is all.
	list = recentAnswer(t, f, "&pageSize=25")
	assert.Len(t, list.Pages, 1)
	assert.False(t, *list.Partial)
}

func TestCoworkRecent_TakesNoParent(t *testing.T) {
	f, _, _ := recentFixture(t)
	rec := f.do(t, "GET", f.path("/cowork/pages?recent=true&parent="+pageID(1)), "", f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
