package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// TestCoworkAccess_AMoveHoldsToTheRestrictionsItsCallerWasAskedAbout
// holds that a page restricted between the question and the write stops
// the move, on the side it leaves and on the side it goes to, also where
// the restriction commits while the move waits for it.
func TestCoworkAccess_AMoveHoldsToTheRestrictionsItsCallerWasAskedAbout(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	from, to := f.page("From", ""), f.page("To", "")
	page := f.page("Page", from.ID)

	f.restrict(from.ID, f.owner)
	_, err := f.store.MoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: to.ID})
	require.ErrorIs(t, err, document.ErrSubtreeChanged, "the page it leaves was restricted since")
	f.restrict(to.ID, f.owner)
	_, err = f.store.MoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: to.ID, Left: []string{from.ID}})
	require.ErrorIs(t, err, document.ErrSubtreeChanged, "the page it goes under was restricted since")
	at, err := f.store.Node(ctx, f.org, page.ID)
	require.NoError(t, err)
	assert.Equal(t, from.ID, at.Parent, "nothing moved")
	_, err = f.store.MoveNode(ctx, f.org, f.owner, page.ID,
		document.NodeMove{Parent: to.ID, Left: []string{from.ID}, Joined: []string{to.ID}})
	require.NoError(t, err, "the control")

	// A list that changes holds the organization's lock, so the move that
	// was asked before it is decided after it.
	other := f.page("Other", "")
	held, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, f.org.String())
	require.NoError(t, err)
	_, err = held.Exec(ctx, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, other.ID)
	require.NoError(t, err)
	moved := make(chan error, 1)
	go func() {
		_, err := f.store.MoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: other.ID, Left: []string{to.ID}})
		moved <- err
	}()
	f.waiting()
	require.NoError(t, held.Commit(ctx))
	require.ErrorIs(t, <-moved, document.ErrSubtreeChanged)
}

// TestCoworkAccess_AListWaitsForAMoveThatIsUnderWay holds that setting a
// page's list takes the lock a move holds.
func TestCoworkAccess_AListWaitsForAMoveThatIsUnderWay(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	page := f.page("Page", "")
	held, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, f.org.String())
	require.NoError(t, err)
	listed, done := true, make(chan error, 1)
	go func() {
		_, err := f.store.SetShares(ctx, f.org, f.owner, page.ID,
			[]document.ShareDraft{{Recipient: f.owner, Role: document.RoleManage}}, &listed)
		done <- err
	}()
	f.waiting()
	require.NoError(t, held.Commit(ctx))
	require.NoError(t, <-done)
}

// TestCoworkAccess_ARestoreHoldsToWhatItsCallerWasAskedAbout holds that a
// page whose parent goes to the trash between the question and the write
// does not come back at the top, out of a restriction nobody asked about.
func TestCoworkAccess_ARestoreHoldsToWhatItsCallerWasAskedAbout(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	secret := f.page("Secret", "")
	page := f.page("Page", secret.ID)
	f.restrict(secret.ID, f.owner)
	_, err := f.store.TrashNode(ctx, f.org, f.owner, page.ID, nil)
	require.NoError(t, err)
	_, err = f.store.TrashNode(ctx, f.org, f.owner, secret.ID, []string{secret.ID})
	require.NoError(t, err)

	for name, asked := range map[string]document.NodeRestore{
		"asked while its parent was there": {},
		"asked before it was restricted":   {ToTop: true},
	} {
		_, err = f.store.RestoreNode(ctx, f.org, f.owner, page.ID, asked)
		require.ErrorIs(t, err, document.ErrSubtreeChanged, name)
	}
	back, err := f.store.RestoreNode(ctx, f.org, f.owner, page.ID, document.NodeRestore{ToTop: true, Left: []string{secret.ID}})
	require.NoError(t, err, "the control")
	assert.Empty(t, back.Parent)
}

