package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// liveBot is a registered bot of the world's organization, ada its
// owner.
func (l liveWorld) bot(t *testing.T) grn.GRN {
	t.Helper()
	ctx := context.Background()
	b, err := l.w.store.Request(ctx, l.w.org, l.w.owner, offer)
	require.NoError(t, err)
	_, err = l.w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	return b.GRN
}

func (l liveWorld) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := l.w.pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err)
}

// age makes what was written to the page look older: its open version
// by d, and its updates so that a bot may write again.
func (l liveWorld) age(t *testing.T, id string, d time.Duration) {
	t.Helper()
	l.exec(t, `UPDATE cowork_node_versions SET opened_at = opened_at - $2::interval WHERE node_id = $1::uuid`, id, d.String())
	l.exec(t, `UPDATE cowork_live_updates SET at = at - $2::interval WHERE node_id = $1::uuid`, id, d.String())
}

func (l liveWorld) read(t *testing.T, id string) document.Node {
	t.Helper()
	n, err := l.store.Node(context.Background(), l.w.org, id)
	require.NoError(t, err)
	return n
}

func (l liveWorld) versions(t *testing.T, id string) []document.NodeVersion {
	t.Helper()
	v, err := l.store.Versions(context.Background(), l.w.org, id, "")
	require.NoError(t, err)
	return v
}

func (l liveWorld) make(t *testing.T, title, parent, body string) document.Node {
	t.Helper()
	n, err := l.store.CreateNode(context.Background(), l.w.org, l.w.owner.String(),
		document.NodeDraft{Title: title, Kind: document.NodePage, Parent: parent, Body: text(body)})
	require.NoError(t, err)
	return n
}

// write replaces a page's body as who, over its latest version.
func (l liveWorld) write(t *testing.T, who, id, body string) document.Node {
	t.Helper()
	n, err := l.store.ChangeNode(context.Background(), l.w.org, who, id, document.NodeChange{Body: &body, Version: l.read(t, id).Version})
	require.NoError(t, err)
	return n
}

// changeSheet replaces a page's sheet as who, who may write every page
// under it.
func (l liveWorld) changeSheet(t *testing.T, who, id string, sheet cowork.Sheet, version int) (document.Node, error) {
	t.Helper()
	ctx := context.Background()
	under, err := l.store.Unfitted(ctx, l.w.org, id, func(*cowork.Sheet) cowork.Sheet { return sheet })
	require.NoError(t, err)
	return l.store.ChangeSheet(ctx, l.w.org, who, id, sheet, version, under)
}

func (l liveWorld) set(t *testing.T, who, id, property, value string) document.Node {
	t.Helper()
	raw := json.RawMessage(`"` + value + `"`)
	if value == "" {
		raw = json.RawMessage("null")
	}
	n, err := l.store.SetProperties(context.Background(), l.w.org, who, id, 0, map[string]json.RawMessage{property: raw})
	require.NoError(t, err)
	return n
}

// blockIDs are a page's block IDs by what the blocks say.
func (l liveWorld) blockIDs(t *testing.T, id string) map[string]string {
	t.Helper()
	_, blocks, err := l.store.Blocks(context.Background(), l.w.org, id, "")
	require.NoError(t, err)
	out := map[string]string{}
	for _, b := range blocks {
		out[b.Text] = b.ID
	}
	return out
}

func (l liveWorld) editBlock(t *testing.T, who string, bot bool, id, block, was, now string) (document.EditAnswer, time.Duration) {
	t.Helper()
	answers, wait, err := l.store.EditBlocks(context.Background(), l.w.org, who, id, "", bot,
		[]document.PageEdit{{Blocks: []document.BlockEdit{{Block: block, Was: &was, Text: &now}}}})
	require.NoError(t, err)
	if wait > 0 {
		return document.EditAnswer{}, wait
	}
	return answers[0], 0
}

// grant lets a call change every page it may.
func (l liveWorld) grant(t *testing.T, id string, under bool) document.Grant {
	t.Helper()
	w, err := l.store.Writes(context.Background(), l.w.org, id, "", under)
	require.NoError(t, err)
	g := document.Grant{Pages: map[string]bool{}, Stamp: w.Stamp}
	for _, p := range w.Pages {
		g.Pages[p] = true
	}
	return g
}

