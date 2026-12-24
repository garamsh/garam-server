package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// TestCoworkRecent_HoldsAgainstTheSchema holds ADR-0416 against the
// schema: the latest changed first, without what is no work of its own,
// read on from the last one.
func TestCoworkRecent_HoldsAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkrecent")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()
	made := func(d document.NodeDraft) document.Node {
		n, err := store.CreateNode(ctx, w.org, ada, d)
		require.NoError(t, err)
		return n
	}

	first := made(document.NodeDraft{Title: "First"})
	task := made(document.NodeDraft{Title: "Chore", Properties: document.Properties(assigneeOf(ada))})
	made(document.NodeDraft{Title: "Notes of the chore", Parent: task.ID})
	gone := made(document.NodeDraft{Title: "Old"})
	_, err := store.TrashNode(ctx, w.org, ada, gone.ID, nil)
	require.NoError(t, err)
	second := made(document.NodeDraft{Title: "Second", Parent: first.ID})
	// A file under a page further down can be in no drawer.
	made(document.NodeDraft{Title: "scan.pdf", Kind: document.NodeFile, Parent: second.ID})

	latest, err := store.Recent(ctx, w.org, document.Cursor{}, 1)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	assert.Equal(t, second.ID, latest[0].ID)
	assert.Equal(t, "Second", latest[0].Title)

	older, err := store.Recent(ctx, w.org, document.Cursor{At: latest[0].ChangedAt, ID: latest[0].ID}, 10)
	require.NoError(t, err)
	require.Len(t, older, 1)
	assert.Equal(t, first.ID, older[0].ID)
}
