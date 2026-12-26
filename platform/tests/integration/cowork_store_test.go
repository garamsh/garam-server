package integration_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/cowork"
)

func text(s string) *string { return &s }

// value is a property value as the store keeps it.
func value(t testing.TB, v cowork.Value) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func titles(pages []document.Node) []string {
	out := make([]string, 0, len(pages))
	for _, p := range pages {
		out = append(out, p.Title)
	}
	return out
}

// TestCoworkStore_PagesTrashVersionsAndFilesHoldAgainstTheSchema holds
// ADR-0356 against the schema: every page has a parent and a position,
// a move or an insert after a sibling reorders, the trash marks a page
// and everything under it and restores it, every change is a version,
// a file page keeps one file, and the tree, the pins and the usage keep
// to their scope.
func TestCoworkStore_PagesTrashVersionsAndFilesHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkflow")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).WithFiles(filesIn(memory.New()))
	ada, bob := w.owner.String(), w.sender.String()

	top, err := store.Children(ctx, w.org, "", document.Without{}, document.Cursor{}, document.ChildrenPerPage)
	require.NoError(t, err)
	require.Len(t, top, 1, "the bots' memory is made on first use")
	assert.Equal(t, document.ReservedMemory, top[0].Reserved)
	memory := top[0]
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: memory.ID, Title: "Mine"})
	assert.Error(t, err, "nobody makes a page under the bots' memory")

	work, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Work", Body: text("plans\n")})
	require.NoError(t, err)
	assert.Equal(t, document.NodePage, work.Kind, "a page is the default kind")
	assert.Equal(t, 1, work.Version)
	assert.NotEmpty(t, work.Position)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: strings.Repeat("x", 101)})
	assert.ErrorIs(t, err, cowork.ErrTitle)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "no-such-page", Title: "Lost"})
	assert.ErrorIs(t, err, document.ErrUnknownParent)

	one, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: work.ID, Title: "One", Body: text("- [ ] done?\n")})
	require.NoError(t, err)
	two, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: work.ID, Title: "Two"})
	require.NoError(t, err)
	first, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: work.ID, Title: "First", After: ""})
	require.NoError(t, err)
	kids, err := store.AllChildren(ctx, w.org, work.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"First", "Two", "One"}, titles(kids), "a new page goes first where it names no sibling")

	moved, err := store.MoveNode(ctx, w.org, ada, first.ID, document.NodeMove{Parent: work.ID, After: one.ID})
	require.NoError(t, err)
	assert.Equal(t, work.ID, moved.Parent)
	kids, err = store.AllChildren(ctx, w.org, work.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Two", "One", "First"}, titles(kids), "a page goes after the sibling it names")
	_, err = store.MoveNode(ctx, w.org, ada, first.ID, document.NodeMove{Parent: work.ID, After: top[0].ID})
	assert.ErrorIs(t, err, document.ErrUnknownAfter)
	_, err = store.MoveNode(ctx, w.org, ada, work.ID, document.NodeMove{Parent: two.ID})
	assert.ErrorIs(t, err, document.ErrIntoSelf, "a page does not go under a page of its own")
	_, err = store.MoveNode(ctx, w.org, ada, work.ID, document.NodeMove{Parent: work.ID})
	assert.ErrorIs(t, err, document.ErrIntoSelf)
	nested, err := store.MoveNode(ctx, w.org, ada, two.ID, document.NodeMove{Parent: one.ID})
	require.NoError(t, err)
	assert.Equal(t, one.ID, nested.Parent, "a page nests as deep as it is moved")
	trail, err := store.Trail(ctx, w.org, two.ID)
	require.NoError(t, err)
	assert.Equal(t, []document.Crumb{
		{ID: work.ID, Title: "Work"}, {ID: one.ID, Title: "One"}, {ID: two.ID, Title: "Two"},
	}, trail)

	changed, err := store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("- [x] done\n"), Version: 1})
	require.NoError(t, err)
	assert.Equal(t, bob, changed.Editor)
	assert.Greater(t, changed.Version, 1)
	renamed, err := store.ChangeNode(ctx, w.org, ada, one.ID, document.NodeChange{Title: text("Uno"), Version: changed.Version})
	require.NoError(t, err)
	assert.Equal(t, "Uno", renamed.Title)

	trashed, err := store.TrashNode(ctx, w.org, bob, one.ID, nil)
	require.NoError(t, err)
	require.NotNil(t, trashed.TrashedAt)
	under, err := store.Node(ctx, w.org, two.ID)
	require.NoError(t, err)
	require.NotNil(t, under.TrashedAt, "what is under a page goes to the trash with it")
	_, err = store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("x"), Version: renamed.Version})
	assert.ErrorIs(t, err, document.ErrTrashed, "a page in the trash is restored before it changes")
	kids, err = store.AllChildren(ctx, w.org, work.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"First"}, titles(kids), "the trash is outside a page's children")
	bin, err := store.Trash(ctx, w.org)
	require.NoError(t, err)
	assert.Equal(t, []string{"Uno"}, titles(bin), "the trash lists the pages whose parent is not in it")
	restored, err := store.RestoreNode(ctx, w.org, ada, one.ID, document.NodeRestore{})
	require.NoError(t, err)
	assert.Nil(t, restored.TrashedAt)
	under, err = store.Node(ctx, w.org, two.ID)
	require.NoError(t, err)
	assert.Nil(t, under.TrashedAt, "what went with it comes back with it")
	_, err = store.RestoreNode(ctx, w.org, ada, one.ID, document.NodeRestore{})
	assert.ErrorIs(t, err, document.ErrNotTrashed)

	versions, err := store.Versions(ctx, w.org, one.ID, "")
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(versions), 4, "create, edit, rename, trash and restore are versions")
	v1, err := store.Version(ctx, w.org, one.ID, "", 1)
	require.NoError(t, err)
	assert.Equal(t, "- [ ] done?\n", v1.Body)
	assert.Equal(t, "One", v1.Title)

	file, err := store.CreateNode(ctx, w.org, bob, document.NodeDraft{Parent: work.ID, Title: "notes.txt", Kind: document.NodeFile})
	require.NoError(t, err)
	_, err = store.File(ctx, w.org, file.ID, "", 0)
	assert.ErrorIs(t, err, document.ErrNoFile)
	_, err = store.PutFile(ctx, w.org, bob, one.ID, 0, []byte("no"))
	assert.ErrorIs(t, err, document.ErrNotFile)
	put, err := store.PutFile(ctx, w.org, bob, file.ID, 0, []byte("hello"))
	require.NoError(t, err)
	require.NotNil(t, put.File)
	assert.EqualValues(t, 5, put.File.Bytes)
	assert.Equal(t, "hello", string(fileBytes(t, store, w.org, file.ID)))

	_, err = store.TrashNode(ctx, w.org, bob, file.ID, nil)
	require.NoError(t, err)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, file.ID, false, nil), document.ErrNotYours)
	require.NoError(t, store.PurgeNode(ctx, w.org, bob, file.ID, false, nil))
	_, err = store.Node(ctx, w.org, file.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, one.ID, true, nil), document.ErrNotTrashed)

	tree, err := store.Tree(ctx, w.org, document.Without{})
	require.NoError(t, err)
	got := make([]string, 0, len(tree))
	for _, n := range tree {
		got = append(got, n.Title)
		assert.Empty(t, n.Body, "a tree carries no bodies")
	}
	assert.ElementsMatch(t, []string{memory.Title, "Work", "Uno", "First", "Two"}, got)

	require.NoError(t, store.Pin(ctx, w.org, one.ID, true))
	require.NoError(t, store.Pin(ctx, w.org, one.ID, true), "pinning twice is one pin")
	assert.ErrorIs(t, store.Pin(ctx, w.org, memory.ID, true), document.ErrReserved)
	pins, err := store.Pins(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, pins, 1)
	assert.Equal(t, one.ID, pins[0].ID)
	require.NoError(t, store.Pin(ctx, w.org, one.ID, false))
	pins, err = store.Pins(ctx, w.org)
	require.NoError(t, err)
	assert.Empty(t, pins)

	scanned, err := store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err)
	assert.Len(t, scanned, 4, "a scan reads the pages outside the trash and the memory, with their bodies")

	used, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Positive(t, used)
}