func (l liveWorld) revert(t *testing.T, who, id string, to document.Revert) ([]document.Reverted, error) {
	t.Helper()
	to.Grant = l.grant(t, id, to.Under)
	out, err := l.store.Revert(context.Background(), l.w.org, who, id, "", to)
	if backTo(&to.Grant, err) {
		return l.store.Revert(context.Background(), l.w.org, who, id, "", to)
	}
	return out, err
}

func (l liveWorld) takeBack(t *testing.T, who, id string, of document.TakeBack) (int, []string, error) {
	t.Helper()
	of.Grant = l.grant(t, id, false)
	version, kept, err := l.store.TakeBack(context.Background(), l.w.org, who, id, "", of)
	if backTo(&of.Grant, err) {
		return l.store.TakeBack(context.Background(), l.w.org, who, id, "", of)
	}
	return version, kept, err
}

// backTo answers g for the tasks err was not asked about, each to
// somebody who writes its page already.
func backTo(g *document.Grant, err error) bool {
	var unasked *document.UnaskedError
	if !errors.As(err, &unasked) {
		return false
	}
	g.Tasks = map[string]document.GivenBack{}
	for page, to := range unasked.To {
		g.Tasks[page] = document.GivenBack{To: to}
	}
	return true
}

func textOf(t *testing.T, d document.LiveDoc) string {
	t.Helper()
	s, err := d.Text()
	require.NoError(t, err)
	return s
}

// nextUpdate is the next update on a stream, past the marks and the
// pages it tells of.
func nextUpdate(t *testing.T, events <-chan document.LiveEvent) document.LiveEvent {
	t.Helper()
	for {
		if e := next(t, events); e.Update != nil {
			return e
		}
	}
}

// TestCoworkVersions_ABotsEditARevertAndATakeBackReachAnOpenEditorWhoseUnsentTextStands
// holds ADR-0356 decision 13 for whoever has the page open: what a bot
// edits, a revert and a take-back each arrive as an update on the
// stream of another process, and what the person typed meanwhile and
// had not sent is still there, on both sides, once it is.
func TestCoworkVersions_ABotsEditARevertAndATakeBackReachAnOpenEditorWhoseUnsentTextStands(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "openeditor")
	ada, bob, bot := l.w.owner.String(), l.w.sender.String(), l.bot(t).String()
	id := l.page.ID // "one\n\ntwo\n"
	person := l.editor(t)
	events, stop := l.feed.Follow(ctx, id)
	defer stop()

	type step struct {
		name string
		do   func()
		want string
	}
	typed := 0
	for _, s := range []step{
		{"a bot's edit", func() {
			ids := l.blockIDs(t, id)
			answer, _ := l.editBlock(t, bot, true, id, ids["two"], "two", "TWO")
			require.True(t, answer.Applied(), "%+v", answer)
		}, "one\n\nTWO\n"},
		{"a take-back of the bot's changes", func() {
			version, kept, err := l.takeBack(t, bob, id, document.TakeBack{Principal: bot, Since: 1})
			require.NoError(t, err)
			assert.NotZero(t, version)
			assert.Empty(t, kept)
		}, "one\n\ntwo\n"},
		{"a revert to the first version", func() {
			l.write(t, bob, id, l.read(t, id).Body+"three\n")
			person2 := nextUpdate(t, events)
			require.NoError(t, person.Apply(person2.Update))
			_, err := l.revert(t, bob, id, document.Revert{Version: 1})
			require.NoError(t, err)
		}, "one\n\ntwo\n"},
	} {
		// The person types at the end of the first line and has not sent it
		// when the change is made.
		typed++
		word := fmt.Sprintf(" ada%d", typed)
		unsent, err := person.Edit([]document.Op{{Retain: len("one")}, {Insert: word}})
		require.NoError(t, err, s.name)
		s.do()
		require.NoError(t, person.Apply(nextUpdate(t, events).Update), s.name)
		assert.Equal(t, "one"+word+strings.TrimPrefix(s.want, "one"), textOf(t, person), "%s arrives and what was typed stands", s.name)

		pushed, err := l.store.PushLive(ctx, l.w.org, ada, id, unsent)
		require.NoError(t, err, s.name)
		assert.Equal(t, textOf(t, person), pushed.Node.Body, "%s: both sides hold the same", s.name)
		nextUpdate(t, events)
		// The typed word goes again, so each step begins as the first did.
		gone, err := person.Edit([]document.Op{{Retain: len("one")}, {Delete: len(word)}})
		require.NoError(t, err)
		_, err = l.store.PushLive(ctx, l.w.org, ada, id, gone)
		require.NoError(t, err)
		nextUpdate(t, events)
	}
}

