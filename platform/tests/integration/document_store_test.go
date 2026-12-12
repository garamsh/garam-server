package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/platform/internal/document"
	documentpg "github.com/garamsh/garam/platform/internal/document/postgres"
)

func text(s string) *string { return &s }

// TestDocumentStore_VersionsFoldersAndOrganizationsHoldAgainstTheSchema
// holds ADR-0277 against the schema: a change over an earlier version is
// merged against what that version said, a folder and a document belong
// to one organization, and deleting the organization deletes both.
func TestDocumentStore_VersionsFoldersAndOrganizationsHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "docflow")
	store := documentpg.New(w.pool)
	ada, bob := w.owner.String(), w.sender.String()
	other := grnOf("org", "someone-else")

	folder, err := store.CreateFolder(ctx, w.org, ada, "garam")
	require.NoError(t, err)
	_, err = store.CreateFolder(ctx, w.org, bob, "garam")
	assert.ErrorIs(t, err, document.ErrFolderTaken)

	made, err := store.Create(ctx, w.org, ada, document.Draft{
		Title: "Notes", Format: document.FormatMarkdown, Content: "one\ntwo\nthree\n", Folder: folder.ID, Access: document.AccessEdit,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, made.Version)
	_, err = store.Create(ctx, w.org, ada, document.Draft{Title: "x", Format: document.FormatText, Folder: "00000000-0000-0000-0000-000000000000", Access: document.AccessEdit})
	assert.ErrorIs(t, err, document.ErrUnknownFolder)

	second, err := store.Change(ctx, w.org, ada, made.ID, document.Change{Content: text("ONE\ntwo\nthree\n"), Version: 1}, false)
	require.NoError(t, err)
	assert.Equal(t, 2, second.Version)
	third, err := store.Change(ctx, w.org, bob, made.ID, document.Change{Content: text("one\ntwo\nTHREE\n"), Version: 1}, false)
	require.NoError(t, err)
	assert.Equal(t, "ONE\ntwo\nTHREE\n", third.Content, "merged against version 1")
	assert.Equal(t, 3, third.Version)
	assert.Equal(t, bob, third.Editor)
	assert.Equal(t, ada, third.Author)
	_, err = store.Change(ctx, w.org, bob, made.ID, document.Change{Content: text("uno\ntwo\nthree\n"), Version: 1}, false)
	assert.ErrorIs(t, err, document.ErrConflict)
	_, err = store.Change(ctx, w.org, bob, made.ID, document.Change{Content: text("x"), Version: 9}, false)
	assert.ErrorIs(t, err, document.ErrVersion)

	view := document.AccessView
	_, err = store.Change(ctx, w.org, bob, made.ID, document.Change{Access: &view}, false)
	assert.ErrorIs(t, err, document.ErrViewOnly, "a member who is not the author does not share")
	_, err = store.Change(ctx, w.org, ada, made.ID, document.Change{Access: &view, Folder: text("")}, false)
	require.NoError(t, err)
	_, err = store.Change(ctx, w.org, bob, made.ID, document.Change{Title: text("Bob's")}, false)
	assert.ErrorIs(t, err, document.ErrViewOnly)
	moved, err := store.Change(ctx, w.org, bob, made.ID, document.Change{Title: text("Bob's")}, true)
	require.NoError(t, err)
	assert.Equal(t, 3, moved.Version, "a title is no version of the content")
	assert.Empty(t, moved.Folder, "the author moved it to the top")

	got, err := store.Get(ctx, w.org, made.ID)
	require.NoError(t, err)
	assert.Equal(t, moved.Title, got.Title)
	folders, top, err := store.Folders(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, 1, top)
	require.Len(t, folders, 1)
	assert.Zero(t, folders[0].Documents)

	_, err = store.Get(ctx, other, made.ID)
	assert.ErrorIs(t, err, document.ErrUnknown, "another organization holds none of this one's documents")
	_, err = store.Change(ctx, other, ada, made.ID, document.Change{Title: text("mine")}, true)
	assert.ErrorIs(t, err, document.ErrUnknown)
	page, err := store.List(ctx, other, "", "")
	require.NoError(t, err)
	assert.Empty(t, page.Documents)
	_, err = store.Create(ctx, other, ada, document.Draft{Title: "x", Format: document.FormatText, Folder: folder.ID, Access: document.AccessEdit})
	assert.ErrorIs(t, err, document.ErrUnknownFolder, "nor its folders")

	for i := range document.PageSize + 1 {
		_, err := store.Create(ctx, w.org, ada, document.Draft{Title: "n" + string(rune('a'+i%26)), Format: document.FormatText, Access: document.AccessEdit})
		require.NoError(t, err)
	}
	first, err := store.List(ctx, w.org, "", "")
	require.NoError(t, err)
	assert.Len(t, first.Documents, document.PageSize)
	require.NotEmpty(t, first.Next)
	rest, err := store.List(ctx, w.org, "", first.Next)
	require.NoError(t, err)
	assert.Len(t, rest.Documents, 2, "the page after holds the rest, the first document too")
	assert.Empty(t, rest.Next)

	// Moving what the author made files it where asked and writes no
	// version; another member's documents, and another organization's,
	// stay where they are.
	bobs, err := store.Create(ctx, w.org, bob, document.Draft{Title: "bob's", Format: document.FormatText, Access: document.AccessEdit})
	require.NoError(t, err)
	n, err := store.MoveOwn(ctx, w.org, ada, folder.ID)
	require.NoError(t, err)
	assert.Equal(t, document.PageSize+2, n, "every document ada made was at the top")
	n, err = store.MoveOwn(ctx, w.org, ada, folder.ID)
	require.NoError(t, err)
	assert.Zero(t, n, "none is elsewhere now")
	after, err := store.Get(ctx, w.org, bobs.ID)
	require.NoError(t, err)
	assert.Empty(t, after.Folder, "bob's stays")
	after, err = store.Get(ctx, w.org, made.ID)
	require.NoError(t, err)
	assert.Equal(t, folder.ID, after.Folder)
	assert.Equal(t, 3, after.Version, "filing is no version")
	_, err = store.MoveOwn(ctx, other, ada, folder.ID)
	assert.ErrorIs(t, err, document.ErrUnknownFolder, "another organization has no such folder")
	_, err = store.MoveOwn(ctx, w.org, ada, "00000000-0000-0000-0000-000000000000")
	assert.ErrorIs(t, err, document.ErrUnknownFolder)
	n, err = store.MoveOwn(ctx, w.org, ada, "")
	require.NoError(t, err)
	assert.Equal(t, document.PageSize+2, n, "none named is the top")

	_, err = w.pool.Exec(ctx, `DELETE FROM orgs WHERE grn = $1`, w.org.String())
	require.NoError(t, err)
	var left int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_documents) + (SELECT count(*) FROM org_document_folders) + (SELECT count(*) FROM org_document_versions WHERE document_id = $1::uuid)`, made.ID).Scan(&left))
	assert.Zero(t, left, "deleting the organization deletes its documents, folders and versions")
}
