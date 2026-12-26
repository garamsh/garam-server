package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// The files list is every file wherever it lies, the latest changed
// first, without the trash and the bots' memory, read on from the last
// one.
func TestCoworkFilePages_HoldsAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkfilepages")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()
	made := func(d document.NodeDraft) document.Node {
		n, err := store.CreateNode(ctx, w.org, ada, d)
		require.NoError(t, err)
		return n
	}
	file := func(title, parent string) document.Node {
		return made(document.NodeDraft{Title: title, Kind: document.NodeFile, Parent: parent})
	}

	notes := made(document.NodeDraft{Title: "Notes"})
	top := file("top.pdf", "")
	task := made(document.NodeDraft{Title: "Chore", Properties: document.Properties(assigneeOf(ada))})
	ofTask := file("receipt.pdf", task.ID)
	gone := file("old.pdf", "")
	_, err := store.TrashNode(ctx, w.org, ada, gone.ID, nil)
	require.NoError(t, err)
	dropped := made(document.NodeDraft{Title: "Dropped"})
	file("under-trash.pdf", dropped.ID)
	_, err = store.TrashNode(ctx, w.org, ada, dropped.ID, nil)
	require.NoError(t, err)
	under := file("under.pdf", notes.ID)

	// A file of a bot's memory, put there behind the store's back.
	kept := file("memory.pdf", "")
	_, err = w.pool.Exec(ctx, `UPDATE cowork_nodes SET parent_id = (SELECT id FROM cowork_nodes WHERE org_grn = $1 AND reserved = 'memory') WHERE id = $2`, w.org.String(), kept.ID)
	require.NoError(t, err)

	first, err := store.Files(ctx, w.org, document.Cursor{}, 2)
	require.NoError(t, err)
	require.Len(t, first, 2)
	assert.Equal(t, []string{under.ID, ofTask.ID}, []string{first[0].ID, first[1].ID})

	rest, err := store.Files(ctx, w.org, document.Cursor{At: first[1].ChangedAt, ID: first[1].ID}, 10)
	require.NoError(t, err)
	require.Len(t, rest, 1)
	assert.Equal(t, top.ID, rest[0].ID)
}