func TestCoworkVersions_BlocksAreTheSameOnEveryReadAndAcrossWrites(t *testing.T) {
	l := newLiveWorld(t, "blockids")
	ada, id := l.w.owner.String(), l.page.ID
	first := l.blockIDs(t, id)
	assert.Equal(t, first, l.blockIDs(t, id))
	assert.Equal(t, document.FirstBlock, first["one"])

	l.write(t, ada, id, "zero\none\n\ntwo here\n")
	assert.Equal(t, first["two"], l.blockIDs(t, id)["two here"], "a line written whole again is the same block")
	l.age(t, id, time.Hour)
	before := l.blockIDs(t, id)
	l.exec(t, `DELETE FROM cowork_block_marks`)
	assert.Equal(t, before, l.blockIDs(t, id), "a fold after ten minutes renames none")
	var kept int
	require.NoError(t, l.w.pool.QueryRow(context.Background(), `SELECT count(*) FROM cowork_live_updates WHERE node_id = $1::uuid`, id).Scan(&kept))
	assert.Equal(t, 1, kept, "a fold keeps the updates")

	file, err := l.store.CreateNode(context.Background(), l.w.org, ada, document.NodeDraft{Title: "f.txt", Kind: document.NodeFile})
	require.NoError(t, err)
	_, _, err = l.store.Blocks(context.Background(), l.w.org, file.ID, "")
	assert.ErrorIs(t, err, document.ErrNoBlocks)
}

// TestCoworkVersions_AnAutomaticVersionClosesAfterFiveMinutesOrFiftyBlocks
// holds the two bounds, whose changes a version names, and that every
// number between is read and named as the page stood at it.
func TestCoworkVersions_AnAutomaticVersionClosesAfterFiveMinutesOrFiftyBlocks(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "autoversion")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	numbers := func() []int {
		out := []int{}
		for _, v := range l.versions(t, id) {
			out = append(out, v.Version)
		}
		return out
	}

	l.write(t, ada, id, "a\n")
	l.set(t, bob, id, "status", "doing")
	l.write(t, bob, id, "a\nb\n")
	assert.Equal(t, []int{4, 1}, numbers(), "three changes within five minutes are one version")
	assert.Equal(t, []string{ada, bob}, l.versions(t, id)[0].Authors)
	assert.Equal(t, "edit", l.versions(t, id)[0].Kind)

	// Each change taken in is still a version to read, and to name.
	second, err := l.store.Version(ctx, l.w.org, id, "", 2)
	require.NoError(t, err)
	assert.Equal(t, "a\n", second.Body)
	assert.Empty(t, second.Properties)
	assert.Equal(t, ada, second.Editor)
	named, err := l.store.NameVersion(ctx, l.w.org, id, "", 2, " Draft ")
	require.NoError(t, err)
	assert.Equal(t, "Draft", named.Name)
	assert.Equal(t, []int{4, 2, 1}, numbers())
	assert.Equal(t, []string{bob}, l.versions(t, id)[0].Authors, "the version after it holds the changes since")
	_, err = l.store.NameVersion(ctx, l.w.org, id, "", 9, "x")
	assert.ErrorIs(t, err, document.ErrVersion)

	// A named version takes nothing more in.
	_, err = l.store.NameVersion(ctx, l.w.org, id, "", 4, "Before the run")
	require.NoError(t, err)
	l.write(t, ada, id, "a\nb\nc\n")
	assert.Equal(t, []int{5, 4, 2, 1}, numbers())

	l.age(t, id, document.VersionLasts)
	l.write(t, ada, id, "a\nb\nc\nd\n")
	assert.Equal(t, []int{6, 5, 4, 2, 1}, numbers(), "five minutes after it opened it is closed")

	lines := strings.Repeat("line\n", document.VersionBlocks-1)
	l.write(t, ada, id, "a\nb\nc\nd\n"+lines)
	assert.Equal(t, []int{7, 5, 4, 2, 1}, numbers())
	l.write(t, ada, id, "a\nb\nc\nd\n"+lines+"last\n")
	assert.Equal(t, []int{8, 7, 5, 4, 2, 1}, numbers(), "fifty blocks changed close it")

	unnamed, err := l.store.NameVersion(ctx, l.w.org, id, "", 4, "")
	require.NoError(t, err)
	assert.Empty(t, unnamed.Name)
}

