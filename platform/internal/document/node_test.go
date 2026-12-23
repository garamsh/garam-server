package document_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func TestTitle_TrimsAndAllowsEmpty(t *testing.T) {
	got, err := document.Title("  Plan ")
	require.NoError(t, err)
	assert.Equal(t, "Plan", got)
	got, err = document.Title("   ")
	require.NoError(t, err)
	assert.Empty(t, got, "a title may be empty")
	for _, bad := range []string{"a\nb", strings.Repeat("x", cowork.MaxTitleRunes+1)} {
		_, err := document.Title(bad)
		assert.ErrorIs(t, err, cowork.ErrTitle, bad)
	}
}

func TestNodeDraftPrepare_TakesTheParentsTemplateAndChecksValues(t *testing.T) {
	sheet := cowork.NewSheet()
	sheet.Template = "- [ ] "
	parent := &document.Node{ID: "p", Sheet: &sheet}

	d, err := document.NodeDraft{Title: " Task "}.Prepare(parent)
	require.NoError(t, err)
	assert.Equal(t, "Task", d.Title)
	assert.Equal(t, document.NodePage, d.Kind)
	assert.Equal(t, "- [ ] ", *d.Body)

	d, err = document.NodeDraft{Title: "Box", Kind: document.NodeCanvas}.Prepare(parent)
	require.NoError(t, err)
	assert.Empty(t, *d.Body, "the template is a page's alone")

	d, err = document.NodeDraft{Title: "t", Properties: document.Properties{"status": raw("doing")}}.Prepare(nil)
	require.NoError(t, err)
	assert.JSONEq(t, `"doing"`, string(d.Properties["status"]))

	_, err = document.NodeDraft{Title: "f", Kind: document.NodeFile, Body: ptr("x")}.Prepare(nil)
	assert.ErrorIs(t, err, document.ErrNodeBody)
	_, err = document.NodeDraft{Title: "f", Kind: "folder"}.Prepare(nil)
	assert.ErrorIs(t, err, document.ErrNodeKind)
	_, err = document.NodeDraft{Title: "p", Properties: document.Properties{"nope": raw("x")}}.Prepare(nil)
	assert.ErrorIs(t, err, cowork.ErrProperty, "a page holds a value only for a property it has")
	_, err = document.NodeDraft{Title: "p", Properties: document.Properties{"status": raw("someday")}}.Prepare(nil)
	assert.ErrorIs(t, err, cowork.ErrProperty)
}

func TestApplyProperties_SetsClearsAndRefusesWhatNoPropertyTakes(t *testing.T) {
	cur := document.Node{ID: "n", Version: 2, Properties: document.Properties{"status": raw("planned")}}

	next, err := document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{"status": raw("done"), "assignee": raw(loa)})
	require.NoError(t, err)
	assert.Equal(t, 3, next.Version)
	assert.Equal(t, alice, next.Editor)
	assert.Equal(t, "done", next.Status())
	assert.Equal(t, loa, next.Assignee())

	cleared, err := document.ApplyProperties(next, nil, alice, 0, map[string]json.RawMessage{"status": raw(nil)})
	require.NoError(t, err)
	assert.Empty(t, cleared.Status(), "null clears a value")

	_, err = document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{"status": raw("planned")})
	assert.ErrorIs(t, err, document.ErrNoChange)
	_, err = document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{"mood": raw("x")})
	assert.ErrorIs(t, err, cowork.ErrProperty)

	trashed := cur
	at := now
	trashed.TrashedAt = &at
	_, err = document.ApplyProperties(trashed, nil, alice, 0, map[string]json.RawMessage{"status": raw("done")})
	assert.ErrorIs(t, err, document.ErrReserved)
}

// TestProperties_NoWriteNamesWhatATasksMovesAloneWrite holds that who a
// task waits on, who asked for it and what it came from are written by
// no page made and no values changed, cleared among them.
func TestProperties_NoWriteNamesWhatATasksMovesAloneWrite(t *testing.T) {
	cur := document.Node{ID: "n", Version: 2}
	for _, id := range []string{"next", "requested_by", "origin"} {
		for _, v := range []any{alice, nil} {
			_, err := document.NodeDraft{Title: "p", Properties: document.Properties{id: raw(v)}}.Prepare(nil)
			assert.ErrorIs(t, err, document.ErrServerProperty, id)
			_, err = document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{id: raw(v)})
			assert.ErrorIs(t, err, document.ErrServerProperty, id)
		}
	}
}

func TestApplyProperties_ValuesOfTheParentsSheet(t *testing.T) {
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{
		{ID: "pnote", Name: "Note", Kind: cowork.KindText},
		{ID: "ppri", Name: "Priority", Kind: cowork.KindSelect, Options: []cowork.Option{{ID: "o1", Name: "High", Color: cowork.ColorRed}}},
	}
	parent := &document.Node{ID: "p", Sheet: &sheet}
	cur := document.Node{ID: "n", Parent: "p", Properties: document.Properties{}}

	next, err := document.ApplyProperties(cur, parent, alice, 0, map[string]json.RawMessage{"pnote": raw("hi"), "ppri": raw("o1")})
	require.NoError(t, err)
	assert.JSONEq(t, `"hi"`, string(next.Properties["pnote"]))

	_, err = document.ApplyProperties(cur, parent, alice, 0, map[string]json.RawMessage{"ppri": raw("o9")})
	assert.ErrorIs(t, err, cowork.ErrProperty, "an option the property lacks")
	_, err = document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{"pnote": raw("hi")})
	assert.ErrorIs(t, err, cowork.ErrProperty, "at the top no sheet defines it")

	fit := document.Fit(nil, nil, next.Properties)
	assert.Empty(t, fit, "a page moved to the top keeps only the built-in values")
	fit = document.Fit(parent, nil, next.Properties)
	assert.Len(t, fit, 2)
}

