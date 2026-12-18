package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

func text(s string) *string { return &s }

// TestCoworkStore_DrawersTrashVersionsAndSearchHoldAgainstTheSchema holds
// ADR-0287 against the schema: drawers nest three deep and enforce their
// fields, a move carries a subtree, the trash restores and deletes for
// good, every change is a version, and the search and the bots' memory
// keep to their scope.
func TestCoworkStore_DrawersTrashVersionsAndSearchHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkflow")
	store := documentpg.New(w.pool, yjsEngine(t))
	ada, bob := w.owner.String(), w.sender.String()

	top, err := store.Children(ctx, w.org, "", listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, top, 2, "the trash and the memory are made on first use")
	assert.Equal(t, document.ReservedMemory, top[0].Reserved)
	assert.Equal(t, document.ReservedTrash, top[1].Reserved)
	_, err = store.Children(ctx, w.org, document.MemoryPath, listfilter.Filter{})
	assert.Error(t, err, "the bots' memory is not open to members")

	tasks, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Name: "Tasks", Type: document.NodeDrawer, Drawer: &document.Drawer{
			DefaultType: document.NodeTodo, Template: "- [ ] ",
			Fields: []document.Field{{Name: "State", Kind: document.FieldSelect, Options: []string{"open", "shut"}}},
		},
	})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, bob, document.NodeDraft{Name: "Tasks"})
	assert.ErrorIs(t, err, document.ErrTaken)

	one, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "One", Properties: document.Properties{"State": "open"}})
	require.NoError(t, err)
	assert.Equal(t, "Tasks/One", one.Path)
	assert.Equal(t, document.NodeTodo, one.Type)
	assert.Equal(t, "- [ ] ", one.Body)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "Two", Properties: document.Properties{"State": "gone"}})
	assert.ErrorIs(t, err, document.ErrProperty)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/One", Name: "Under"})
	assert.ErrorIs(t, err, document.ErrNotDrawer)

	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks", Name: "B", Type: document.NodeDrawer})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/B", Name: "C", Type: document.NodeDrawer})
	require.NoError(t, err)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Tasks/B/C", Name: "D", Type: document.NodeDrawer})
	assert.ErrorIs(t, err, document.ErrDepth)

	changed, err := store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("- [x] done\n")})
	require.NoError(t, err)
	assert.Equal(t, 2, changed.Version)
	assert.Equal(t, bob, changed.Editor)

	moved, err := store.MoveNode(ctx, w.org, ada, tasks.ID, document.NodeMove{Name: "Work"})
	require.NoError(t, err)
	assert.Equal(t, "Work", moved.Path)
	inner, err := store.Node(ctx, w.org, one.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work/One", inner.Path, "a move carries what the drawer holds")
	_, err = store.MoveNode(ctx, w.org, ada, tasks.ID, document.NodeMove{Parent: "Work/B", Name: "Work"})
	assert.ErrorIs(t, err, document.ErrIntoItself)

	found, err := store.Search(ctx, w.org, "", "done")
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, one.ID, found[0].ID)

	trashed, err := store.TrashNode(ctx, w.org, bob, one.ID)
	require.NoError(t, err)
	assert.Equal(t, ".trash/One", trashed.Path)
	_, err = store.ChangeNode(ctx, w.org, bob, one.ID, document.NodeChange{Body: text("x")})
	assert.ErrorIs(t, err, document.ErrReserved, "a node in the trash is restored before it changes")
	found, err = store.Search(ctx, w.org, "", "done")
	require.NoError(t, err)
	assert.Empty(t, found, "the search leaves the trash out")
	restored, err := store.RestoreNode(ctx, w.org, ada, one.ID)
	require.NoError(t, err)
	assert.Equal(t, "Work/One", restored.Path)
	assert.Equal(t, "open", restored.Properties["State"])

	versions, err := store.Versions(ctx, w.org, one.ID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(versions), 4, "create, edit, move, trash and restore are versions")
	first, err := store.Version(ctx, w.org, one.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, "- [ ] ", first.Body)

	file, err := store.CreateNode(ctx, w.org, bob, document.NodeDraft{Name: "notes.txt", Type: document.NodeFile})
	require.NoError(t, err)
	_, _, err = store.File(ctx, w.org, file.ID)
	assert.ErrorIs(t, err, document.ErrNoFile)
	put, err := store.PutFile(ctx, w.org, bob, file.ID, []byte("hello"))
	require.NoError(t, err)
	require.NotNil(t, put.File)
	assert.EqualValues(t, 5, put.File.Bytes)
	_, data, err := store.File(ctx, w.org, file.ID)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(data))

	_, err = store.TrashNode(ctx, w.org, bob, file.ID)
	require.NoError(t, err)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, file.ID, false), document.ErrNotYours)
	require.NoError(t, store.PurgeNode(ctx, w.org, bob, file.ID, false))
	_, err = store.Node(ctx, w.org, file.ID)
	assert.ErrorIs(t, err, document.ErrUnknownNode)
	assert.ErrorIs(t, store.PurgeNode(ctx, w.org, ada, one.ID, true), document.ErrNotTrashed)

	tree, err := store.Tree(ctx, w.org)
	require.NoError(t, err)
	paths := make([]string, 0, len(tree))
	for _, n := range tree {
		paths = append(paths, n.Path)
		assert.Empty(t, n.Body, "a tree carries no bodies")
	}
	assert.Equal(t, []string{".memory", ".trash", "Work", "Work/B", "Work/B/C", "Work/One"}, paths)

	require.NoError(t, store.Pin(ctx, w.org, one.ID, true))
	require.NoError(t, store.Pin(ctx, w.org, one.ID, true), "pinning twice is one pin")
	assert.ErrorIs(t, store.Pin(ctx, w.org, top[1].ID, true), document.ErrReserved)
	pins, err := store.Pins(ctx, w.org)
	require.NoError(t, err)
	require.Len(t, pins, 1)
	assert.Equal(t, one.ID, pins[0].ID)
	require.NoError(t, store.Pin(ctx, w.org, one.ID, false))
	pins, err = store.Pins(ctx, w.org)
	require.NoError(t, err)
	assert.Empty(t, pins)

	used, err := store.Usage(ctx, w.org)
	require.NoError(t, err)
	assert.Positive(t, used)
}