// TestCoworkVersions_EveryChangeOfAStatusIsKeptOnItsOwn holds that who
// changed a status, when, why and from what stay one row for each
// change, whatever automatic versions and folds do to the rest.
func TestCoworkVersions_EveryChangeOfAStatusIsKeptOnItsOwn(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "statuslog")
	ada, bob, id := l.w.owner.String(), l.w.sender.String(), l.page.ID
	for i, s := range []string{"planned", "doing", "review", "doing", "done"} {
		l.set(t, []string{ada, bob}[i%2], id, "status", s)
		l.write(t, ada, id, fmt.Sprintf("body %d\n", i))
	}
	_, _, err := l.takeBack(t, bob, id, document.TakeBack{Principal: ada, Since: 9, Note: "too soon"})
	require.NoError(t, err)
	l.age(t, id, time.Hour)
	_, err = l.store.JoinLive(ctx, l.w.org, id) // folds the updates
	require.NoError(t, err)
	l.write(t, bob, id, "after\n")
	l.set(t, bob, id, "status", "waiting")
	require.Less(t, len(l.versions(t, id)), 8, "the versions were taken together")

	require.NoError(t, l.store.Unseal(ctx), "what a change took is read in plaintext")
	rows, err := l.w.pool.Query(ctx, `
		SELECT by_grn, coalesce(convert_from(note, 'UTF8'), ''), convert_from(was, 'UTF8')::jsonb -> 'properties' ->> 'status', at
		FROM cowork_changes WHERE node_id = $1::uuid AND was IS NOT NULL
		  AND convert_from(was, 'UTF8')::jsonb -> 'properties' ? 'status' ORDER BY seq`, id)
	require.NoError(t, err)
	defer rows.Close()
	type entry struct{ by, note, was string }
	var got []entry
	last := time.Time{}
	for rows.Next() {
		var e entry
		var was *string
		var at time.Time
		require.NoError(t, rows.Scan(&e.by, &e.note, &was, &at))
		if was != nil {
			e.was = *was
		}
		assert.False(t, at.Before(last))
		last = at
		got = append(got, e)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []entry{
		{ada, "", ""}, {bob, "", "planned"}, {ada, "", "doing"}, {bob, "", "review"}, {ada, "", "doing"},
		{bob, "too soon", "done"}, {bob, "", "doing"},
	}, got)
}

// TestCoworkVersions_AVersionSaysWhoAndWhatFor holds the causes a
// version lists.
func TestCoworkVersions_AVersionSaysWhoAndWhatFor(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "causes")
	ada, bot, id := l.w.owner.String(), l.bot(t).String(), l.page.ID
	item := l.make(t, "Ship", "", "")
	x := "x"
	answers, _, err := l.store.EditBlocks(ctx, l.w.org, bot, id, "", true, []document.PageEdit{
		{Blocks: []document.BlockEdit{{Text: &x}}, Why: document.Cause{Kind: document.CauseItem, Page: item.ID, Note: "first"}},
		{Blocks: []document.BlockEdit{{Text: &x}}, Why: document.Cause{Note: "second"}},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, answers[0].Version)
	assert.Equal(t, 2, answers[1].Version, "written together they are one version")
	v := l.versions(t, id)[0]
	assert.Equal(t, []string{bot}, v.Authors)
	require.Len(t, v.Causes, 2)
	assert.Equal(t, document.Cause{Kind: document.CauseItem, Page: item.ID, Note: "first"}, v.Causes[0].Why)
	assert.Equal(t, document.Cause{Note: "second"}, v.Causes[1].Why)

	_, err = l.revert(t, ada, id, document.Revert{Version: 1, Note: "wrong page"})
	require.NoError(t, err)
	v = l.versions(t, id)[0]
	assert.Equal(t, "revert", v.Kind)
	require.Len(t, v.Causes, 1)
	assert.Equal(t, document.Cause{Kind: document.CauseRevert, Version: 1, Note: "wrong page"}, v.Causes[0].Why)
	assert.Equal(t, 3, l.read(t, id).Version, "a revert is a new version, and what it took back is still there")
	taken, err := l.store.Version(ctx, l.w.org, id, "", 2)
	require.NoError(t, err)
	assert.Equal(t, "x\nx\none\n\ntwo\n", taken.Body)
}

