package integration_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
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
	f.waiting(held)
	require.NoError(t, held.Commit(ctx))
	require.ErrorIs(t, <-moved, document.ErrSubtreeChanged)
}

// TestCoworkAccess_AMoveReadsWhoItRaisesOnceNobodyCanShare holds that a
// share made where a page goes, between the question and the write, stops
// a move by someone who does not manage the page, and not one by someone
// who does.
func TestCoworkAccess_AMoveReadsWhoItRaisesOnceNobodyCanShare(t *testing.T) {
	ctx := context.Background()
	f := newAccessFeed(t)
	top := f.page("Top", "")
	to, page := f.page("To", top.ID), f.page("Page", "")
	cy := grn.New(grn.RootOwner, "user", "cy").String()
	move := func(manages bool) error {
		_, err := f.store.MoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{Parent: to.ID, Manages: manages})
		return err
	}
	held, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, f.org.String())
	require.NoError(t, err)
	_, err = held.Exec(ctx, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'manage', $3)`, top.ID, cy, f.owner)
	require.NoError(t, err)
	moved := make(chan error, 1)
	go func() { moved <- move(false) }()
	f.waiting(held)
	require.NoError(t, held.Commit(ctx))
	require.ErrorIs(t, <-moved, document.ErrMoveGains)
	at, err := f.store.Node(ctx, f.org, page.ID)
	require.NoError(t, err)
	assert.Empty(t, at.Parent, "nothing moved")

	execSQL(t, f.pool, `UPDATE orgs SET cowork_default_role = 'view' WHERE grn = $1`, f.org.String())
	execSQL(t, f.pool, `UPDATE cowork_shares SET role = 'edit', page_only = true WHERE recipient_grn = $1`, cy)
	require.NoError(t, move(false), "a share of the page alone gives nothing under it")
	_, err = f.store.MoveNode(ctx, f.org, f.owner, page.ID, document.NodeMove{})
	require.NoError(t, err)
	execSQL(t, f.pool, `UPDATE cowork_shares SET role = 'manage', page_only = false WHERE recipient_grn = $1`, cy)
	require.ErrorIs(t, move(false), document.ErrMoveGains)
	require.NoError(t, move(true), "who manages it moves it")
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
	f.waiting(held)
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
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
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
		_, comment := sayShared(ctx, store, bob, share, "nice")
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

// The members of the organization newLeavers makes, beside its owner.
const (
	leaverKim = outboxUser2
	leaverLee = "grn:root/iam/user/lee"
	leaverMoe = "grn:root/iam/user/moe"
)

func newLeavers(t *testing.T) *accessFeed {
	t.Helper()
	f := newAccessFeed(t)
	execSQL(t, f.pool, `UPDATE org_members SET role = 'owner' WHERE user_grn = $1`, f.owner)
	for _, who := range []string{leaverKim, leaverLee, leaverMoe} {
		execSQL(t, f.pool, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'n', now(), now()) ON CONFLICT DO NOTHING`, who)
		execSQL(t, f.pool, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, outboxOrg, who)
	}
	return f
}

// leaves takes a member out of the organization as its routes do.
func (f *accessFeed) leaves(who string) {
	f.t.Helper()
	g, err := grn.Parse(who)
	require.NoError(f.t, err)
	require.NoError(f.t, orgpg.New(f.pool).RemoveMember(context.Background(), f.org, g, ""))
}

// lists is who the list of a page gives which role, as "<name> <role>".
func (f *accessFeed) lists(id string) []string {
	f.t.Helper()
	sharing, err := f.store.Sharing(context.Background(), f.org, id)
	require.NoError(f.t, err)
	out := []string{}
	for _, s := range sharing.Shares {
		out = append(out, s.Recipient[strings.LastIndex(s.Recipient, "/")+1:]+" "+string(s.Role))
	}
	slices.Sort(out)
	return out
}

func (f *accessFeed) team(id string, members ...string) string {
	f.t.Helper()
	team := "grn:acme/iam/group/" + id
	execSQL(f.t, f.pool, `INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, $3, now(), now())`, team, outboxOrg, id)
	for _, m := range members {
		execSQL(f.t, f.pool, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, team, m)
	}
	return team
}

