package document_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func TestApplySheet_TheDrawerMarkIsKeptUnlessTheSheetSaysOtherwise(t *testing.T) {
	marked := cowork.NewFolder()
	cur := document.Node{Kind: document.NodePage, Version: 1, Sheet: &marked, Parent: "under"}

	kept, err := document.ApplySheet(cur, nil, "ada", cowork.NewSheet(), 1)
	require.NoError(t, err)
	assert.True(t, kept.Sheet.Marked(), "a sheet that says nothing of the mark, on a page moved under another")

	off := false
	sheet := cowork.NewSheet()
	sheet.Drawer = &off
	unmarked, err := document.ApplySheet(cur, nil, "ada", sheet, 1)
	require.NoError(t, err)
	assert.Nil(t, unmarked.Sheet.Drawer)

	on := true
	sheet.Drawer = &on
	plain := cowork.NewSheet()
	under := document.Node{Kind: document.NodePage, Version: 1, Sheet: &plain, Parent: "under"}
	for what, in := range map[string]*document.Node{
		"under a page":   {Kind: document.NodePage},
		"under a folder": {Kind: document.NodePage, Sheet: &marked},
	} {
		set, err := document.ApplySheet(under, in, "ada", sheet, 1)
		require.NoError(t, err, what)
		assert.True(t, set.Sheet.Marked(), what)
	}
	for what, in := range map[string]*document.Node{
		"under a file":   {Kind: document.NodeFile},
		"under skills":   {Kind: document.NodePage, Reserved: document.ReservedSkills},
		"under a memory": {Kind: document.NodePage, Reserved: document.ReservedMemory},
	} {
		_, err := document.ApplySheet(under, in, "ada", sheet, 1)
		assert.ErrorIs(t, err, cowork.ErrFolder, what)
	}
	for what, page := range map[string]document.Node{
		"a file":     {Kind: document.NodeFile, Version: 1},
		"the memory": {Kind: document.NodePage, Version: 1, Reserved: document.ReservedMemory},
	} {
		_, err := document.ApplySheet(page, nil, "ada", sheet, 1)
		assert.ErrorIs(t, err, cowork.ErrFolder, what)
	}
}

// TestQueryView_SortsByWhenAPageChangedAndWhatItIs holds that a view
// sorts by .changed, .size and .type, a file by its file's size and
// media type and any other page by its own size and kind.
func TestQueryView_SortsByWhenAPageChangedAndWhatItIs(t *testing.T) {
	sheet := cowork.NewSheet()
	parent := document.Node{Kind: document.NodePage, Sheet: &sheet}
	day := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	children := []document.Node{
		{ID: "page", Kind: document.NodePage, Position: "a", ChangedAt: day(2), Size: 20},
		{ID: "pdf", Kind: document.NodeFile, Position: "c", ChangedAt: day(3), Size: 1,
			File: &document.FileInfo{MediaType: "application/pdf", Bytes: 30}},
		{ID: "image", Kind: document.NodeFile, Position: "b", ChangedAt: day(1), Size: 40,
			File: &document.FileInfo{MediaType: "image/png", Bytes: 10}},
	}
	for by, want := range map[string][]string{
		".changed": {"image", "page", "pdf"},
		".size":    {"image", "page", "pdf"},
		".type":    {"pdf", "image", "page"},
	} {
		sort := []cowork.SortKey{{Property: cowork.PropertyID(by), Direction: cowork.Ascending}}
		answer, err := document.QueryView(parent, "table", children, document.ViewRead{Sort: &sort})
		require.NoError(t, err, by)
		got := make([]string, 0, len(answer.Rows))
		for _, n := range answer.Rows {
			got = append(got, n.ID)
		}
		assert.Equal(t, want, got, by)
	}
}
