package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

// countedBytes compares what each page of the database is counted to
// hold with what its rows hold.
func countedBytes(t *testing.T, l liveWorld, when string) {
	t.Helper()
	// A database gone back to before migration 203 has no such tables.
	asked := ""
	if countRows(t, l.w.pool, `SELECT count(*) FROM pg_tables WHERE tablename = 'cowork_errand_answers' AND schemaname = current_schema()`) == 1 {
		asked = `
			+ coalesce((SELECT sum(octet_length(said)) FROM cowork_errand_questions WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(octet_length(said)) FROM cowork_errand_answers WHERE node_id = n.id), 0)`
	}
	assert.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_nodes n FULL JOIN cowork_page_bytes b ON b.node_id = n.id
		WHERE b.bytes IS DISTINCT FROM n.size
			+ coalesce((SELECT sum(size) FROM cowork_node_versions WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(coalesce(octet_length(body_sealed), octet_length(body))) FROM cowork_room_messages WHERE room_id = n.id), 0)
			+ coalesce((SELECT sum(coalesce(octet_length(body_sealed), octet_length(body)) + coalesce(octet_length(to_jsonb(k)->>'place') / 2 - 1, 0)) FROM cowork_comments k WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(coalesce(octet_length(state_sealed), octet_length(state))) FROM cowork_live_states WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(coalesce(octet_length(data_sealed), octet_length(data))) FROM cowork_live_updates WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(octet_length(state)) FROM cowork_live_checkpoints WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(coalesce(octet_length(note), 0) + coalesce(octet_length(was), 0)) FROM cowork_changes WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(octet_length(said)) FROM cowork_task_moves WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(octet_length(said)) FROM cowork_questions WHERE node_id = n.id), 0)
			+ coalesce((SELECT sum(octet_length(said)) FROM cowork_answers WHERE node_id = n.id), 0)`+asked+`
			OR b.org_grn IS DISTINCT FROM n.org_grn`), when)
	used, err := l.store.Usage(context.Background(), l.w.org)
	require.NoError(t, err)
	assert.Equal(t, countRows(t, l.w.pool, `SELECT coalesce(sum(bytes), 0) FROM cowork_page_bytes WHERE org_grn = $1`, l.w.org.String()), int(used), when)
}

// old makes everything a page has kept d older.
func (l liveWorld) old(t *testing.T, id string, d time.Duration) {
	t.Helper()
	l.age(t, id, d)
	l.exec(t, `UPDATE cowork_node_versions SET at = at - $2::interval WHERE node_id = $1::uuid`, id, d.String())
	l.exec(t, `UPDATE cowork_changes SET at = at - $2::interval WHERE node_id = $1::uuid`, id, d.String())
}

// TestCoworkHistory_WhatAPageHoldsIsCountedAsItIsWritten holds that the
// bytes counted for a page are those its rows hold after each kind of
// write and of delete, and that a write waits for no other page's.
func TestCoworkHistory_WhatAPageHoldsIsCountedAsItIsWritten(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "counted")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	countedBytes(t, l, "a new page")
	before, err := l.store.Usage(ctx, l.w.org)
	require.NoError(t, err)
	l.write(t, ada, id, "one\ntwo\nthree\n")
	l.set(t, bob, id, "status", "doing")
	l.write(t, bob, id, "one\nTWO\nthree\n")
	countedBytes(t, l, "writes")
	after, err := l.store.Usage(ctx, l.w.org)
	require.NoError(t, err)
	assert.Greater(t, after, before)

	_, err = l.store.Comment(ctx, onPage(l.w.org, id), ada, onWords("noted", "TWO"), document.CommentTelling{})
	require.NoError(t, err)
	countedBytes(t, l, "a comment")
	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: 2, Note: "undo"})
	require.NoError(t, err)
	_, err = l.revert(t, ada, id, document.Revert{Version: 1, Note: "undo"})
	require.NoError(t, err)
	countedBytes(t, l, "a take-back and a revert")
	l.age(t, id, time.Hour)
	_, err = l.store.JoinLive(ctx, l.w.org, id)
	require.NoError(t, err)
	countedBytes(t, l, "a fold")
	l.old(t, id, document.HistoryLasts)
	require.NoError(t, l.store.ForgetPast(ctx))
	countedBytes(t, l, "the past forgotten")

	child := l.make(t, "Child", id, "child\n")
	l.write(t, ada, child.ID, "child 2\n")
	_, err = l.store.TrashNode(ctx, l.w.org, ada, id, nil)
	require.NoError(t, err)
	countedBytes(t, l, "the trash")
	require.NoError(t, l.store.PurgeNode(ctx, l.w.org, ada, id, true, nil))
	countedBytes(t, l, "a purge, with the page under it")

	// Another page's write in hand stops neither a write nor the sum.
	one, two := l.make(t, "One", "", "1\n"), l.make(t, "Two", "", "2\n")
	held, err := l.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `UPDATE cowork_nodes SET size = size + 1 WHERE id = $1`, one.ID)
	require.NoError(t, err)
	soon, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body := "2, changed\n"
	_, err = l.store.ChangeNode(soon, l.w.org, ada, two.ID, document.NodeChange{Body: &body, Version: two.Version})
	assert.NoError(t, err)
}

// TestCoworkHistory_ThePastIsForgottenAfterThirtyDays holds decision
// 13's history: the updates and the states older than
// document.HistoryLasts go, the versions and the changes stay, the
// later updates still read and take back, and what is older is refused
// by name or goes back to a version kept.
func TestCoworkHistory_ThePastIsForgottenAfterThirtyDays(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "forget")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	two := l.write(t, ada, id, "one\n")
	l.write(t, bob, id, "one\nBOB\n")
	three := l.write(t, ada, id, "one\nBOB\nthree\n")
	require.Len(t, l.versions(t, id), 2, "the three are one version")
	l.old(t, id, document.HistoryLasts+time.Hour)
	atTwo := l.moment(t, id, two.Version)

	// The rows are there still: the answer does not wait for the sweep.
	_, _, err := l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: two.Version})
	require.ErrorIs(t, err, document.ErrHistory)
	assert.ErrorContains(t, err, "30 days")

	recent := l.write(t, ada, id, "one\nBOB\nthree\nfour\n")
	l.write(t, bob, id, "one\nBOB\nthree\nfour\nBOB AGAIN\n")
	l.write(t, ada, id, "one\nBOB\nthree\nfour\nBOB AGAIN\nsix\n")
	kept, changes := len(l.versions(t, id)), countRows(t, l.w.pool, `SELECT count(*) FROM cowork_changes`)
	require.NoError(t, l.store.ForgetPast(ctx))
	const updates = `SELECT count(*) FROM cowork_live_updates WHERE node_id = $1`
	assert.Equal(t, 3, countRows(t, l.w.pool, updates, id), "only the recent ones are left")
	assert.Len(t, l.versions(t, id), kept)
	assert.Equal(t, changes, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_changes`))
	require.NoError(t, l.store.ForgetPast(ctx), "there is nothing more")
	assert.Equal(t, 3, countRows(t, l.w.pool, updates, id))

	then, err := l.store.Version(ctx, l.w.org, id, "", recent.Version)
	require.NoError(t, err)
	assert.Equal(t, "one\nBOB\nthree\nfour\n", then.Body, "a recent version is read from what the past made")
	old, err := l.store.Version(ctx, l.w.org, id, "", three.Version)
	require.NoError(t, err)
	assert.Equal(t, "one\nBOB\nthree\n", old.Body, "a version kept is read whatever its age")
	_, err = l.store.Version(ctx, l.w.org, id, "", two.Version)
	assert.ErrorIs(t, err, document.ErrHistory, "one taken over is not")
	body := "mine"
	_, err = l.store.ChangeNode(ctx, l.w.org, ada, id, document.NodeChange{Body: &body, Version: two.Version})
	assert.ErrorIs(t, err, document.ErrConflict, "nor is it written over")

	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: three.Version})
	require.NoError(t, err)
	assert.Equal(t, "one\nBOB\nthree\nfour\nsix\n", l.read(t, id).Body)
	_, err = l.revert(t, ada, id, document.Revert{Version: two.Version})
	assert.ErrorIs(t, err, document.ErrHistory)
	_, err = l.revert(t, ada, id, document.Revert{At: atTwo})
	require.NoError(t, err)
	assert.Equal(t, l.page.Body, l.read(t, id).Body, "a moment is the version kept before it")

	// A page nobody writes any more keeps its state alone.
	l.old(t, id, document.HistoryLasts+time.Hour)
	require.NoError(t, l.store.ForgetPast(ctx))
	assert.Zero(t, countRows(t, l.w.pool, updates, id))
	assert.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_live_checkpoints WHERE node_id = $1`, id))
	since := l.write(t, bob, id, "after\n").Version
	l.write(t, bob, id, "after\nall\n")
	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bob, Since: since})
	require.NoError(t, err)
	assert.Equal(t, "after\n", l.read(t, id).Body)
}

// moment is when a page's version was made.
func (l liveWorld) moment(t *testing.T, id string, version int) time.Time {
	t.Helper()
	var at time.Time
	require.NoError(t, l.w.pool.QueryRow(context.Background(),
		`SELECT max(at) FROM cowork_changes WHERE node_id = $1 AND version = $2`, id, version).Scan(&at))
	return at
}

// TestCoworkHistory_APageInTheTrashThenStaysThere holds that a revert
// brings back only what went to the trash after the moment it goes back
// to: a page that was in the trash then, by its own trip or by that of
// the page above it, is left as it is.
func TestCoworkHistory_APageInTheTrashThenStaysThere(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "trashed")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	top := l.make(t, "Top", "", "top\n")
	alone, above := l.make(t, "Alone", top.ID, "alone\n"), l.make(t, "Above", top.ID, "above\n")
	under := l.make(t, "Under", above.ID, "under\n")
	later := l.make(t, "Later", top.ID, "later\n")
	for _, id := range []string{alone.ID, above.ID} {
		_, err := l.store.TrashNode(ctx, l.w.org, bob, id, nil)
		require.NoError(t, err)
	}
	then := l.write(t, ada, top.ID, "top at t\n")
	named, err := l.store.NameVersion(ctx, l.w.org, top.ID, "", then.Version, "t")
	require.NoError(t, err)

	// Since: they come back, two are written, and all but one go again.
	for _, id := range []string{alone.ID, above.ID} {
		_, err := l.store.RestoreNode(ctx, l.w.org, bob, id, document.NodeRestore{})
		require.NoError(t, err)
	}
	l.write(t, bob, under.ID, "under, since\n")
	for _, id := range []string{alone.ID, later.ID} {
		_, err := l.store.TrashNode(ctx, l.w.org, bob, id, nil)
		require.NoError(t, err)
	}

	got, err := l.revert(t, ada, top.ID, document.Revert{Version: named.Version, Under: true})
	require.NoError(t, err)
	assert.Equal(t, []document.Reverted{{Page: later.ID, Outcome: document.RevertRestored}}, got)
	assert.NotNil(t, l.read(t, alone.ID).TrashedAt, "in the trash then and now")
	assert.Nil(t, l.read(t, above.ID).TrashedAt, "one brought back since is left where it is")
	assert.Equal(t, "under, since\n", l.read(t, under.ID).Body)
}

// TestCoworkHistory_APageTheCallerMayNotWriteKeepsWhatItHolds holds
// decision 4 of ADR-0380: a revert and a take-back that take a column
// away leave its value in a page under it the caller may not write, out
// of sight and in no version of its own (ADR-0373), one that would
// change such a page's own content changes nothing at all, and what
// decides who may write is compared again under the lock.
func TestCoworkHistory_APageTheCallerMayNotWriteKeepsWhatItHolds(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "granted")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	top := l.make(t, "Top", "", "top\n")
	kept, other := l.make(t, "Kept", top.ID, "kept\n"), l.make(t, "Other", top.ID, "other\n")
	bare := l.write(t, bob, top.ID, "top, bare\n")
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "size", Name: "Size", Kind: cowork.KindText}}
	size := func(id string) string { return string(l.read(t, id).Properties["size"]) }
	without := func(id string, under bool) document.Grant {
		g := l.grant(t, top.ID, under)
		delete(g.Pages, id)
		return g
	}
	for name, back := range map[string]func(since int) error{
		"a revert": func(since int) error {
			_, err := l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: since, Grant: without(kept.ID, false)})
			return err
		},
		"a revert of what is under it too": func(int) error {
			_, err := l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: bare.Version, Under: true, Grant: without(kept.ID, true)})
			return err
		},
		"a take-back": func(since int) error {
			_, _, err := l.store.TakeBack(ctx, l.w.org, bob, top.ID, "", document.TakeBack{Principal: bob, Since: since, Grant: without(kept.ID, false)})
			return err
		},
	} {
		since := l.read(t, top.ID).Version
		_, err := l.changeSheet(t, bob, top.ID, sheet, since)
		require.NoError(t, err, name)
		if size(kept.ID) == "" {
			l.set(t, ada, kept.ID, "size", "L")
		}
		l.set(t, ada, other.ID, "size", "M")
		was := l.read(t, kept.ID)
		require.NoError(t, back(since), name)
		assert.Empty(t, l.read(t, top.ID).SheetOf().Properties, "%s takes the column away", name)
		assert.Empty(t, size(other.ID), "%s takes the value of a page bob may write", name)
		assert.JSONEq(t, `"L"`, size(kept.ID), "%s leaves the other's", name)
		assert.Equal(t, was.Version, l.read(t, kept.ID).Version, "%s makes no version of it", name)
		assert.Empty(t, document.Shown(l.read(t, top.ID).Sheet, nil, l.read(t, kept.ID).Properties), name)
	}

	l.write(t, ada, kept.ID, "kept, changed\n")
	was := l.read(t, top.ID)
	_, err := l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: bare.Version, Under: true, Grant: without(kept.ID, true)})
	require.ErrorIs(t, err, document.ErrNotWritable)
	assert.NotContains(t, err.Error(), "Kept")
	assert.Equal(t, was.Version, l.read(t, top.ID).Version, "nothing went back")
	assert.Equal(t, "kept, changed\n", l.read(t, kept.ID).Body)
	_, err = l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: top.Version})
	require.ErrorIs(t, err, document.ErrGrant, "no grant is none")

	listed := true
	for name, change := range map[string]func() error{
		"a restriction under it": func() error {
			_, err := l.store.SetShares(ctx, l.w.org, ada, kept.ID, nil, &listed)
			return err
		},
		"a share under it": func() error {
			_, err := l.store.SetShares(ctx, l.w.org, ada, other.ID, []document.ShareDraft{{Recipient: bob, Role: document.RoleEdit}}, nil)
			return err
		},
		"a page moved in": func() error {
			_, err := l.store.MoveNode(ctx, l.w.org, ada, l.page.ID, document.NodeMove{Parent: top.ID})
			return err
		},
	} {
		g := l.grant(t, top.ID, false)
		require.NoError(t, change(), name)
		_, err = l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: top.Version, Grant: g})
		assert.ErrorIs(t, err, document.ErrGrant, name)
		_, _, err = l.store.TakeBack(ctx, l.w.org, bob, top.ID, "", document.TakeBack{Principal: bob, Since: top.Version, Grant: g})
		assert.ErrorIs(t, err, document.ErrGrant, name)
	}

	_, err = l.store.Revert(ctx, l.w.org, bob, top.ID, "", document.Revert{Version: top.Version, Grant: without(other.ID, false)})
	require.NoError(t, err, "one that would not change stops nothing")
	assert.Equal(t, "top\n", l.read(t, top.ID).Body)
}

// TestCoworkHistory_ARevertChangesNoListAndTakesPublicLinksBack holds a
// revert to ADR-0373: a page it puts in the trash goes off its public
// link, and the restriction and the shares of a page it changes stay.
func TestCoworkHistory_ARevertChangesNoListAndTakesPublicLinksBack(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "links")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	top := l.make(t, "Top", "", "top\n")
	old := l.make(t, "Old", top.ID, "old\n")
	bare := l.write(t, ada, top.ID, "top 2\n")
	since := l.make(t, "Since", top.ID, "since\n")
	link, err := l.store.Publish(ctx, l.w.org, ada, since.ID, nil)
	require.NoError(t, err)
	_, err = l.store.Published(ctx, link.Token)
	require.NoError(t, err)
	listed := true
	shares := []document.ShareDraft{{Recipient: ada, Role: document.RoleManage}, {Recipient: bob, Role: document.RoleView}}
	was, err := l.store.SetShares(ctx, l.w.org, ada, old.ID, shares, &listed)
	require.NoError(t, err)
	l.write(t, ada, old.ID, "old, changed\n")

	_, err = l.revert(t, ada, top.ID, document.Revert{Version: bare.Version, Under: true})
	require.NoError(t, err)
	assert.Equal(t, "old\n", l.read(t, old.ID).Body)
	assert.NotNil(t, l.read(t, since.ID).TrashedAt)
	_, err = l.store.Published(ctx, link.Token)
	assert.ErrorIs(t, err, document.ErrUnpublished)
	assert.Zero(t, countRows(t, l.w.pool, `SELECT count(*) FROM cowork_publications WHERE node_id = $1`, since.ID))
	now, err := l.store.Sharing(ctx, l.w.org, old.ID)
	require.NoError(t, err)
	assert.Equal(t, was, now)
}

// TestCoworkHistory_ABotsMemoryGoesBackInsideItsHome holds the store's
// reach (garam's ADR-0363 decision 10): the operations reach a page of
// the bot's memory by its home, not the home itself nor a page outside.
func TestCoworkHistory_ABotsMemoryGoesBackInsideItsHome(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "memory")
	ada, bot, stranger := l.w.owner.String(), l.bot(t), l.bot(t)
	was, now := "prefers mornings\n", "prefers evenings\n"
	page, err := l.store.Remember(ctx, l.w.org, bot, document.NodeDraft{Title: "Owner", Body: &was})
	require.NoError(t, err)
	_, err = l.store.ChangeMemory(ctx, l.w.org, bot, page.ID, document.NodeChange{Body: &now, Version: 1})
	require.NoError(t, err)
	name, home, err := l.store.MemoryOf(ctx, l.w.org, page.ID)
	require.NoError(t, err)
	assert.Equal(t, bot.Identifier, name)
	itself, _, err := l.store.MemoryOf(ctx, l.w.org, home)
	require.NoError(t, err)
	assert.Equal(t, bot.Identifier, itself)
	none, outside, err := l.store.MemoryOf(ctx, l.w.org, l.page.ID)
	require.NoError(t, err)
	assert.Empty(t, none+outside)
	theirs, err := l.store.Home(ctx, l.w.org, stranger)
	require.NoError(t, err)

	text := "x"
	all := func(id, reach string) map[string]error {
		out := map[string]error{}
		w, err := l.store.Writes(ctx, l.w.org, id, reach, true)
		out["writes"] = err
		g := document.Grant{Pages: map[string]bool{id: true}, Stamp: w.Stamp}
		_, _, out["blocks"] = l.store.Blocks(ctx, l.w.org, id, reach)
		_, _, out["edit"] = l.store.EditBlocks(ctx, l.w.org, ada, id, reach, false, []document.PageEdit{{Blocks: []document.BlockEdit{{Text: &text}}}})
		_, out["name"] = l.store.NameVersion(ctx, l.w.org, id, reach, 1, "first")
		_, _, out["take-back"] = l.store.TakeBack(ctx, l.w.org, ada, id, reach, document.TakeBack{Principal: ada, Since: 1, Grant: g})
		_, out["revert"] = l.store.Revert(ctx, l.w.org, ada, id, reach, document.Revert{Version: 1, Under: true, Grant: g})
		_, out["versions"] = l.store.Versions(ctx, l.w.org, id, reach)
		return out
	}
	for reach, id := range map[string]string{"": page.ID, theirs: page.ID, home: l.page.ID} {
		for op, err := range all(id, reach) {
			assert.ErrorIs(t, err, document.ErrUnknownNode, fmt.Sprintf("%s by reach %q", op, reach))
		}
	}
	for op, err := range all(home, home) {
		if op != "writes" && op != "versions" {
			assert.ErrorIs(t, err, document.ErrReserved, op)
		}
	}
	for op, err := range all(page.ID, home) {
		assert.NoError(t, err, op)
	}
	n, err := l.store.MemoryNode(ctx, l.w.org, bot, page.ID)
	require.NoError(t, err)
	assert.Equal(t, was, n.Body)
	assert.Equal(t, ada, n.Editor)

	later, err := l.store.Remember(ctx, l.w.org, bot, document.NodeDraft{Title: "Later", Parent: page.ID})
	require.NoError(t, err)
	w, err := l.store.Writes(ctx, l.w.org, page.ID, home, true)
	require.NoError(t, err)
	_, err = l.store.Revert(ctx, l.w.org, ada, page.ID, home, document.Revert{Version: 1, Under: true,
		Grant: document.Grant{Pages: map[string]bool{page.ID: true, later.ID: true}, Stamp: w.Stamp}})
	require.NoError(t, err)
	_, err = l.store.MemoryNode(ctx, l.w.org, bot, later.ID)
	require.ErrorIs(t, err, document.ErrUnknownNode, "a revert takes what was made since")
	trash, err := l.store.Trash(ctx, l.w.org)
	require.NoError(t, err)
	assert.Empty(t, trash, "a memory has no trash")
}

// TestCoworkHistory_ATakeBackMeetsAWriteMadeMeanwhile holds that what
// is made before the page is locked is made again where the page was
// written since, so no write is lost.
func TestCoworkHistory_ATakeBackMeetsAWriteMadeMeanwhile(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "meanwhile")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	since := l.write(t, ada, id, "start\n").Version
	l.write(t, bob, id, "start\nBOB\n")
	grant := l.grant(t, id, false)

	// The take-back waits for the organization's moves once it has made
	// what undoes bob's changes, and the page is written then.
	held, err := l.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = held.Rollback(ctx) }()
	_, err = held.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, l.w.org.String())
	require.NoError(t, err)
	taken := make(chan error, 1)
	go func() {
		_, _, err := l.store.TakeBack(ctx, l.w.org, ada, id, "", document.TakeBack{Principal: bob, Since: since, Grant: grant})
		taken <- err
	}()
	require.Eventually(t, func() bool {
		return countRows(t, l.w.pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) > 0
	}, 10*time.Second, 10*time.Millisecond)
	l.write(t, bob, id, "start\nBOB\nBOB AGAIN\n")
	l.write(t, ada, id, "start\nBOB\nBOB AGAIN\nADA\n")
	require.NoError(t, held.Commit(ctx))
	require.NoError(t, <-taken)
	assert.Equal(t, "start\nADA\n", l.read(t, id).Body)
}
