package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func TestApplySheet_TheDrawerMarkIsKeptUnlessTheSheetSaysOtherwise(t *testing.T) {
	marked := cowork.NewDrawer()
	cur := document.Node{Kind: document.NodePage, Version: 1, Sheet: &marked, Parent: "under"}

	kept, err := document.ApplySheet(cur, "ada", cowork.NewSheet(), 1)
	require.NoError(t, err)
	assert.True(t, kept.Sheet.Marked(), "a sheet that says nothing of the mark, on a page moved under another")

	off := false
	sheet := cowork.NewSheet()
	sheet.Drawer = &off
	unmarked, err := document.ApplySheet(cur, "ada", sheet, 1)
	require.NoError(t, err)
	assert.Nil(t, unmarked.Sheet.Drawer)

	on := true
	sheet.Drawer = &on
	plain := cowork.NewSheet()
	for what, page := range map[string]document.Node{
		"under another": {Kind: document.NodePage, Version: 1, Sheet: &plain, Parent: "under"},
		"a file":        {Kind: document.NodeFile, Version: 1},
		"the memory":    {Kind: document.NodePage, Version: 1, Reserved: document.ReservedMemory},
	} {
		_, err := document.ApplySheet(page, "ada", sheet, 1)
		assert.ErrorIs(t, err, cowork.ErrDrawer, what)
	}
}
