package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// TestCoworkReferences_BacklinksHoldAgainstTheSchema holds
// ADR-0298 against the schema: a page's backlinks are the pages whose
// body links it, read from the links the store keeps, the trash and the
// page itself left out.
func TestCoworkReferences_BacklinksHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkrefs")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()

	target, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Deploy recovery"})
	require.NoError(t, err)
	links := "Fix it by " + document.LinkTo(target.Title, target.ID) + " and tell [@Ada](person:" + ada + ")."
	self := "See " + document.LinkTo("me", target.ID)
	_, err = store.ChangeNode(ctx, w.org, ada, target.ID, document.NodeChange{Body: &self, Version: target.Version})
	require.NoError(t, err)
	later, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Weekly sync", Body: &links})
	require.NoError(t, err)
	earlier, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Release notes", Body: &links})
	require.NoError(t, err)
	gone, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Old notes", Body: &links})
	require.NoError(t, err)
	_, err = store.TrashNode(ctx, w.org, ada, gone.ID, nil)
	require.NoError(t, err)
	heading := "# Deploy recovery\n" + target.ID
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Heading", Body: &heading})
	require.NoError(t, err)

	pages, err := store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err)
	var back []document.Node
	for _, n := range pages {
		if n.ID != target.ID && n.LinksTo(target.ID) {
			back = append(back, n)
		}
	}
	require.Len(t, back, 2, "the trash, the page itself and a page naming it unlinked are left out")
	ids := []string{back[0].ID, back[1].ID}
	assert.ElementsMatch(t, []string{earlier.ID, later.ID}, ids)
}