// TestCoworkVersions_ARevertTakesAPageAndWhatIsUnderItBack holds
// decision 13's restoring: the page and those that stood under it go
// back to the version's moment, what was made since goes to the trash,
// what was trashed since comes back, and what moved in or out stays.
func TestCoworkVersions_ARevertTakesAPageAndWhatIsUnderItBack(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "subtree")
	ada, bob := l.w.owner.String(), l.w.sender.String()
	top := l.make(t, "Top", "", "top\n")
	kept := l.make(t, "Kept", top.ID, "kept\n")
	deep := l.make(t, "Deep", kept.ID, "deep\n")
	gone := l.make(t, "Gone", top.ID, "gone\n")
	out := l.make(t, "Out", top.ID, "out\n")
	in := l.make(t, "In", "", "in\n")
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "size", Name: "Size", Kind: cowork.KindText}}
	top, err := l.changeSheet(t, ada, top.ID, sheet, top.Version)
	require.NoError(t, err)
	l.set(t, ada, kept.ID, "size", "L")
	named, err := l.store.NameVersion(ctx, l.w.org, top.ID, "", l.write(t, ada, top.ID, "top at v\n").Version, "v")
	require.NoError(t, err)

	// Since: the content of three pages, the sheet, and the tree.
	l.write(t, bob, top.ID, "top changed\n")
	l.write(t, bob, deep.ID, "deep changed\n")
	bare := cowork.NewSheet()
	_, err = l.changeSheet(t, bob, top.ID, bare, l.read(t, top.ID).Version)
	require.NoError(t, err)
	assert.NotContains(t, l.read(t, kept.ID).Properties, "size", "the sheet change dropped the value")
	l.write(t, bob, gone.ID, "gone changed\n")
	_, err = l.store.TrashNode(ctx, l.w.org, bob, gone.ID, nil)
	require.NoError(t, err)
	_, err = l.store.MoveNode(ctx, l.w.org, bob, out.ID, document.NodeMove{})
	require.NoError(t, err)
	l.write(t, bob, out.ID, "out changed\n")
	_, err = l.store.MoveNode(ctx, l.w.org, bob, in.ID, document.NodeMove{Parent: top.ID})
	require.NoError(t, err)
	l.write(t, bob, in.ID, "in changed\n")
	made := l.make(t, "Made", kept.ID, "made\n")
	underIn := l.make(t, "Under in", in.ID, "x\n")

	got, err := l.revert(t, ada, top.ID, document.Revert{Version: named.Version, Under: true})
	require.NoError(t, err)
	outcomes := map[string]document.RevertOutcome{}
	for _, p := range got {
		outcomes[p.Page] = p.Outcome
	}
	require.Equal(t, top.ID, got[0].Page, "the page itself first")
	assert.Equal(t, map[string]document.RevertOutcome{
		top.ID: document.RevertChanged, kept.ID: document.RevertChanged, deep.ID: document.RevertChanged,
		gone.ID: document.RevertRestored, made.ID: document.RevertTrashed,
	}, outcomes)

	assert.Equal(t, "top at v\n", l.read(t, top.ID).Body)
	require.NotNil(t, l.read(t, top.ID).Sheet)
	assert.Len(t, l.read(t, top.ID).Sheet.Properties, 1)
	assert.JSONEq(t, `"L"`, string(l.read(t, kept.ID).Properties["size"]), "read by the sheet that came back")
	assert.Equal(t, "deep\n", l.read(t, deep.ID).Body)
	assert.Nil(t, l.read(t, gone.ID).TrashedAt)
	assert.Equal(t, "gone\n", l.read(t, gone.ID).Body)
	assert.NotNil(t, l.read(t, made.ID).TrashedAt)
	assert.Empty(t, l.read(t, out.ID).Parent)
	assert.Equal(t, "out changed\n", l.read(t, out.ID).Body)
	assert.Equal(t, top.ID, l.read(t, in.ID).Parent)
	assert.Equal(t, "in changed\n", l.read(t, in.ID).Body)
	assert.Nil(t, l.read(t, underIn.ID).TrashedAt)

	again, err := l.revert(t, ada, top.ID, document.Revert{Version: named.Version, Under: true})
	require.NoError(t, err)
	assert.Empty(t, again, "there is nothing left to take back")

	// The revert is itself taken back, by the moment before it.
	back := l.versions(t, top.ID)[1].At
	got, err = l.revert(t, ada, top.ID, document.Revert{At: back})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "top changed\n", l.read(t, top.ID).Body)
	_, err = l.revert(t, ada, top.ID, document.Revert{At: top.CreatedAt.Add(-time.Hour)})
	assert.ErrorIs(t, err, document.ErrRevert)
}

