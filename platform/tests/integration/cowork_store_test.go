package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/platform/internal/document"
	documentpg "github.com/garamsh/garam/platform/internal/document/postgres"
)

// TestCoworkStore_DrawersTrashVersionsAndSearchHoldAgainstTheSchema holds
// ADR-0287 against the schema: drawers nest three deep and enforce their
// fields, a move carries a subtree, the trash restores and deletes for
// good, every change is a version, and the search and the bots' memory
// keep to their scope.
func TestCoworkStore_DrawersTrashVersionsAndSearchHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkflow")
	store := documentpg.New(w.pool)
	ada, bob := w.owner.String(), w.sender.String()

	top, err := store.Children(ctx, w.org, "", "")
	require.NoError(t, err)
	require.Len(t, top, 2, "the trash and the memory are made on first use")
	assert.Equal(t, document.ReservedMemory, top[0].Reserved)
	assert.Equal(t, document.ReservedTrash, top[1].Reserved)
	_, err = store.Children(ctx, w.org, document.MemoryPath, "")
	assert.Error(t, err, "the bots' memory is not open to members")

	tasks, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Name: "Tasks", Type: document.NodeDrawer, Drawer: &document.Drawer{
			DefaultType: document.NodeTodo, Template: "- [ ] ",
			Fields: []document.Field{{Name: "State", Kind: document.FieldSelect, Options: []string{"open", "shut"}}},
		},
	})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, bob, document.NodeDraft{Name: "Tasks"})
	assert.ErrorIs(t, err, document.ErrTaken)

	one, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "One", Properties: document.Properties{"State": "open"}})
	require.NoError(t, err)
	assert.Equal(t, "Tasks/One", one.Path)
	assert.Equal(t, document.NodeTodo, one.Type)
	assert.Equal(t, "- [ ] ", one.Body)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "Two", Properties: document.Properties{"State": "gone"}})
	assert.ErrorIs(t, err, document.ErrProperty)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/One", Name: "Under"})
	assert.ErrorIs(t, err, document.ErrNotDrawer)

	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "B", Type: document.NodeDrawer})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/B", Name: "C", Type: document.NodeDrawer})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/B/C", Name: "D", Type: document.NodeDrawer})
	assert.ErrorIs(t, err, document.ErrDepth)

	changed, err := store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("- [x] done\n")})
	require.NoError(t, err)
	assert.Equal(t, 2, changed.Version)
	assert.Equal(t, bob, changed.Editor)

	moved, err := store.MoveNode(ctx, w.org, ada, tasks.ID, document.NodeMove{Name: "Work"})
	require.NoError(t, err)
	assert.Equal(t, "Work", moved.Path)
	inner, err := store.Node(ctx, w.org, one.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work/One", inner.Path, "a move carries what the drawer holds")
	_, err = store.MoveNode(ctx, w.org, ada, tasks.ID, document.NodeMove{Parent: "Work/B", Name: "Work"})
	assert.ErrorIs(t, err, document.ErrIntoItself)

	found, err := store.Search(ctx, w.org, "", "done")
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, one.ID, found[0].ID)

	trashed, err := store.TrashNode(ctx, w.org, bob, one.ID)
	require.NoError(t, err)
	assert.Equal(t, ".trash/One", trashed.Path)
	_, err = store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("x")})
	assert.ErrorIs(t, err, document.ErrReserved, "a node in the trash is restored before it changes")
	found, err = store.Search(ctx, w.org, "", "done")
	require.NoError(t, err)
	assert.Empty(t, found, "the search leaves the trash out")
	restored, err := store.RestoreNode(ctx, w.org, ada, one.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work/One", restored.Path)
	assert.Equal(t, "open", restored.Properties["State"])

	versions, err := store.Versions(ctx, w.org, one.ID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(versions), 4, "create, edit, move, trash and restore are versions")
	first, err := store.Version(ctx, w.org, one.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "- [ ] ", first.Body)

	file, err := store.CreateNode(ctx, w.org, bob, document.NodeDraft{Name: "notes.txt", Type: document.NodeFile})
	require.NoError(t, err)
	_, _, err = store.File(ctx, w.org, file.ID)
	assert.ErrorIs(t, err, document.ErrNoFile)
	put, err := store.PutFile(ctx, w.org, bob, file.ID, []byte("hello"))
	require.NoError(t, err)
	require.NotNil(t, put.File)
	assert.EqualValues(t, 5, put.File.Bytes)
	_, data, err := store.File(ctx, w.org, file.ID)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(data))

	_, err = store.TrashNode(ctx, w.org, bob, file.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, file.ID, false), document.ErrNotYours)
	require.NoError(t, store.PurgeNode(ctx, w.org, bob, file.ID, false))
	_, err = store.Node(ctx, w.org, file.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, one.ID, true), document.ErrNotTrashed)

	tree, err := store.Tree(ctx, w.org)
	require.NoError(t, err)
	paths := make([]string, 0, len(tree))
	for _, n := range tree {
		paths = append(paths, n.Path)
		assert.Empty(t, n.Body, "a tree carries no bodies")
	}
	assert.Equal(t, []string{".memory", ".trash", "Work", "Work/B", "Work/B/C", "Work/One"}, paths)

	require.NoError(t, store.Pin(ctx, w.org, one.ID, true))
	require.NoError(t, store.Pin(ctx, w.org, one.ID, true), "pinning twice is one pin")
	assert.ErrorIs(t, store.Pin(ctx, w.org, top[1].ID, true), document.ErrReserved)
	pins, err := store.Pins(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, pins, 1)
	assert.Equal(t, one.ID, pins[0].ID)
	require.NoError(t, store.Pin(ctx, w.org, one.ID, false))
	pins, err = store.Pins(ctx, w.org)
	require.NoError(t, err)
	assert.Empty(t, pins)

	used, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Positive(t, used)
}