// TestCoworkStore_SheetsPropertiesAndRunsHoldAgainstTheSchema holds
// ADR-0356 and ADR-0294 against the schema: a sheet on a page defines
// what its children hold, a value is kept on the child by property ID
// and checked against it, the agenda is read from the pages' built-in
// values, and only the assignee bot records a run.
func TestCoworkStore_SheetsPropertiesAndRunsHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkagenda")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada, bob := w.owner.String(), w.sender.String()
	loa := grnOf("bot", "coworkagenda-loa").String()

	work, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Work"})
	require.NoError(t, err)
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "area", Name: "Area", Kind: cowork.KindSelect, Options: []cowork.Option{
		{ID: "ops", Name: "Ops", Color: cowork.ColorGreen}, {ID: "dev", Name: "Dev", Color: cowork.ColorGray},
	}}}
	withSheet, err := store.ChangeSheet(ctx, w.org, ada, work.ID, sheet, work.Version, nil)
	require.NoError(t, err)
	require.NotNil(t, withSheet.Sheet)
	assert.Equal(t, "Area", withSheet.Sheet.Properties[0].Name)
	_, err = store.ChangeSheet(ctx, w.org, ada, work.ID, sheet, work.Version, nil)
	assert.Error(t, err, "a sheet changes over the latest version")

	due := value(t, cowork.DateValue(cowork.Date{Start: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), Day: true}))
	task, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: work.ID, Title: "Receive page copy",
		Properties: document.Properties{"area": json.RawMessage(`"ops"`), "assignee": value(t, cowork.Person(loa)), "due": due},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `"ops"`, string(task.Properties["area"]))
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: work.ID, Title: "Bad", Properties: document.Properties{"area": json.RawMessage(`"gone"`)},
	})
	assert.ErrorIs(t, err, cowork.ErrProperty, "an option the property lacks")
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Title: "Elsewhere", Properties: document.Properties{"area": json.RawMessage(`"ops"`)},
	})
	assert.ErrorIs(t, err, cowork.ErrProperty, "at the top no sheet defines it")
	plain, err := store.CreateNode(ctx, w.org, bob, document.NodeDraft{Parent: work.ID, Title: "Restore steps"})
	require.NoError(t, err)

	set, err := store.SetProperties(ctx, w.org, bob, plain.ID, 0, map[string]json.RawMessage{
		"status": json.RawMessage(`"doing"`), "assignee": value(t, cowork.Person(bob)),
	})
	require.NoError(t, err)
	assert.Equal(t, "doing", set.Status())
	assert.Equal(t, bob, set.Assignee())
	assert.Equal(t, bob, set.Editor)
	cleared, err := store.SetProperties(ctx, w.org, bob, plain.ID, 0, map[string]json.RawMessage{"status": json.RawMessage(`null`)})
	require.NoError(t, err)
	assert.Empty(t, cleared.Status(), "null clears a value")
	_, err = store.SetProperties(ctx, w.org, bob, plain.ID, 0, map[string]json.RawMessage{"nope": json.RawMessage(`"x"`)})
	assert.ErrorIs(t, err, cowork.ErrProperty)

	pages, err := store.Scan(ctx, w.org, document.Cursor{}, document.ScanBatch)
	require.NoError(t, err)
	mine := document.Assigned(pages, loa)
	require.Len(t, mine, 1, "a bot's agenda is the pages assigned to it")
	assert.Equal(t, task.ID, mine[0].Node.ID)
	mine = document.Assigned(pages, ada)
	assert.Empty(t, mine, "who made the page neither does it nor answers for it")

	_, err = store.RecordRun(ctx, w.org, grnOf("bot", "coworkagenda-other").String(), task.ID, document.Run{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee)
	ran, err := store.RecordRun(ctx, w.org, loa, task.ID, document.Run{At: time.Now(), Outcome: document.RunFailed, Note: "no copy yet"})
	require.NoError(t, err)
	require.Len(t, ran.Runs, 1)
	assert.Equal(t, loa, ran.Editor)
	done, err := store.SetProperties(ctx, w.org, ada, task.ID, 0, map[string]json.RawMessage{"status": json.RawMessage(`"done"`)})
	require.NoError(t, err)
	assert.Len(t, done.Runs, 1, "a member's write keeps the runs")

	versions, err := store.Versions(ctx, w.org, task.ID, "")
	require.NoError(t, err)
	require.Len(t, versions, 3)
	assert.Equal(t, "run", versions[1].Kind)
	v1, err := store.Version(ctx, w.org, task.ID, "", 1)
	require.NoError(t, err)
	assert.Empty(t, v1.Properties["status"])

	got, err := store.Node(ctx, w.org, work.ID)
	require.NoError(t, err)
	assert.Equal(t, "Area", got.SheetOf().Properties[0].Name)
	assert.ErrorIs(t, func() error {
		_, err := store.RecordRun(ctx, w.org, loa, work.ID, document.Run{Outcome: document.RunDone})
		return err
	}(), document.ErrNotAssignee)
}

