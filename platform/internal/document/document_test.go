package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/platform/internal/document"
)

func ptr[T any](v T) *T { return &v }

const canvas = "garam-canvas 1\n# {\"id\":\"p1\",\"name\":\"Plan\"}\n" +
	"{\"id\":\"a\",\"type\":\"rectangle\",\"x\":1,\"y\":2,\"width\":3,\"height\":4}\n"

func TestDraftValid_TrimsTheTitleAndDefaultsTheAccess(t *testing.T) {
	d, err := document.Draft{Title: "  Notes ", Format: document.FormatMarkdown, Content: "hi"}.Valid()
	require.NoError(t, err)
	assert.Equal(t, "Notes", d.Title)
	assert.Equal(t, document.AccessEdit, d.Access)
}

func TestDraftValid_RefusesWhatTheHubRefuses(t *testing.T) {
	base := document.Draft{Title: "t", Format: document.FormatText, Content: "x"}
	tests := []struct {
		name string
		edit func(*document.Draft)
		want error
	}{
		{"no title", func(d *document.Draft) { d.Title = " " }, document.ErrTitle},
		{"long title", func(d *document.Draft) { d.Title = strings.Repeat("a", 201) }, document.ErrTitle},
		{"long description", func(d *document.Draft) { d.Description = strings.Repeat("a", 1001) }, document.ErrDescription},
		{"unknown format", func(d *document.Draft) { d.Format = "pdf" }, document.ErrFormat},
		{"control character", func(d *document.Draft) { d.Content = "a\x00b" }, document.ErrEncoding},
		{"too large", func(d *document.Draft) { d.Content = strings.Repeat("a", document.MaxContentBytes+1) }, document.ErrTooLarge},
		{"unknown access", func(d *document.Draft) { d.Access = "own" }, document.ErrAccess},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := base
			tt.edit(&d)
			_, err := d.Valid()
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestContent_ACanvasReadsAsPagesOfElements(t *testing.T) {
	assert.NoError(t, document.Content(document.FormatCanvas, canvas))
	for name, content := range map[string]string{
		"no signature":  "# {\"id\":\"p\",\"name\":\"x\"}\n",
		"no page":       "garam-canvas 1\n",
		"element first": "garam-canvas 1\n{\"id\":\"a\",\"type\":\"rectangle\"}\n",
		"unknown type":  "garam-canvas 1\n# {\"id\":\"p\",\"name\":\"x\"}\n{\"id\":\"a\",\"type\":\"cube\"}\n",
		"twice":         canvas + "{\"id\":\"a\",\"type\":\"ellipse\"}\n",
	} {
		err := document.Content(document.FormatCanvas, content)
		require.Error(t, err, name)
		assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), name)
	}
	assert.NoError(t, document.Content(document.FormatMarkdown, "garam-canvas 0"), "only a canvas is read as one")
}

func doc(author string, access document.Access, content string, version int) document.Document {
	return document.Document{
		Summary: document.Summary{ID: "d", Title: "T", Format: document.FormatText, Access: access, Author: author, Editor: author, Version: version},
		Content: content,
	}
}

func noOld(int) (string, error) { return "", document.ErrVersion }

func TestApply_AChangeOverAnEarlierVersionIsMergedIntoWhatOthersWrote(t *testing.T) {
	versions := map[int]string{1: "one\ntwo\nthree\n"}
	cur := doc("a", document.AccessEdit, "ONE\ntwo\nthree\n", 2)
	old := func(v int) (string, error) { return versions[v], nil }

	next, isNew, err := document.Apply(cur, "b", document.Change{Content: ptr("one\ntwo\nTHREE\n"), Version: 1}, false, old)
	require.NoError(t, err)
	assert.True(t, isNew)
	assert.Equal(t, "ONE\ntwo\nTHREE\n", next.Content, "both editors keep their work")
	assert.Equal(t, 3, next.Version)
	assert.Equal(t, "b", next.Editor)
}

func TestApply_AChangeWhereOthersChangedTheSamePlaceConflicts(t *testing.T) {
	old := func(int) (string, error) { return "one\n", nil }
	_, _, err := document.Apply(doc("a", document.AccessEdit, "ONE\n", 2), "b", document.Change{Content: ptr("uno\n"), Version: 1}, false, old)
	assert.ErrorIs(t, err, document.ErrConflict)
}

func TestApply_AVersionTheDocumentNeverHadIsRefused(t *testing.T) {
	_, _, err := document.Apply(doc("a", document.AccessEdit, "x", 2), "b", document.Change{Content: ptr("y"), Version: 5}, false, noOld)
	assert.ErrorIs(t, err, document.ErrVersion)
}

func TestApply_ViewAccessLetsOnlyTheAuthorAndAManagerChange(t *testing.T) {
	cur := doc("a", document.AccessView, "x", 1)
	_, _, err := document.Apply(cur, "b", document.Change{Content: ptr("y")}, false, noOld)
	assert.ErrorIs(t, err, document.ErrViewOnly)
	_, _, err = document.Apply(cur, "a", document.Change{Content: ptr("y")}, false, noOld)
	assert.NoError(t, err, "the author")
	_, _, err = document.Apply(cur, "c", document.Change{Content: ptr("y")}, true, noOld)
	assert.NoError(t, err, "a manager")
}

func TestApply_OnlyTheAuthorAndAManagerShare(t *testing.T) {
	cur := doc("a", document.AccessEdit, "x", 1)
	_, _, err := document.Apply(cur, "b", document.Change{Access: ptr(document.AccessView)}, false, noOld)
	assert.ErrorIs(t, err, document.ErrViewOnly, "a member who may edit may not share")
	next, isNew, err := document.Apply(cur, "a", document.Change{Access: ptr(document.AccessView)}, false, noOld)
	require.NoError(t, err)
	assert.False(t, isNew, "a change of access is no new version of the content")
	assert.Equal(t, document.AccessView, next.Access)
	assert.Equal(t, 1, next.Version)
}

func TestApply_AChangeThatChangesNothingIsRefused(t *testing.T) {
	cur := doc("a", document.AccessEdit, "x", 1)
	_, _, err := document.Apply(cur, "b", document.Change{Content: ptr("x"), Title: ptr("T")}, false, noOld)
	assert.ErrorIs(t, err, document.ErrNoChange)
}

func TestApply_AMergedCanvasIsReadAgain(t *testing.T) {
	cur := document.Document{Summary: document.Summary{Format: document.FormatCanvas, Access: document.AccessEdit, Author: "a", Version: 1}, Content: canvas}
	_, _, err := document.Apply(cur, "a", document.Change{Content: ptr("garam-canvas 1\n")}, false, noOld)
	assert.Error(t, err, "a canvas keeps its pages")
}

func TestFolderName_IsOneLineAsOnTheDesktop(t *testing.T) {
	got, err := document.FolderName("  garam  ")
	require.NoError(t, err)
	assert.Equal(t, "garam", got)
	for _, bad := range []string{"", "   ", "two\nlines", "tab\there", "cr\rhere", "\x1b[31m"} {
		_, err := document.FolderName(bad)
		assert.Error(t, err, "%q", bad)
	}
}