// TestCoworkVersions_TakingOnePrincipalBackLeavesTheOthers holds the
// take-back over a fold and over versions taken together.
func TestCoworkVersions_TakingOnePrincipalBackLeavesTheOthers(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "takeback")
	ada, bot, id := l.w.owner.String(), l.bot(t).String(), l.page.ID
	since := l.write(t, ada, id, "one\ntwo\nthree\n").Version
	l.write(t, bot, id, "one\nBOT\nthree\nbot four\n")
	l.set(t, bot, id, "status", "doing")
	title := "Bot's"
	_, err := l.store.ChangeNode(ctx, l.w.org, bot, id, document.NodeChange{Title: &title, Version: l.read(t, id).Version})
	require.NoError(t, err)
	l.age(t, id, time.Hour)
	l.write(t, ada, id, "one, says ada\nBOT\nthree\nbot four\n")
	title = "Ada's"
	_, err = l.store.ChangeNode(ctx, l.w.org, ada, id, document.NodeChange{Title: &title, Version: l.read(t, id).Version})
	require.NoError(t, err)

	version, kept, err := l.takeBack(t, ada, id, document.TakeBack{Principal: bot, Since: since, Note: "undo"})
	require.NoError(t, err)
	n := l.read(t, id)
	assert.Equal(t, n.Version, version)
	assert.Equal(t, "one, says ada\ntwo\nthree\n", n.Body)
	assert.Equal(t, "Ada's", n.Title)
	assert.NotContains(t, n.Properties, "status")
	assert.Equal(t, []string{"title"}, kept)
	v := l.versions(t, id)[0]
	assert.Equal(t, "takeBack", v.Kind)
	require.Len(t, v.Causes, 1)
	assert.Equal(t, document.Cause{Kind: document.CauseTakeBack, Version: since, Principal: bot, Note: "undo"}, v.Causes[0].Why)

	version, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: l.w.sender.String(), Since: since})
	require.NoError(t, err)
	assert.Zero(t, version, "a principal who changed nothing")

	// A page changed before each change was kept has no history to
	// replay there.
	l.exec(t, `DELETE FROM cowork_changes WHERE node_id = $1::uuid AND version = $2`, id, n.Version)
	_, _, err = l.takeBack(t, ada, id, document.TakeBack{Principal: bot, Since: since})
	assert.ErrorIs(t, err, document.ErrHistory)
}