func TestApplySheet_NeedsTheVersionAndACheckedSheet(t *testing.T) {
	cur := document.Node{ID: "n", Version: 3}
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "pnote", Name: "Note", Kind: cowork.KindText}}

	next, err := document.ApplySheet(cur, nil, alice, sheet, 3)
	require.NoError(t, err)
	assert.Equal(t, 4, next.Version)
	require.NotNil(t, next.Sheet)
	assert.Len(t, next.Sheet.Properties, 1)

	_, err = document.ApplySheet(cur, nil, alice, sheet, 2)
	assert.ErrorIs(t, err, document.ErrConflict)
	_, err = document.ApplySheet(next, nil, alice, sheet, 4)
	assert.ErrorIs(t, err, document.ErrNoChange)

	bad := cowork.NewSheet()
	bad.Properties = []cowork.Definition{{ID: "status", Name: "Status", Kind: cowork.KindText}}
	_, err = document.ApplySheet(cur, nil, alice, bad, 3)
	assert.Error(t, err, "a defined property does not take a built-in's ID")
}

func TestApplyNode_MergesBumpsAndRefuses(t *testing.T) {
	cur := document.Node{ID: "p", Title: "p", Kind: document.NodePage, Body: "a\nb\nc\n", Version: 2}
	old := func(v int) (string, error) {
		require.Equal(t, 1, v)
		return "a\nb\n", nil
	}

	next, err := document.ApplyNode(cur, "grn:u", document.NodeChange{Body: ptr("z\na\nb\n"), Version: 1}, old)
	require.NoError(t, err)
	assert.Equal(t, "z\na\nb\nc\n", next.Body)
	assert.Equal(t, 3, next.Version)
	assert.Equal(t, "grn:u", next.Editor)

	renamed, err := document.ApplyNode(cur, "grn:u", document.NodeChange{Title: ptr(" New ")}, old)
	require.NoError(t, err)
	assert.Equal(t, "New", renamed.Title)
	assert.Equal(t, cur.Body, renamed.Body)

	linked, err := document.ApplyNode(cur, "grn:u", document.NodeChange{Body: ptr("see [x](node:n9)")}, old)
	require.NoError(t, err)
	assert.Equal(t, []string{"n9"}, linked.Links, "a body's links are kept beside it")

	_, err = document.ApplyNode(cur, "grn:u", document.NodeChange{Body: ptr(cur.Body)}, old)
	assert.ErrorIs(t, err, document.ErrNoChange)
	_, err = document.ApplyNode(cur, "grn:u", document.NodeChange{Body: ptr("x"), Version: 9}, old)
	assert.ErrorIs(t, err, document.ErrVersion)

	file := document.Node{Kind: document.NodeFile, Version: 1}
	_, err = document.ApplyNode(file, "grn:u", document.NodeChange{Body: ptr("x")}, old)
	assert.ErrorIs(t, err, document.ErrNodeBody)

	at := now
	trashed := cur
	trashed.TrashedAt = &at
	_, err = document.ApplyNode(trashed, "grn:u", document.NodeChange{Body: ptr("x")}, old)
	assert.ErrorIs(t, err, document.ErrTrashed)

	memory := document.Node{Title: ".memory", Reserved: document.ReservedMemory}
	_, err = document.ApplyNode(memory, "grn:u", document.NodeChange{Title: ptr("x")}, old)
	assert.ErrorIs(t, err, document.ErrReserved)
}

func TestOwnProperties_APageAtTheTopHoldsItsOwn(t *testing.T) {
	sheet := cowork.NewSheet()
	sheet.Own = []cowork.Definition{{ID: "pbudget", Name: "Budget", Kind: cowork.KindText}}
	cur := document.Node{ID: "n", Sheet: &sheet, Properties: document.Properties{}}

	next, err := document.ApplyProperties(cur, nil, alice, 0, map[string]json.RawMessage{"pbudget": raw("ten")})

	require.NoError(t, err)
	assert.Len(t, document.Shown(nil, cur.Sheet, next.Properties), 1)
	assert.Len(t, document.Fit(&document.Node{ID: "p"}, cur.Sheet, next.Properties), 1, "kept under another page")
	assert.Empty(t, document.Shown(nil, nil, next.Properties), "not shown without the definition")
}

func TestTakeBackFields_PutsAPagesOwnPropertyBack(t *testing.T) {
	had := cowork.NewSheet()
	had.Own = []cowork.Definition{{ID: "pbudget", Name: "Budget", Kind: cowork.KindText}}
	now := cowork.NewSheet()
	now.Own = []cowork.Definition{}
	was, err := document.WasOf(document.Fields{Sheet: &had}, document.Fields{Sheet: &now})
	require.NoError(t, err)

	got, kept, err := document.TakeBackFields(document.Fields{Sheet: &now},
		[]document.Change{{By: alice, Was: was}}, alice, cowork.Definitions(nil))

	require.NoError(t, err)
	assert.Empty(t, kept)
	assert.Equal(t, had.Own, got.Sheet.Own)
}

func TestApplySheet_APropertyOfItsOwnTakenAwayTakesItsValue(t *testing.T) {
	had := cowork.NewSheet()
	had.Own = []cowork.Definition{{ID: "pbudget", Name: "Budget", Kind: cowork.KindText}}
	cur := document.Node{ID: "n", Kind: cowork.PageKindPage, Version: 1, Sheet: &had,
		Properties: document.Properties{"pbudget": raw("ten")}}
	now := cowork.NewSheet()
	now.Own = []cowork.Definition{}

	next, err := document.ApplySheet(cur, nil, alice, now, 1)

	require.NoError(t, err)
	assert.Empty(t, next.Properties)
}
