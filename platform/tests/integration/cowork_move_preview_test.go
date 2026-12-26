package integration_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// written is everything a move writes, counted.
func (f *accessFeed) written() string {
	f.t.Helper()
	var out string
	for _, table := range []string{"cowork_nodes", "cowork_node_versions", "cowork_changes", "cowork_notices", "cowork_publications", "policy_outbox"} {
		var sum string
		require.NoError(f.t, f.pool.QueryRow(context.Background(),
			`SELECT count(*) || ':' || coalesce(md5(string_agg(t::text, '|' ORDER BY t::text)), '') FROM `+table+` t`).Scan(&sum))
		out += fmt.Sprintf("%s %s\n", table, sum)
	}
	return out
}

// TestCoworkAccess_APreviewedMoveSaysWhatItChangesAndMakesNone holds
// that a preview judges as the move does and writes nothing, and that a
// move confirmed with a stamp is made only while the stamp still holds
// (ADR-0429 decisions 4 and 5).
func TestCoworkAccess_APreviewedMoveSaysWhatItChangesAndMakesNone(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	open, closed := f.page("Open", ""), f.page("Closed", "")
	page := f.page("Page", "")
	f.restrict(closed.ID, f.owner)
	f.marks()
	was := f.written()

	quiet, err := f.store.PreviewMoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: open.ID})
	require.NoError(t, err)
	assert.False(t, quiet.ChangesAccess)
	into := document.NodeMove{Parent: closed.ID, Joined: []string{closed.ID}, Manages: true}
	effect, err := f.store.PreviewMoveNode(ctx, f.org, f.owner, page.ID, into)
	require.NoError(t, err)
	assert.True(t, effect.ChangesAccess)
	_, err = f.store.PreviewMoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: page.ID})
	require.ErrorIs(t, err, document.ErrIntoSelf, "it refuses what the move refuses")
	assert.Equal(t, was, f.written(), "asking writes nothing")

	stale := into
	stale.Confirmed = quiet.Stamp
	_, err = f.store.MoveNode(ctx, f.org, f.owner, page.ID, stale)
	require.ErrorIs(t, err, document.ErrMoveChanged)
	assert.Equal(t, was, f.written(), "a refused move writes nothing")

	into.Confirmed = effect.Stamp
	moved, err := f.store.MoveNode(ctx, f.org, f.owner, page.ID, into)
	require.NoError(t, err)
	assert.Equal(t, closed.ID, moved.Parent)
}

// TestCoworkAccess_AFolderGoesUnderNeitherAFileNorTheSkills holds that a
// move puts no folder into a place that holds none (ADR-0429 decision 6).
func TestCoworkAccess_AFolderGoesUnderNeitherAFileNorTheSkills(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	sheet := cowork.NewFolder()
	folder, err := f.store.CreateNode(ctx, f.org, f.owner, document.NodeDraft{Title: "Folder", Kind: document.NodePage, Sheet: &sheet})
	require.NoError(t, err)
	file, err := f.store.CreateNode(ctx, f.org, f.owner, document.NodeDraft{Title: "file.txt", Kind: document.NodeFile})
	require.NoError(t, err)
	plain := f.page("Plain", "")

	_, err = f.store.MoveNode(ctx, f.org, f.owner, folder.ID, document.NodeMove{Parent: file.ID})
	require.ErrorIs(t, err, cowork.ErrFolder)
	_, err = f.store.PreviewMoveNode(ctx, f.org, f.owner, folder.ID, document.NodeMove{Parent: file.ID})
	require.ErrorIs(t, err, cowork.ErrFolder)
	_, err = f.store.MoveNode(ctx, f.org, f.owner, plain.ID, document.NodeMove{Parent: file.ID})
	require.NoError(t, err, "the control: a page that is no folder goes there")
	_, err = f.store.MoveNode(ctx, f.org, f.owner, folder.ID, document.NodeMove{Parent: plain.ID})
	require.NoError(t, err)
}

// TestCoworkAccess_AFolderAlreadyUnderAFileStillReorders holds that the
// refusal is of a move into such a place, not of one among its siblings.
func TestCoworkAccess_AFolderAlreadyUnderAFileStillReorders(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	sheet := cowork.NewFolder()
	folder, err := f.store.CreateNode(ctx, f.org, f.owner, document.NodeDraft{Title: "Folder", Kind: document.NodePage, Sheet: &sheet})
	require.NoError(t, err)
	host := f.page("Host", "")
	sibling := f.page("Sibling", host.ID)
	_, err = f.store.MoveNode(ctx, f.org, f.owner, folder.ID, document.NodeMove{Parent: host.ID, Manages: true})
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE cowork_nodes SET kind = 'file' WHERE id = $1`, host.ID)
	require.NoError(t, err)

	moved, err := f.store.MoveNode(ctx, f.org, f.owner, folder.ID, document.NodeMove{Parent: host.ID, After: sibling.ID})

	require.NoError(t, err)
	assert.Equal(t, host.ID, moved.Parent)
}