// TestCoworkVersions_ABotsWritesAreMarkedSpacedAndCounted holds the
// bounds of a bot's writing.
func TestCoworkVersions_ABotsWritesAreMarkedSpacedAndCounted(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "botwrites")
	first, second, id := l.bot(t).String(), l.bot(t).String(), l.page.ID
	ids := l.blockIDs(t, id)
	events, stop := l.feed.Follow(ctx, id)
	defer stop()

	answer, _ := l.editBlock(t, first, true, id, ids["two"], "two", "TWO")
	require.True(t, answer.Applied())
	nextUpdate(t, events)
	mark := next(t, events)
	require.NotNil(t, mark.Writing, "whoever has the page open is told")
	assert.Equal(t, first, mark.Writing.By)
	assert.Equal(t, []string{ids["two"]}, mark.Writing.Blocks)
	assert.WithinDuration(t, time.Now().Add(document.WritingFor), mark.Writing.Until, 10*time.Second)

	answer, _ = l.editBlock(t, second, true, id, ids["two"], "TWO", "2")
	assert.Equal(t, document.RetryWriting, answer.Reason)
	assert.WithinDuration(t, mark.Writing.Until, answer.RetryAt, time.Second)
	answer, _ = l.editBlock(t, l.w.owner.String(), false, id, ids["two"], "TWO", "Two")
	assert.True(t, answer.Applied(), "a person is never refused")

	_, wait := l.editBlock(t, first, true, id, ids["two"], "Two", "2")
	assert.Greater(t, wait, time.Duration(0), "its next write waits until two seconds after the last")
	assert.LessOrEqual(t, wait, document.BotWriteEvery)
	l.age(t, id, document.BotWriteEvery)
	answer, wait = l.editBlock(t, first, true, id, ids["two"], "Two", "2")
	assert.Zero(t, wait)
	assert.True(t, answer.Applied(), "its own mark does not stop it")

	l.exec(t, `UPDATE cowork_block_marks SET until = now() - interval '1 second'`)
	answer, _ = l.editBlock(t, second, true, id, ids["two"], "2", "II")
	assert.True(t, answer.Applied(), "a mark that ended stops nobody")

	l.exec(t, `DELETE FROM cowork_bot_writes`)
	for range document.BotWritesPerMinute {
		require.NoError(t, l.store.AdmitBotWrite(ctx, l.w.org, first))
	}
	assert.ErrorIs(t, l.store.AdmitBotWrite(ctx, l.w.org, first), document.ErrBotWrites)
	require.NoError(t, l.store.AdmitBotWrite(ctx, l.w.org, second), "each bot has its own")
	l.age(t, id, document.BotWriteEvery)
	was, now := "II", "3"
	_, _, err := l.store.EditBlocks(ctx, l.w.org, first, id, "", true, []document.PageEdit{{Blocks: []document.BlockEdit{{Block: ids["two"], Was: &was, Text: &now}}}})
	assert.ErrorIs(t, err, document.ErrBotWrites, "an edit by blocks is one of them")
	l.exec(t, `UPDATE cowork_bot_writes SET at = ARRAY(SELECT t - interval '1 minute' FROM unnest(at) t)`)
	assert.NoError(t, l.store.AdmitBotWrite(ctx, l.w.org, first))
}

// TestCoworkVersions_WhatABotSendsTogetherIsOneWrite holds the batching
// over the real store and clock.
func TestCoworkVersions_WhatABotSendsTogetherIsOneWrite(t *testing.T) {
	l := newLiveWorld(t, "batch")
	bot, id := l.bot(t).String(), l.page.ID
	b := document.NewBatcher(l.store)
	const sent = 8
	versions := make(chan int, sent)
	for i := range sent {
		go func() {
			line := fmt.Sprintf("line %d", i)
			a, err := b.Edit(context.Background(), l.w.org, bot, id, "", document.PageEdit{Blocks: []document.BlockEdit{{Text: &line}}})
			assert.NoError(t, err)
			versions <- a.Version
		}()
	}
	distinct := map[int]bool{}
	for range sent {
		distinct[<-versions] = true
	}
	assert.LessOrEqual(t, len(distinct), 2, "the first at once, and the rest together")
	for i := range sent {
		assert.Contains(t, l.read(t, id).Body, fmt.Sprintf("line %d", i))
	}
}