// setList restricts a page to the shares given and nobody else: who
// restricts a page is put on its list, so the list is set once more.
func (f *accessFeed) setList(id, by string, shares ...document.ShareDraft) {
	f.t.Helper()
	listed := true
	for range 2 {
		_, err := f.store.SetShares(context.Background(), f.org, by, id, shares, &listed)
		require.NoError(f.t, err)
	}
}

// TestCoworkAccess_WhatAMemberManagedIsHandedOnWhereAListAboveHeldThemLower
// holds that the page of who leaves is handed on also where a list above
// it had left it with no manager, standing or in the trash.
func TestCoworkAccess_WhatAMemberManagedIsHandedOnWhereAListAboveHeldThemLower(t *testing.T) {
	for name, trashed := range map[string]bool{"standing": false, "in the trash": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newLeavers(t)
			top := f.page("Top", "")
			low := f.page("Low", top.ID)
			f.restrict(top.ID, leaverLee, leaverKim)
			f.restrict(low.ID, leaverKim)
			f.setList(top.ID, leaverLee, document.ShareDraft{Recipient: leaverLee, Role: document.RoleManage},
				document.ShareDraft{Recipient: leaverKim, Role: document.RoleView})
			require.Equal(t, []string{"kim manage"}, f.lists(low.ID), "lowered above, the page keeps its list")
			if trashed {
				_, err := f.store.TrashNode(ctx, f.org, leaverKim, low.ID, []string{low.ID})
				require.NoError(t, err)
			}
			f.leaves(leaverKim)
			if trashed {
				_, err := f.store.RestoreNode(ctx, f.org, leaverLee, low.ID, document.NodeRestore{})
				require.NoError(t, err)
			}
			assert.Equal(t, []string{"lee manage"}, f.lists(low.ID), "who manages the page above it has it")
		})
	}
}

// TestCoworkAccess_WhoLeavesHandsOnNoPageThatIsNotTheirs holds that a page
// with no manager stays as it is where somebody it does not list goes, and
// that one a member who stays is listed to manage stays theirs, held lower
// above or not.
func TestCoworkAccess_WhoLeavesHandsOnNoPageThatIsNotTheirs(t *testing.T) {
	f := newLeavers(t)
	empty := f.team("empty", leaverKim)
	left := f.page("Left", "")
	f.setList(left.ID, leaverKim, document.ShareDraft{Recipient: empty, Role: document.RoleManage})
	execSQL(t, f.pool, `DELETE FROM group_members WHERE group_grn = $1`, empty)

	top := f.page("Top", "")
	both := f.page("Both", top.ID)
	f.restrict(top.ID, f.owner, leaverKim, leaverLee)
	f.restrict(both.ID, leaverKim, leaverLee)
	f.setList(top.ID, f.owner, document.ShareDraft{Recipient: f.owner, Role: document.RoleManage},
		document.ShareDraft{Recipient: leaverKim, Role: document.RoleView}, document.ShareDraft{Recipient: leaverLee, Role: document.RoleView})

	f.leaves(leaverMoe)
	assert.Equal(t, []string{"empty manage"}, f.lists(left.ID), "a stranger's leaving hands on nothing")
	assert.Equal(t, []string{"kim manage", "lee manage"}, f.lists(both.ID))
	f.leaves(leaverKim)
	assert.Equal(t, []string{"empty manage"}, f.lists(left.ID), "nor does that of who is in the team no more")
	assert.Equal(t, []string{"lee manage"}, f.lists(both.ID), "what lee is listed to manage is not given away")
}

