package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

func TestNodeName_TrimsAndRefusesWhatAPathCannotHold(t *testing.T) {
	n, err := document.NodeName("  Plan ")
	require.NoError(t, err)
	assert.Equal(t, "Plan", n)
	for _, bad := range []string{"", "   ", "a/b", "a\nb", ".trash", ".hidden", strings.Repeat("x", document.MaxNameRunes+1)} {
		_, err := document.NodeName(bad)
		assert.ErrorIs(t, err, document.ErrNodeName, bad)
	}
}

func TestCleanPath_AllowsAReservedFirstSegmentOnly(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "a/b/": "a/b", ".trash/x": ".trash/x", ".memory": ".memory"} {
		got, err := document.CleanPath(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"a/.trash", "a//b", "a/ b"} {
		_, err := document.CleanPath(bad)
		assert.ErrorIs(t, err, document.ErrPath, bad)
	}
}

func TestPaths_JoinDepthAndWithin(t *testing.T) {
	assert.Equal(t, "a", document.Join("", "a"))
	assert.Equal(t, "a/b", document.Join("a", "b"))
	assert.Equal(t, 0, document.Depth(""))
	assert.Equal(t, 3, document.Depth("a/b/c"))
	assert.True(t, document.Within("a/b", "a"))
	assert.False(t, document.Within("ab", "a"))
	assert.True(t, document.InTrash(".trash/x"))
	assert.True(t, document.InMemory(".memory"))
}

func TestCheckDrawerDepth_StopsAtThreeAndSparesTheTrash(t *testing.T) {
	require.NoError(t, document.CheckDrawerDepth("a/b/c", 0))
	assert.ErrorIs(t, document.CheckDrawerDepth("a/b/c/d", 0), document.ErrDepth)
	assert.ErrorIs(t, document.CheckDrawerDepth("a/b", 2), document.ErrDepth)
	require.NoError(t, document.CheckDrawerDepth(".trash/a/b/c/d", 3))
}

func TestDrawerValid_FillsDefaultsAndRefusesBadFields(t *testing.T) {
	d, err := document.Drawer{Fields: []document.Field{{Name: " Due ", Kind: document.FieldDate}}}.Valid()
	require.NoError(t, err)
	assert.Equal(t, document.NodePage, d.DefaultType)
	assert.Equal(t, document.ViewList, d.View)
	assert.Equal(t, "Due", d.Fields[0].Name)

	bad := []document.Drawer{
		{View: "grid"},
		{DefaultType: "folder"},
		{Fields: []document.Field{{Name: "a", Kind: document.FieldText}, {Name: "a", Kind: document.FieldText}}},
		{Fields: []document.Field{{Name: "s", Kind: document.FieldSelect}}},
		{Fields: []document.Field{{Name: "t", Kind: document.FieldText, Options: []string{"x"}}}},
		{Fields: []document.Field{{Name: "k", Kind: "color"}}},
		{DefaultType: document.NodeFile, Template: "body"},
	}
	for i, b := range bad {
		_, err := b.Valid()
		assert.Error(t, err, i)
	}
}

func TestDrawerCheckAndFit_HoldOnlyWhatTheFieldsTake(t *testing.T) {
	d, err := document.Drawer{Fields: []document.Field{
		{Name: "Due", Kind: document.FieldDate},
		{Name: "Done", Kind: document.FieldCheckbox},
		{Name: "Size", Kind: document.FieldNumber},
		{Name: "State", Kind: document.FieldSelect, Options: []string{"open", "shut"}},
	}}.Valid()
	require.NoError(t, err)

	good := document.Properties{"Due": "2026-12-13", "Done": true, "Size": 3.5, "State": "open"}
	require.NoError(t, d.Check(good))
	for _, p := range []document.Properties{
		{"Due": "tomorrow"}, {"Done": "yes"}, {"State": "gone"}, {"Other": "x"}, {"Size": nil},
	} {
		assert.ErrorIs(t, d.Check(p), document.ErrProperty, p)
	}
	var top *document.Drawer
	assert.ErrorIs(t, top.Check(document.Properties{"a": "b"}), document.ErrProperty)
	require.NoError(t, top.Check(nil))

	fit := d.Fit(document.Properties{"Due": "2026-12-13", "State": "gone", "Other": 1})
	assert.Equal(t, document.Properties{"Due": "2026-12-13"}, fit)
	assert.Empty(t, top.Fit(good))
}

func TestNodeDraftPrepare_TakesTheDrawersDefaults(t *testing.T) {
	in := &document.Drawer{DefaultType: document.NodeTodo, Template: "- [ ] ", View: document.ViewBoard}
	d, err := document.NodeDraft{Name: " Task "}.Prepare(in, alice, now)
	require.NoError(t, err)
	assert.Equal(t, "Task", d.Name)
	assert.Equal(t, document.NodeTodo, d.Type)
	assert.Equal(t, "- [ ] ", *d.Body)

	d, err = document.NodeDraft{Name: "Box", Type: document.NodeDrawer}.Prepare(nil, alice, now)
	require.NoError(t, err)
	require.NotNil(t, d.Drawer)
	assert.Equal(t, document.DefaultDrawer(), *d.Drawer)

	_, err = document.NodeDraft{Name: "p", Drawer: &document.Drawer{}}.Prepare(nil, alice, now)
	assert.ErrorIs(t, err, document.ErrNotDrawer)
	_, err = document.NodeDraft{Name: "f", Type: document.NodeFile, Body: ptr("x")}.Prepare(nil, alice, now)
	assert.ErrorIs(t, err, document.ErrNodeBody)
	_, err = document.NodeDraft{Name: "p", Properties: document.Properties{"a": "b"}}.Prepare(nil, alice, now)
	assert.ErrorIs(t, err, document.ErrProperty)
}

func TestApplyNode_MergesBumpsAndRefuses(t *testing.T) {
	cur := document.Node{Path: "p", Name: "p", Type: document.NodePage, Body: "a\nb\nc\n", Version: 2, Properties: document.Properties{}}
	old := func(v int) (string, error) {
		require.Equal(t, 1, v)
		return "a\nb\n", nil
	}

	next, err := document.ApplyNode(cur, nil, "grn:u", document.NodeChange{Body: ptr("z\na\nb\n"), Version: 1}, old)
	require.NoError(t, err)
	assert.Equal(t, "z\na\nb\nc\n", next.Body)
	assert.Equal(t, 3, next.Version)
	assert.Equal(t, "grn:u", next.Editor)

	_, err = document.ApplyNode(cur, nil, "grn:u", document.NodeChange{Body: ptr(cur.Body)}, old)
	assert.ErrorIs(t, err, document.ErrNoChange)

	_, err = document.ApplyNode(cur, nil, "grn:u", document.NodeChange{Drawer: &document.Drawer{}}, old)
	assert.ErrorIs(t, err, document.ErrNotDrawer)

	trashed := cur
	trashed.Path = ".trash/p"
	_, err = document.ApplyNode(trashed, nil, "grn:u", document.NodeChange{Body: ptr("x")}, old)
	assert.ErrorIs(t, err, document.ErrReserved)

	reserved := document.Node{Path: ".trash", Type: document.NodeDrawer, Reserved: document.ReservedTrash}
	_, err = document.ApplyNode(reserved, nil, "grn:u", document.NodeChange{Drawer: &document.Drawer{}}, old)
	assert.ErrorIs(t, err, document.ErrReserved)
}