// TestCoworkStore_ASheetChangeDropsWhatItNoLongerReadsAndChildrenPage
// holds ADR-0356 against the schema: taking a property out of a sheet
// removes its values from the children, and a page's children are read
// a page at a time by position.
func TestCoworkStore_ASheetChangeDropsWhatItNoLongerReadsAndChildrenPage(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworksheet")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()

	board, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "Board"})
	require.NoError(t, err)
	sheet := cowork.NewSheet()
	sheet.Properties = []cowork.Definition{{ID: "points", Name: "Points", Kind: cowork.KindNumber}}
	board, err = store.ChangeSheet(ctx, w.org, ada, board.ID, sheet, board.Version, nil)
	require.NoError(t, err)
	card, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: board.ID, Title: "Card", Properties: document.Properties{"points": json.RawMessage(`3`)},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `3`, string(card.Properties["points"]))

	sheet.Properties = []cowork.Definition{}
	unfitted, err := store.Unfitted(ctx, w.org, board.ID, func(*cowork.Sheet) cowork.Sheet { return sheet })
	require.NoError(t, err)
	assert.Equal(t, []string{card.ID}, slices.Collect(maps.Keys(unfitted)), "the card holds what the sheet would no longer read")
	before := card.Version
	_, err = store.ChangeSheet(ctx, w.org, ada, board.ID, sheet, board.Version, unfitted)
	require.NoError(t, err)
	card, err = store.Node(ctx, w.org, card.ID)
	require.NoError(t, err)
	assert.NotContains(t, card.Properties, "points", "a value of a property the sheet no longer has is dropped")
	assert.Equal(t, before+1, card.Version)
	versions, err := store.Versions(ctx, w.org, card.ID, "")
	require.NoError(t, err)
	require.NotEmpty(t, versions)
	assert.Equal(t, card.Version, versions[0].Version, "and the page has a version of it")

	for i := range 5 {
		_, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: board.ID, Title: "Page " + string(rune('A'+i))})
		require.NoError(t, err)
	}
	first, err := store.Children(ctx, w.org, board.ID, document.Without{}, document.Cursor{}, 4)
	require.NoError(t, err)
	require.Len(t, first, 4)
	last := first[len(first)-1]
	rest, err := store.Children(ctx, w.org, board.ID, document.Without{}, document.Cursor{Position: last.Position, ID: last.ID}, 4)
	require.NoError(t, err)
	require.Len(t, rest, 2, "the card and the first page made are the two after the fourth")
	seen := map[string]bool{}
	for _, n := range append(first, rest...) {
		assert.False(t, seen[n.ID], "no page is on both reads")
		seen[n.ID] = true
	}
	assert.Len(t, seen, 6)
}

