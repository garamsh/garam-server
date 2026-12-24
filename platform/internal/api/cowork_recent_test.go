package api_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/garamsh/garam/lib/cowork"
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
	latest []document.Node
}

func (s recentCowork) Recent(_ context.Context, _ grn.GRN, after document.Cursor, limit int) ([]document.Node, error) {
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

func (s recentCowork) ParentSheets(_ context.Context, _ grn.GRN, ids []string) (map[string]*cowork.Sheet, error) {
	out := map[string]*cowork.Sheet{}
	for _, id := range ids {
		out[id] = s.nodes[id].Sheet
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
	f.server.WithCowork(recentCowork{botCowork: store, latest: pages})
	asked, hidden := &[]policydecision.Question{}, map[string]bool{}
	f.probe = func(q policydecision.Question) bool {
		*asked = append(*asked, q)
		return !hidden[q.Resource.Identifier]
	}
	return f, asked, hidden
}

func recentList(t *testing.T, f *registrationFixture, query string) []apigen.CoworkPage {
	t.Helper()
	rec := f.do(t, "GET", f.path("/cowork/pages?recent=true"+query), "", f.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	list := decodeBody[apigen.CoworkPageList](t, rec)
	assert.Nil(t, list.NextPageToken)
	return list.Pages
}

func TestCoworkRecent_AnswersNoPageNorTitleTheCallerMayNotRead(t *testing.T) {
	shown, secret := pageID(1), pageID(2)
	drawer := cowork.NewDrawer()
	f, _, hidden := recentFixture(t,
		document.Node{ID: pageID(3), Title: "Under shown", Parent: shown},
		document.Node{ID: pageID(4), Title: "Under secret", Parent: secret},
		document.Node{ID: pageID(5), Title: "A drawer", Sheet: &drawer},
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

	assert.Empty(t, recentList(t, f, "&pageSize=10"))
	reads := 0
	for _, q := range *asked {
		if q.Action == org.ActionDocumentRead {
			reads++
		}
	}
	// Three batches of ten, and the right to read the organization's.
	assert.LessOrEqual(t, reads, 31)
}

func TestCoworkRecent_ListsADrawersFilesAndNoAttachment(t *testing.T) {
	shelf, plain := pageID(3), pageID(4)
	drawer := cowork.NewDrawer()
	f, _, _ := recentFixture(t,
		document.Node{ID: pageID(1), Title: "prices.xlsx", Kind: document.NodeFile, Parent: shelf},
		document.Node{ID: pageID(2), Title: "scan.pdf", Kind: document.NodeFile, Parent: plain},
		document.Node{ID: shelf, Title: "Budget", Sheet: &drawer},
		document.Node{ID: plain, Title: "Notes"},
	)

	var titles []string
	for _, p := range recentList(t, f, "") {
		titles = append(titles, p.Title)
	}
	assert.Equal(t, []string{"prices.xlsx", "Notes"}, titles)
}

func TestCoworkRecent_TakesNoParent(t *testing.T) {
	f, _, _ := recentFixture(t)
	rec := f.do(t, "GET", f.path("/cowork/pages?recent=true&parent="+pageID(1)), "", f.member)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
