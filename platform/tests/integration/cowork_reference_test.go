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
// ADR-0298 against the schema: a node's backlinks are the nodes whose
// body links it, read by the index of the nodes a body links, by path,
// the trash and the node itself left out.
func TestCoworkReferences_BacklinksHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkrefs")
	store := documentpg.New(w.pool, yjsEngine(t))
	ada := w.owner.String()

	target, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Deploy recovery"})
	require.NoError(t, err)
	links := "Fix it by " + document.LinkTo(target.Name, target.ID) + " and tell [@Ada](person:" + ada + ")."
	self := "See " + document.LinkTo("me", target.ID)
	_, err = store.ChangeNode(ctx, w.org, ada, target.ID, document.NodeChange{Body: &self, Version: target.Version})
	require.NoError(t, err)
	later, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Weekly sync", Body: &links})
	require.NoError(t, err)
	earlier, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Release notes", Body: &links})
	require.NoError(t, err)
	gone, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Old notes", Body: &links})
	require.NoError(t, err)
	_, err = store.TrashNode(ctx, w.org, ada, gone.ID)
	require.NoError(t, err)
	heading := "# Deploy recovery\n" + target.ID
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Heading", Body: &heading})
	require.NoError(t, err)

	back, err := store.Backlinks(ctx, w.org, target.ID)
	require.NoError(t, err)
	require.Len(t, back, 2, "the trash, the node itself and a page naming it unlinked are left out")
	assert.Equal(t, earlier.ID, back[0].ID, "by path")
	assert.Equal(t, later.ID, back[1].ID)
	assert.Empty(t, back[0].Body, "without their bodies")
	_, err = store.Backlinks(ctx, w.org, "00000000-0000-0000-0000-000000000000")
	assert.ErrorIs(t, err, document.ErrUnknownNode)

}