// TestCoworkStore_MovesMadeTogetherNeverMakeACycleOrLoseAPage holds the
// move against two editors moving at once: A under B and B under A are
// each fine alone and a cycle together, so exactly one of them lands,
// and every page is still reachable from the top.
func TestCoworkStore_MovesMadeTogetherNeverMakeACycleOrLoseAPage(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkmoves")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada, bob := w.owner.String(), w.sender.String()

	for round := 0; round < 10; round++ {
		a, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "A" + strings.Repeat("x", round)})
		require.NoError(t, err)
		b, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Title: "B" + strings.Repeat("x", round)})
		require.NoError(t, err)

		errs := make(chan error, 2)
		start := make(chan struct{})
		go func() {
			<-start
			_, err := store.MoveNode(ctx, w.org, ada, a.ID, document.NodeMove{Parent: b.ID})
			errs <- err
		}()
		go func() {
			<-start
			_, err := store.MoveNode(ctx, w.org, bob, b.ID, document.NodeMove{Parent: a.ID})
			errs <- err
		}()
		close(start)
		first, second := <-errs, <-errs
		landed := 0
		for _, err := range []error{first, second} {
			if err == nil {
				landed++
				continue
			}
			assert.ErrorIs(t, err, document.ErrIntoSelf, "the move that would close the loop is refused")
		}
		assert.Equal(t, 1, landed, "exactly one of two opposite moves lands")

		ga, err := store.Node(ctx, w.org, a.ID)
		require.NoError(t, err)
		gb, err := store.Node(ctx, w.org, b.ID)
		require.NoError(t, err)
		assert.False(t, ga.Parent == b.ID && gb.Parent == a.ID, "no cycle")
		trail, err := store.Trail(ctx, w.org, ga.ID)
		require.NoError(t, err)
		assert.NotEmpty(t, trail, "a page is still reachable from the top")
	}
}