// TestCoworkAccess_APublicLinkOpensUnderNoRestrictionItWasNotMadeUnder
// holds that publishing refuses where the page went under a restriction
// since its caller was asked, and that a link already there answers
// nothing while the page is under one, whatever put it there.
func TestCoworkAccess_APublicLinkOpensUnderNoRestrictionItWasNotMadeUnder(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	top := f.page("Top", "")
	page := f.page("Page", top.ID)
	link, err := f.store.Publish(ctx, f.org, f.owner, page.ID, nil)
	require.NoError(t, err)
	_, err = f.store.Published(ctx, link.Token)
	require.NoError(t, err, "the control")

	execSQL(t, f.pool, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, top.ID)
	_, err = f.store.Published(ctx, link.Token)
	require.ErrorIs(t, err, document.ErrUnpublished, "a link that was not taken back is shut at the read")
	require.NoError(t, f.store.Unpublish(ctx, f.org, page.ID))
	_, err = f.store.Publish(ctx, f.org, f.owner, page.ID, nil)
	require.ErrorIs(t, err, document.ErrSubtreeChanged, "asked before the restriction")
	link, err = f.store.Publish(ctx, f.org, f.owner, page.ID, []string{top.ID})
	require.NoError(t, err)
	_, err = f.store.Published(ctx, link.Token)
	require.NoError(t, err, "one its manager made under the restriction opens")
}

// TestCoworkAccess_ACopyIsReadWhileBothAreActiveInOneOrganization holds
// that a personal page shared with a member is theirs to read only while
// they and its owner are both in an organization and not suspended there.
func TestCoworkAccess_ACopyIsReadWhileBothAreActiveInOneOrganization(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkcopy")
	store := documentpg.New(w.pool, yjsEngine(t))
	ada, bob := w.owner.String(), w.sender.String()
	_, err := store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "day one\n"})
	require.NoError(t, err)
	_, err = store.SetCopyShares(ctx, ada, "n-1", []document.ShareDraft{{Recipient: bob, Role: document.RoleEdit}})
	require.NoError(t, err)
	shared, err := store.SharedWith(ctx, bob)
	require.NoError(t, err)
	require.Len(t, shared, 1)
	share := shared[0].Share
	reads := func() bool {
		t.Helper()
		shared, err := store.SharedWith(ctx, bob)
		require.NoError(t, err)
		_, one := store.SharedPage(ctx, bob, share)
		_, change := store.ChangeShared(ctx, bob, share, "by bob\n", 99)
		_, comment := store.CommentShared(ctx, bob, share, "nice")
		if len(shared) == 1 {
			require.NoError(t, one)
			require.ErrorIs(t, change, document.ErrCopyVersion)
			require.NoError(t, comment)
			return true
		}
		require.Error(t, one)
		require.Error(t, change)
		require.NotErrorIs(t, change, document.ErrCopyVersion, "nothing is said of the copy")
		require.Error(t, comment)
		return false
	}
	require.True(t, reads(), "the control")
	for _, who := range []string{ada, bob} {
		execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, who)
		assert.False(t, reads(), "%s is suspended", who)
		execSQL(t, w.pool, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, who)
		assert.True(t, reads(), "%s is back", who)
	}
	execSQL(t, w.pool, `DELETE FROM org_members WHERE user_grn = $1`, bob)
	assert.False(t, reads(), "who left the organization reads it no more")
}

// TestCoworkAccess_AMemberWhoLeavesIsReplacedFromTheTopDown holds that a
// page under a restricted one gets a manager that one lets manage, and
// never somebody it does not list.
func TestCoworkAccess_AMemberWhoLeavesIsReplacedFromTheTopDown(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	const kim, lee = outboxUser2, "grn:root/iam/user/lee"
	execSQL(t, f.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, f.owner)
	for _, who := range []string{kim, lee} {
		execSQL(t, f.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'n', now(), now()) ON CONFLICT DO NOTHING`, who)
		execSQL(t, f.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, who)
	}
	top := f.page("Top", "")
	low := f.page("Low", top.ID)
	f.restrict(top.ID, kim, lee)
	f.restrict(low.ID, kim)
	managers := func(id string) []string {
		sharing, err := f.store.Sharing(ctx, f.org, id)
		require.NoError(t, err)
		var out []string
		for _, s := range sharing.Shares {
			if s.Role == document.RoleManage {
				out = append(out, s.Recipient)
			}
		}
		return out
	}
	execSQL(t, f.pool, `DELETE FROM org_members WHERE user_grn = $1`, kim)
	assert.Equal(t, []string{lee}, managers(top.ID))
	assert.Equal(t, []string{lee}, managers(low.ID), "the one above lets lee manage, and no owner")
	execSQL(t, f.pool, `DELETE FROM org_members WHERE user_grn = $1`, lee)
	assert.Equal(t, []string{f.owner}, managers(top.ID), "at the top it is an owner")
	assert.Equal(t, []string{f.owner}, managers(low.ID), "who then manages what is under it")
}
