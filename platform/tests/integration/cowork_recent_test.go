package integration_test

import (
	"context"
	"testing"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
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

	latest, err := store.Recent(ctx, w.org, drawersOf(t, store, w.org), document.Cursor{}, 1)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	assert.Equal(t, second.ID, latest[0].ID)
	assert.Equal(t, "Second", latest[0].Title)

	older, err := store.Recent(ctx, w.org, drawersOf(t, store, w.org), document.Cursor{At: latest[0].ChangedAt, ID: latest[0].ID}, 10)
	require.NoError(t, err)
	require.Len(t, older, 1)
	assert.Equal(t, first.ID, older[0].ID)
}

// The drawers are told by their sealed sheets, so the store leaves out
// what is no work of its own before it counts to the limit (ADR-0416).
func TestCoworkRecent_CountsNoAttachmentAndNoDrawer(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkrecentfiles")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()
	made := func(d document.NodeDraft) document.Node {
		n, err := store.CreateNode(ctx, w.org, ada, d)
		require.NoError(t, err)
		return n
	}

	sheet := cowork.NewDrawer()
	drawer := made(document.NodeDraft{Title: "Budget", Sheet: &sheet})
	held := made(document.NodeDraft{Title: "prices.xlsx", Kind: document.NodeFile, Parent: drawer.ID})
	notes := made(document.NodeDraft{Title: "Notes"})
	for range 60 {
		made(document.NodeDraft{Title: "scan.pdf", Kind: document.NodeFile, Parent: notes.ID})
	}

	latest, err := store.Recent(ctx, w.org, drawersOf(t, store, w.org), document.Cursor{}, 2)
	require.NoError(t, err)
	require.Len(t, latest, 2)
	assert.Equal(t, notes.ID, latest[0].ID)
	assert.Equal(t, held.ID, latest[1].ID)
}

func drawersOf(t *testing.T, store *documentpg.Store, org grn.GRN) []string {
	t.Helper()
	ids, err := store.Drawers(context.Background(), org)
	require.NoError(t, err)
	return ids
}
