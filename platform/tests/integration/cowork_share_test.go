package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// TestCoworkSharing_PagesCopiesAndPublicationsHoldAgainstTheSchema
// holds ADR-0299 against the schema: an organization's page is shared
// with its people and bots, who read and comment on it and edit it
// only when allowed; a published page answers its token until it is
// unpublished or trashed; a personal page's copy keeps the content its
// owner's PC last sent, takes a recipient's edit over its latest
// version alone, and goes with its shares when sharing stops.
func TestCoworkSharing_PagesCopiesAndPublicationsHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkshare")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada, bob := w.owner.String(), w.sender.String()

	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	bot, err := w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	reviewer := bot.GRN.String()

	body := "## Steps\n\n1. Check the registry\n"
	page, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Recovery", Body: &body})
	require.NoError(t, err)
	drawer, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Ops", Kind: document.NodeChatRoom})
	require.NoError(t, err)

	_, err = store.Sharing(ctx, w.org, drawer.ID)
	assert.ErrorIs(t, err, document.ErrNotShareable, "a chat room is not shared")
	_, err = store.SetShares(ctx, w.org, ada, page.ID, []document.ShareDraft{{Recipient: "grn:elsewhere/iam/user/eve"}}, nil)
	assert.ErrorIs(t, err, document.ErrRecipient, "only the organization's people and bots")
	_, err = store.SetShares(ctx, w.org, ada, page.ID, []document.ShareDraft{{Recipient: reviewer, Role: document.RoleManage}}, nil)
	assert.ErrorIs(t, err, document.ErrRole, "a bot never manages")
	sharing, err := store.SetShares(ctx, w.org, ada, page.ID, []document.ShareDraft{
		{Recipient: bob, Role: document.RoleComment}, {Recipient: reviewer, Role: document.RoleEdit},
	}, nil)
	require.NoError(t, err)
	require.Len(t, sharing.Shares, 2)
	assert.Equal(t, document.RoleComment, sharing.Shares[0].Role)
	defaulted, err := store.SetShares(ctx, w.org, ada, page.ID, []document.ShareDraft{{Recipient: bob}}, nil)
	require.NoError(t, err)
	assert.Equal(t, document.RoleEdit, defaulted.Shares[0].Role, "a recipient of a page edits by default")
	_, err = store.SetShares(ctx, w.org, ada, page.ID, []document.ShareDraft{
		{Recipient: bob, Role: document.RoleComment}, {Recipient: reviewer, Role: document.RoleEdit},
	}, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, sharing.Recipients)

	bobs, err := store.SharedWith(ctx, bob)
	require.NoError(t, err)
	require.Len(t, bobs, 1)
	assert.Equal(t, document.SharedNode, bobs[0].Kind)
	assert.Equal(t, "Recovery", bobs[0].Name)
	read, err := store.SharedPage(ctx, bob, bobs[0].Share)
	require.NoError(t, err)
	assert.Equal(t, body, read.Body)
	_, err = store.ChangeShared(ctx, bob, bobs[0].Share, "mine", read.Version)
	require.NoError(t, err, "a page of an organization is written by whoever the policy lets, asked by the route (ADR-0373), not by the share's role")
	read, err = store.SharedPage(ctx, bob, bobs[0].Share)
	require.NoError(t, err)
	_, err = store.ChangeShared(ctx, bob, bobs[0].Share, body, read.Version)
	require.NoError(t, err, "put back as it was")
	said, err := sayShared(ctx, store, bob, bobs[0].Share, "step 2 is missing")
	require.NoError(t, err)
	assert.Equal(t, bob, said.Author)
	_, err = store.SharedPage(ctx, ada, bobs[0].Share)
	assert.ErrorIs(t, err, document.ErrUnknownShare, "a share is its recipient's alone")

	bots, err := store.SharedWith(ctx, reviewer)
	require.NoError(t, err)
	require.Len(t, bots, 1)
	edited, err := store.ChangeShared(ctx, reviewer, bots[0].Share, body+"2. Rebuild\n", bots[0].Version)
	require.NoError(t, err)
	assert.Equal(t, bots[0].Version+1, edited.Version)
	assert.Len(t, edited.Comments, 1)
	listed, err := store.Comments(ctx, onPage(w.org, page.ID), openThreads)
	require.NoError(t, err)
	require.Len(t, listed.Comments, 1)
	assert.Equal(t, "step 2 is missing", listed.Comments[0].Body)

	pub, err := store.Publish(ctx, w.org, ada, page.ID, nil)
	require.NoError(t, err)
	again, err := store.Publish(ctx, w.org, ada, page.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, pub.Token, again.Token, "a page published answers its link as it is")
	public, err := store.Published(ctx, pub.Token)
	require.NoError(t, err)
	assert.Equal(t, "Recovery", public.Name)
	require.NoError(t, store.Unpublish(ctx, w.org, page.ID))
	_, err = store.Published(ctx, pub.Token)
	assert.ErrorIs(t, err, document.ErrUnpublished)
	pub, err = store.Publish(ctx, w.org, ada, page.ID, nil)
	require.NoError(t, err)

	_, err = store.TrashNode(ctx, w.org, ada, page.ID, nil)
	require.NoError(t, err)
	_, err = store.Published(ctx, pub.Token)
	assert.ErrorIs(t, err, document.ErrUnpublished, "a page in the trash is not public")
	gone, err := store.SharedWith(ctx, bob)
	require.NoError(t, err)
	assert.Empty(t, gone, "a page in the trash is not shared")

	// A personal page's copy.
	_, err = store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "day one\n", Version: 3})
	assert.ErrorIs(t, err, document.ErrUnknownCopy, "a copy is made over version 0")
	made, err := store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "day one\n"})
	require.NoError(t, err)
	assert.Equal(t, 1, made.Version)
	recipients, err := store.Recipients(ctx, ada)
	require.NoError(t, err)
	assert.NotEmpty(t, recipients)
	assert.False(t, recipients[0].Bot, "people come before bots")
	_, err = store.SetCopyShares(ctx, ada, "n-1", []document.ShareDraft{{Recipient: "grn:elsewhere/iam/user/eve"}})
	assert.ErrorIs(t, err, document.ErrRecipient)
	shared, err := store.SetCopyShares(ctx, ada, "n-1", []document.ShareDraft{{Recipient: bob, Role: document.RoleEdit}})
	require.NoError(t, err)
	require.Len(t, shared.Shares, 1)

	bobs, err = store.SharedWith(ctx, bob)
	require.NoError(t, err)
	require.Len(t, bobs, 1)
	assert.Equal(t, document.SharedCopy, bobs[0].Kind)
	assert.Equal(t, "Ada", bobs[0].OwnerName)
	_, err = store.ChangeShared(ctx, bob, bobs[0].Share, "day one, by bob\n", 9)
	assert.ErrorIs(t, err, document.ErrCopyVersion, "a copy takes a write over its latest version alone")
	byBob, err := store.ChangeShared(ctx, bob, bobs[0].Share, "day one, by bob\n", made.Version)
	require.NoError(t, err)
	assert.Equal(t, 2, byBob.Version)
	_, err = sayShared(ctx, store, bob, bobs[0].Share, "nice")
	require.NoError(t, err)

	_, err = store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "day two\n", Version: made.Version})
	assert.ErrorIs(t, err, document.ErrCopyVersion, "the PC merges what a recipient wrote before it writes")
	got, err := store.Copy(ctx, ada, "n-1")
	require.NoError(t, err)
	assert.Equal(t, bob, got.Editor)
	assert.Len(t, got.Comments, 1)
	synced, err := store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "day one, by bob\nday two\n", Version: got.Version})
	require.NoError(t, err)
	assert.Equal(t, ada, synced.Editor)
	copies, used, err := store.Copies(ctx, ada)
	require.NoError(t, err)
	require.Len(t, copies, 1)
	assert.Empty(t, copies[0].Body, "a list carries no body")
	assert.Equal(t, copies[0].Size, used)
	assert.Positive(t, used)

	require.NoError(t, store.DeleteCopy(ctx, ada, "n-1", nil))
	assert.ErrorIs(t, store.DeleteCopy(ctx, ada, "n-1", nil), document.ErrUnknownCopy)
	bobs, err = store.SharedWith(ctx, bob)
	require.NoError(t, err)
	assert.Empty(t, bobs, "unsharing deletes the copy and its shares")
}