// TestCoworkAccess_WhoManagedThroughATeamHandsItOn holds that a page whose
// list gives manage to a team alone is handed on with the team's last
// member, and, under a page nobody manages for now, to whom that one's
// list gives manage, so it is not left to nobody for good.
func TestCoworkAccess_WhoManagedThroughATeamHandsItOn(t *testing.T) {
	f := newLeavers(t)
	one, two := f.team("one", leaverKim), f.team("two", leaverLee)
	top := f.page("Top", "")
	f.setList(top.ID, leaverKim, document.ShareDraft{Recipient: one, Role: document.RoleManage})
	under := f.page("Under", "")
	f.setList(under.ID, leaverLee, document.ShareDraft{Recipient: two, Role: document.RoleManage}, document.ShareDraft{Recipient: leaverMoe, Role: document.RoleManage})
	low := f.page("Low", under.ID)
	f.setList(low.ID, leaverMoe, document.ShareDraft{Recipient: leaverMoe, Role: document.RoleManage})
	f.setList(under.ID, leaverLee, document.ShareDraft{Recipient: two, Role: document.RoleManage}, document.ShareDraft{Recipient: leaverMoe, Role: document.RoleView})
	execSQL(t, f.pool, `DELETE FROM group_members WHERE group_grn = $1`, two)

	f.leaves(leaverKim)
	assert.Contains(t, f.lists(top.ID), f.owner[strings.LastIndex(f.owner, "/")+1:]+" manage", "an owner has the page of the team")
	f.leaves(leaverMoe)
	assert.Equal(t, []string{"two manage"}, f.lists(low.ID), "the team above has it, whoever joins it")
}

// names is lists of a page, by the nickname-free end of each recipient.
func (f *accessFeed) names(id string) []string { return f.lists(id) }

// TestCoworkAccess_ASheetChangeKeepsTheValuesOfAPageRestrictedSince holds
// that a page restricted, or shared otherwise, between the question and
// the write keeps its value, on both ways a sheet changes, also where that
// commits while the change waits.
func TestCoworkAccess_ASheetChangeKeepsTheValuesOfAPageRestrictedSince(t *testing.T) {
	ctx := context.Background()
	f := newLeavers(t)
	with := cowork.NewSheet()
	with.Properties = []cowork.Definition{{ID: "points", Name: "Points", Kind: cowork.KindNumber}}
	without := with
	without.Properties = []cowork.Definition{}
	for name, change := range map[string]func(board document.Node, writable map[string]string) error{
		"page route": func(board document.Node, writable map[string]string) error {
			_, err := f.store.ChangeSheet(ctx, f.org, f.owner, board.ID, without, board.Version, writable)
			return err
		},
		"old route": func(board document.Node, writable map[string]string) error {
			_, err := f.store.ChangeLegacy(ctx, f.org, f.owner, board.ID, document.LegacyChange{
				Version: board.Version, Writable: writable, Sheet: func(*cowork.Sheet) cowork.Sheet { return without },
			})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			board := f.page("Board", "")
			board, err := f.store.ChangeSheet(ctx, f.org, f.owner, board.ID, with, board.Version, nil)
			require.NoError(t, err)
			card := func() document.Node {
				n, err := f.store.CreateNode(ctx, f.org, f.owner, document.NodeDraft{Parent: board.ID, Title: "Card",
					Properties: document.Properties{"points": json.RawMessage(`3`)}})
				require.NoError(t, err)
				return n
			}
			open, restricted, listed, during := card(), card(), card(), card()
			f.restrict(listed.ID, f.owner, leaverKim)
			f.restrict(during.ID, f.owner, leaverKim)
			writable, err := f.store.Unfitted(ctx, f.org, board.ID, func(*cowork.Sheet) cowork.Sheet { return without })
			require.NoError(t, err)
			require.Len(t, writable, 4)

			f.restrict(restricted.ID, leaverKim)
			f.restrict(listed.ID, leaverKim)
			held, err := f.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = held.Rollback(ctx) }()
			_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, f.org.String())
			require.NoError(t, err)
			_, err = held.Exec(ctx, `DELETE FROM cowork_shares WHERE node_id = $1 AND recipient_grn = $2`, during.ID, f.owner)
			require.NoError(t, err)
			done := make(chan error, 1)
			go func() { done <- change(board, writable) }()
			f.waiting(held)
			require.NoError(t, held.Commit(ctx))
			require.NoError(t, <-done, "the change is made, and says nothing of the pages it leaves")

			for id, want := range map[string]bool{open.ID: false, restricted.ID: true, listed.ID: true, during.ID: true} {
				n, err := f.store.Node(ctx, f.org, id)
				require.NoError(t, err)
				_, kept := n.Properties["points"]
				assert.Equal(t, want, kept, n.ID)
			}
		})
	}
}
