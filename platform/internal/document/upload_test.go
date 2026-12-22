package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func TestUploadDraft_NamesOnePlace(t *testing.T) {
	for name, c := range map[string]struct {
		d    document.UploadDraft
		want error
	}{
		"a new page at the top": {document.UploadDraft{Name: "a"}, nil},
		"one under a page":      {document.UploadDraft{Name: "a", Size: 1, Parent: "p"}, nil},
		"over a version":        {document.UploadDraft{Name: "a", Page: "p", Version: 1}, nil},
		"no name":               {document.UploadDraft{Name: " "}, cowork.ErrTitle},
		"a size below 0":        {document.UploadDraft{Name: "a", Size: -1}, document.ErrUploadSize},
		"both places":           {document.UploadDraft{Name: "a", Page: "p", Version: 1, Parent: "q"}, document.ErrUploadTarget},
		"a page of no version":  {document.UploadDraft{Name: "a", Page: "p"}, document.ErrVersion},
		"a version of no page":  {document.UploadDraft{Name: "a", Version: 1}, document.ErrUploadTarget},
	} {
		_, err := c.d.Check()
		if c.want == nil {
			assert.NoError(t, err, name)
			continue
		}
		assert.ErrorIs(t, err, c.want, name)
	}
	d, err := document.UploadDraft{Name: "  a.txt "}.Check()
	require.NoError(t, err)
	assert.Equal(t, "a.txt", d.Name)
}

func TestFileTitle_IsTheNewNameOnlyWhereItWasTheOld(t *testing.T) {
	page := func(title, name string) document.Node {
		return document.Node{Title: title, File: &document.FileInfo{Name: name}}
	}
	assert.Equal(t, "b.txt", document.FileTitle(page("a.txt", "a.txt"), "b.txt"))
	assert.Equal(t, "Minutes", document.FileTitle(page("Minutes", "a.txt"), "b.txt"))
	assert.Equal(t, "a.txt", document.FileTitle(page("a.txt", ""), "b.txt"), "a file without a name leaves the title")
	assert.Equal(t, "a.txt", document.FileTitle(document.Node{Title: "a.txt"}, "b.txt"), "and so does a page without a file")
	assert.Equal(t, "a.txt", document.FileTitle(page("a.txt", "a.txt"), ""))
}

func TestFilesUsage_LeavesNoLessThanNothing(t *testing.T) {
	assert.EqualValues(t, 4, document.FilesUsage{Limit: 10, Used: 1, Reserved: 2, Returning: 3}.Left())
	assert.Zero(t, document.FilesUsage{Limit: 10, Used: 11}.Left(), "a limit that was lowered")
}
