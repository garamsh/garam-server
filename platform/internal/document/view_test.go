package document_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

func viewParent() document.Node {
	sheet := cowork.NewSheet()
	sheet.Views = append(sheet.Views, cowork.View{
		ID: "mine", Name: "Mine", Layout: cowork.LayoutTable,
		Query: cowork.Query{
			Filter: []cowork.Condition{{Property: cowork.PropertyAssignee, Operator: cowork.OperatorIs, Value: json.RawMessage(`"me"`)}},
			Sort:   []cowork.SortKey{{Property: cowork.PropertyTitle, Direction: cowork.Descending}},
		},
	})
	return document.Node{ID: "parent", Sheet: &sheet}
}

func child(id, title, pos string, props map[string]any) document.Node {
	n := page(id, props)
	n.Title, n.Position, n.Parent = title, pos, "parent"
	return n
}

func TestQueryView_FiltersSortsAndPagesChildrenInMemory(t *testing.T) {
	kids := []document.Node{
		child("a", "Alpha", "a", map[string]any{"assignee": alice}),
		child("b", "Bravo", "b", map[string]any{"assignee": bob}),
		child("c", "Charlie", "c", map[string]any{"assignee": alice}),
	}
	got, err := document.QueryView(viewParent(), "mine", kids, document.ViewRead{Me: alice})
	require.NoError(t, err)
	assert.Equal(t, cowork.LayoutTable, got.Layout)
	require.Len(t, got.Rows, 2)
	assert.Equal(t, []string{"c", "a"}, []string{got.Rows[0].ID, got.Rows[1].ID}, "the view's filter and sort apply, `me` being the reader")
	assert.Empty(t, got.Next)

	_, err = document.QueryView(viewParent(), "none", kids, document.ViewRead{Me: alice})
	assert.ErrorIs(t, err, document.ErrUnknownView)

	// The request's own filter stands in for the view's.
	all := []cowork.Condition{}
	got, err = document.QueryView(viewParent(), "mine", kids, document.ViewRead{Me: alice, Filter: &all})
	require.NoError(t, err)
	assert.Len(t, got.Rows, 3)
}

func TestQueryView_ACursorReadsTheNextRowsWithoutRepeating(t *testing.T) {
	kids := make([]document.Node, 0, cowork.PageSize+30)
	for i := range cowork.PageSize + 30 {
		kids = append(kids, child(fmt.Sprintf("n%04d", i), fmt.Sprintf("T%04d", i), fmt.Sprintf("%04d", i), nil))
	}
	first, err := document.QueryView(viewParent(), "table", kids, document.ViewRead{Me: alice})
	require.NoError(t, err)
	require.Len(t, first.Rows, cowork.PageSize)
	require.NotEmpty(t, first.Next)
	rest, err := document.QueryView(viewParent(), "table", kids, document.ViewRead{Me: alice, After: first.Next})
	require.NoError(t, err)
	assert.Len(t, rest.Rows, 30)
	assert.Empty(t, rest.Next)
	assert.Equal(t, "n0200", rest.Rows[0].ID)
}

func TestQueryView_ABoardCountsEveryColumnAndACalendarNeedsItsSpan(t *testing.T) {
	kids := []document.Node{
		child("a", "A", "a", map[string]any{"status": "doing", "when": map[string]any{"start": "2026-12-15T10:00:00Z"}}),
		child("b", "B", "b", map[string]any{"status": "doing"}),
		child("c", "C", "c", map[string]any{"status": "done", "when": map[string]any{"start": "2027-03-01T10:00:00Z"}}),
		child("d", "D", "d", nil),
	}
	board, err := document.QueryView(viewParent(), "board", kids, document.ViewRead{Me: alice})
	require.NoError(t, err)
	counts := map[string]int{}
	for _, g := range board.Groups {
		counts[g.Key] = g.Count
	}
	assert.Equal(t, 2, counts["doing"])
	assert.Equal(t, 1, counts["done"])
	assert.Contains(t, counts, "planned", "a column with no rows is still present")
	assert.Contains(t, counts, "", "the pages holding none are a column of their own")

	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 30)
	cal, err := document.QueryView(viewParent(), "calendar", kids, document.ViewRead{Me: alice, From: &from, To: &to})
	require.NoError(t, err)
	require.Len(t, cal.Rows, 1)
	assert.Equal(t, "a", cal.Rows[0].ID)

	_, err = document.QueryView(viewParent(), "calendar", kids, document.ViewRead{Me: alice})
	assert.ErrorIs(t, err, document.ErrSpan, "a calendar requires from and to")
	far := from.AddDate(0, 0, document.MaxCalendarDays+1)
	_, err = document.QueryView(viewParent(), "calendar", kids, document.ViewRead{Me: alice, From: &from, To: &far})
	assert.ErrorIs(t, err, document.ErrSpan, "and at most 92 days")
}

func TestQueryView_ARefusedFilterIsTheLibrarys(t *testing.T) {
	bad := []cowork.Condition{{Property: "nope", Operator: cowork.OperatorIs, Value: json.RawMessage(`"x"`)}}
	_, err := document.QueryView(viewParent(), "table", nil, document.ViewRead{Me: alice, Filter: &bad})
	assert.Error(t, err)
}

func TestMatches_EveryWordInTheBodyOrTheStartOfATitleWord(t *testing.T) {
	n := document.Node{Title: "Recovery plan", Body: "restore the database from the nightly copy"}
	for q, want := range map[string]bool{
		"recov": true, "PLAN": true, "nightly copy": true, "recov nightly": true, "pla database": true,
		"overy": false, "missing": false, "": false,
	} {
		assert.Equal(t, want, document.Matches(n, q), q)
	}
}

type scanStore struct {
	document.NodeStore
	pages []document.Node
	reads int
}

func (s *scanStore) Scan(_ context.Context, _ grn.GRN, after document.Cursor, max int) ([]document.Node, error) {
	s.reads++
	i := 0
	if after.ID != "" {
		for i < len(s.pages) && s.pages[i].ID != after.ID {
			i++
		}
		i++
	}
	return s.pages[i:min(i+max, len(s.pages))], nil
}

func TestFind_OpensBatchesKeepsVisibleMatchesAndStopsAtMax(t *testing.T) {
	var pages []document.Node
	for i := range document.ScanBatch*2 + 10 {
		n := page(fmt.Sprintf("p%05d", i), nil)
		if i%2 == 0 {
			n.Body = "needle"
		}
		pages = append(pages, n)
	}
	store := &scanStore{pages: pages}
	keep := func(n document.Node) bool { return n.Body == "needle" }

	got, err := document.Find(context.Background(), store, grn.GRN{}, document.Everything, keep, document.SearchResults)
	require.NoError(t, err)
	assert.Len(t, got, document.SearchResults)
	assert.Equal(t, 1, store.reads, "it stops once it holds what was asked")

	store.reads = 0
	got, err = document.Find(context.Background(), store, grn.GRN{}, document.Everything, keep, 10000)
	require.NoError(t, err)
	assert.Len(t, got, len(pages)/2+len(pages)%2)
	assert.Equal(t, 3, store.reads)

	hidden := func(_ context.Context, in []document.Node) ([]document.Node, error) { return in[:0], nil }
	got, err = document.Find(context.Background(), store, grn.GRN{}, hidden, keep, 10)
	require.NoError(t, err)
	assert.Empty(t, got, "a page the caller may not read is not answered")
}