// TestCoworkVersions_AChangeTellsThePeopleItCallsOnOncePerPage holds
// the notices: one for a page and person, the latest, from a bot or
// from another person, never from oneself, and none of a page in the
// trash.
func TestCoworkVersions_AChangeTellsThePeopleItCallsOnOncePerPage(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "notices")
	ada, bob, bot, id := l.w.owner, l.w.sender, l.bot(t).String(), l.page.ID
	told := func(who grn.GRN) []string {
		notices, err := l.store.Notices(ctx, document.NoticeQuery{Who: who, Max: 10})
		require.NoError(t, err)
		out := []string{}
		for _, n := range notices {
			assert.Equal(t, l.w.org, n.Org)
			assert.NotEmpty(t, n.ByName)
			out = append(out, n.Title+" "+string(n.Kind)+" "+n.By)
		}
		return out
	}

	l.write(t, bot, id, "for [@Bob](person:"+bob.String()+")\n")
	assert.Equal(t, []string{"Plan mentioned " + bot}, told(bob))
	assert.Empty(t, told(ada))
	l.set(t, ada.String(), id, "assignee", bob.String())
	assert.Equal(t, []string{"Plan assigned " + ada.String()}, told(bob), "another person's change takes the bot's place")

	l.set(t, bob.String(), id, "status", "review")
	assert.Len(t, told(bob), 1)
	assert.Contains(t, told(bob)[0], "assigned", "nobody is told of what they did themselves")
	l.set(t, bob.String(), id, "status", "doing")
	l.set(t, bot, id, "status", "review")
	assert.Equal(t, []string{"Plan review " + bot}, told(ada), "whoever it waits on, who is the owner of the bot that put it there too")
	assert.Equal(t, []string{"Plan assigned " + ada.String()}, told(bob), "it waits on whoever gave it, not on its assignee")

	other := l.make(t, "Other", "", "[@Ada](person:"+ada.String()+")")
	assert.Len(t, told(ada), 1, "her own page tells her nothing")
	l.set(t, bob.String(), other.ID, "assignee", ada.String())
	require.Equal(t, []string{"Other assigned " + bob.String(), "Plan review " + bot}, told(ada))
	first, err := l.store.Notices(ctx, document.NoticeQuery{Who: ada, Max: 1})
	require.NoError(t, err)
	rest, err := l.store.Notices(ctx, document.NoticeQuery{Who: ada, After: document.Cursor{At: first[0].At, ID: first[0].ID}, Max: 10})
	require.NoError(t, err)
	require.Len(t, rest, 1)
	assert.Equal(t, "Plan", rest[0].Title)

	_, err = l.store.TrashNode(ctx, l.w.org, bob.String(), id, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"Other assigned " + bob.String()}, told(ada))

	botGRN, err := grn.Parse(bot)
	require.NoError(t, err)
	body := "remember [@Bob](person:" + bob.String() + ")"
	_, err = l.store.Remember(ctx, l.w.org, botGRN, document.NodeDraft{Title: "m", Body: &body})
	require.NoError(t, err)
	assert.Empty(t, told(bob), "a bot's memory calls on nobody")
	assert.Equal(t, registration.ServiceType, botGRN.ServiceType)
}

// TestCoworkVersions_AStreamTellsOfAChildAndOfAPageOwnFields holds the
// event that has an open view read its rows again.
func TestCoworkVersions_AStreamTellsOfAChildAndOfAPageOwnFields(t *testing.T) {
	ctx := context.Background()
	l := newLiveWorld(t, "pageevent")
	ada := l.w.owner.String()
	events, stop := l.feed.Follow(ctx, l.page.ID)
	defer stop()
	child := l.make(t, "Child", l.page.ID, "x")
	assert.Equal(t, &document.PageChange{ID: child.ID, Version: 1}, next(t, events).Page)
	l.set(t, ada, child.ID, "status", "doing")
	assert.Equal(t, &document.PageChange{ID: child.ID, Version: 2}, next(t, events).Page)
	l.write(t, ada, child.ID, "only its body")
	l.set(t, ada, l.page.ID, "status", "doing")
	assert.Equal(t, &document.PageChange{ID: l.page.ID, Version: 2}, next(t, events).Page, "a child's body is its own stream's")
}