// TestCoworkStore_SchedulesAndTodosHoldAgainstTheSchema holds ADR-0294
// against the schema: a schedule and a to-do keep their own fields and a
// version of them, a schedule's room is a chat room, the home reads the
// caller's own from the whole space, and only the assignee bot records
// a run.
func TestCoworkStore_SchedulesAndTodosHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "coworkagenda")
	store := documentpg.New(w.pool, yjsEngine(t))
	ada, bob := w.owner.String(), w.sender.String()
	loa := grnOf("bot", "coworkagenda-loa").String()

	_, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Work", Type: document.NodeDrawer})
	require.NoError(t, err)
	room, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Work", Name: "Launch chat", Type: document.NodeChatRoom})
	require.NoError(t, err)
	page, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Parent: "Work", Name: "Notes"})
	require.NoError(t, err)

	start := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Minute)
	sync, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: "Work", Name: "Weekly sync", Type: document.NodeSchedule,
		Schedule: &document.Schedule{Start: start, Attendees: []string{bob, loa}, Room: room.ID},
	})
	require.NoError(t, err)
	assert.Equal(t, start, sync.Schedule.Start)
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Name: "Wrong room", Type: document.NodeSchedule, Schedule: &document.Schedule{Start: start, Room: page.ID},
	})
	assert.ErrorIs(t, err, document.ErrRoom)
	alone, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{Name: "Dentist", Type: document.NodeSchedule})
	require.NoError(t, err)
	assert.True(t, alone.Schedule.Start.After(time.Now()), "a schedule with no time starts at the next hour")
	over := time.Now().Add(-48 * time.Hour).UTC()
	_, err = store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Name: "Last week", Type: document.NodeSchedule, Schedule: &document.Schedule{Start: over, Attendees: []string{bob}},
	})
	require.NoError(t, err)

	mine, err := store.MySchedule(ctx, w.org, bob, time.Now())
	require.NoError(t, err)
	require.Len(t, mine, 1, "an attendee's, not over, and nobody else's")
	assert.Equal(t, sync.ID, mine[0].ID)
	assert.Equal(t, []string{bob, loa}, mine[0].Schedule.Attendees)
	mine, err = store.MySchedule(ctx, w.org, ada, time.Now())
	require.NoError(t, err)
	require.Len(t, mine, 1, "what ada made naming no attendee")
	assert.Equal(t, alone.ID, mine[0].ID)

	copyTodo, err := store.CreateNode(ctx, w.org, ada, document.NodeDraft{
		Parent: "Work", Name: "Receive page copy", Type: document.NodeTodo,
		Todo: &document.Todo{Assignee: loa, Due: "2026-12-17"},
	})
	require.NoError(t, err)
	assert.Equal(t, loa, copyTodo.Todo.Accountable, "a bot given a to-do answers for it by default (ADR-0336)")
	plain, err := store.CreateNode(ctx, w.org, bob, document.NodeDraft{Name: "Restore steps", Type: document.NodeTodo})
	require.NoError(t, err)
	assert.Equal(t, document.Todo{Accountable: bob, Status: document.TodoPlanned, Runs: []document.TodoRun{}}, *plain.Todo)

	todos, err := store.MyTodos(ctx, w.org, loa)
	require.NoError(t, err)
	require.Len(t, todos, 1, "a bot's mine is the to-dos it is assigned or answers for")
	assert.Equal(t, copyTodo.ID, todos[0].ID)
	todos, err = store.MyTodos(ctx, w.org, ada)
	require.NoError(t, err)
	assert.Empty(t, todos, "who assigned the to-do neither does it nor answers for it")

	_, err = store.RecordRun(ctx, w.org, grnOf("bot", "coworkagenda-other").String(), copyTodo.ID, document.TodoRun{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee)
	ran, err := store.RecordRun(ctx, w.org, loa, copyTodo.ID, document.TodoRun{At: time.Now(), Outcome: document.RunFailed, Note: "no copy yet"})
	require.NoError(t, err)
	require.Len(t, ran.Todo.Runs, 1)
	assert.Equal(t, loa, ran.Editor)

	done, err := store.ChangeNode(ctx, w.org, ada, copyTodo.ID, document.NodeChange{
		Todo: &document.Todo{Assignee: loa, Accountable: ada, Status: document.TodoDone, Due: "2026-12-17"},
	})
	require.NoError(t, err)
	assert.Len(t, done.Todo.Runs, 1, "a member's write keeps the runs")
	todos, err = store.MyTodos(ctx, w.org, ada)
	require.NoError(t, err)
	assert.Empty(t, todos, "what is done is off the list")

	versions, err := store.Versions(ctx, w.org, copyTodo.ID)
	require.NoError(t, err)
	require.Len(t, versions, 3)
	assert.Equal(t, "run", versions[1].Kind)
	first, err := store.Version(ctx, w.org, copyTodo.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, document.TodoPlanned, first.Todo.Status)

	_, err = store.ChangeNode(ctx, w.org, ada, page.ID, document.NodeChange{Todo: &document.Todo{}})
	assert.ErrorIs(t, err, document.ErrTodo)
	_, err = store.TrashNode(ctx, w.org, ada, sync.ID)
	require.NoError(t, err)
	mine, err = store.MySchedule(ctx, w.org, bob, time.Now())
	require.NoError(t, err)
	assert.Empty(t, mine, "what is in the trash is no one's")
}
