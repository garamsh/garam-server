package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

// heldTasks is the bot's tasks: one ada gave it, one bob did and one its
// owner did.
type heldTasks struct {
	askedWorld
	adas, bobs, caras task.State
}

func newHeldTasks(t *testing.T, name string) heldTasks {
	t.Helper()
	w := heldTasks{askedWorld: newAskedWorld(t, name)}
	for _, of := range []struct {
		into *task.State
		by   task.Actor
	}{{&w.adas, w.ada}, {&w.bobs, w.bob}, {&w.caras, w.cara}} {
		made, err := w.tasks.Make(t.Context(), w.org, of.by, task.Draft{
			ID: uuid.NewString(), Title: "Count the parcels", Text: "All of them.", Assignee: w.bot.ID,
		})
		require.NoError(t, err)
		_, err = w.tasks.Comment(t.Context(), w.org, of.by, made.ID, uuid.NewString(), "By noon.")
		require.NoError(t, err)
		*of.into = made
	}
	return w
}

// in is a request of the bot in a run that goes by itself, on the task on,
// that who asked in.
func (w heldTasks) in(on string, who ...string) context.Context {
	w.t.Helper()
	ctx := asking.With(context.Background())
	id := w.run(on, who...)
	bot, err := grn.Parse(w.bot.ID)
	require.NoError(w.t, err)
	require.NoError(w.t, asking.Resolver{Runs: botrunpg.New(w.pool)}.Enter(ctx, bot,
		botrun.Standing{ID: id, Kind: botrun.KindGiven, Task: on}))
	return ctx
}

func taskIDs(tasks []task.State) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	return out
}

// ADR-0475 decision 6: a run is given another task only where each who
// asked in it is in that task, and the one it is on as the bot is.
func TestTaskHeld_ARunReadsTheTasksWhoAskedAreInAndItsOwn(t *testing.T) {
	w := newHeldTasks(t, "heldread")
	ctx := w.in(w.bobs.ID, w.ada.ID)
	me := w.bot.ID

	for _, id := range []string{w.adas.ID, w.bobs.ID} {
		_, err := w.tasks.Read(ctx, w.org, me, id)
		require.NoError(t, err)
		said, err := w.tasks.Comments(ctx, w.org, me, id, "", 10)
		require.NoError(t, err)
		assert.Len(t, said, 1)
	}
	_, err := w.tasks.Read(ctx, w.org, me, w.caras.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Comments(ctx, w.org, me, w.caras.ID, "", 10)
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Moves(ctx, w.org, me, w.caras.ID, "", 10)
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Comment(ctx, w.org, w.bot, w.caras.ID, uuid.NewString(), "Done.")
	assert.ErrorIs(t, err, task.ErrNotFound)

	listed, err := w.tasks.List(ctx, w.org, task.Listing{Who: me, Max: 10})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.adas.ID, w.bobs.ID}, taskIDs(listed.Tasks))
	assert.Equal(t, 2, listed.Counts.Yours+listed.Counts.Delivered+listed.Counts.Doing+listed.Counts.Waiting)
	those, err := w.tasks.Those(ctx, w.org, me, []string{w.adas.ID, w.bobs.ID, w.caras.ID})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.adas.ID, w.bobs.ID}, taskIDs(those))

	// The one the run is on is that one alone: a run of the same bot on no
	// task, or on another, is not given it.
	for _, on := range []string{"", w.adas.ID} {
		ctx = w.in(on, w.ada.ID)
		_, err = w.tasks.Read(ctx, w.org, me, w.bobs.ID)
		assert.ErrorIs(t, err, task.ErrNotFound)
		listed, err = w.tasks.List(ctx, w.org, task.Listing{Who: me, Max: 10})
		require.NoError(t, err)
		assert.Equal(t, []string{w.adas.ID}, taskIDs(listed.Tasks))
	}

	// Each who asked has to be in it, and the owner of the bot is in each
	// of its tasks.
	ctx = w.in("", w.ada.ID, w.bob.ID)
	listed, err = w.tasks.List(ctx, w.org, task.Listing{Who: me, Max: 10})
	require.NoError(t, err)
	assert.Empty(t, listed.Tasks)
	ctx = w.in("", w.cara.ID)
	listed, err = w.tasks.List(ctx, w.org, task.Listing{Who: me, Max: 10})
	require.NoError(t, err)
	assert.Len(t, listed.Tasks, 3)
}

func TestTaskHeld_DoneTasksAreCountedAndPagedOfThoseRead(t *testing.T) {
	w := newHeldTasks(t, "helddone")
	execSQL(t, w.pool, `UPDATE tasks SET done_at = now() WHERE org_grn = $1`, w.org.String())
	ctx := w.in("", w.ada.ID)
	listed, err := w.tasks.List(ctx, w.org, task.Listing{Who: w.bot.ID, Done: true, Max: 1})
	require.NoError(t, err)
	assert.Equal(t, 1, listed.Counts.Done)
	assert.Equal(t, []string{w.adas.ID}, taskIDs(listed.Tasks))
}

// Rows of the Inbox have no exception: those of the task the run is on are
// shown as any other's, and rows of no task are the bot's own.
func TestTaskHeld_TheInboxIsOfTasksWhoAskedAreIn(t *testing.T) {
	w := newHeldTasks(t, "heldinbox")
	me := w.bot.ID
	link := "grn:" + w.org.Identifier + "/iam/document/" + uuid.NewString()
	execSQL(t, w.pool, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, service, event, event_kind, locator)
		VALUES ($1, $2, 'event', $3, 'event', 'cowork', 1, 'shared', '')`, me, w.org.String(), link)
	read := func(ctx context.Context, of string) task.InboxPage {
		t.Helper()
		page, err := w.tasks.Inbox(ctx, w.org, task.InboxListing{Who: me, Task: of, Max: 10, PerTask: 10})
		require.NoError(t, err)
		return page
	}
	groups := func(page task.InboxPage) (out []string) {
		for _, g := range page.Groups {
			out = append(out, g.TaskID+g.Link)
		}
		return out
	}
	all := read(context.Background(), "")
	require.Len(t, all.Groups, 4)

	ctx := w.in(w.bobs.ID, w.ada.ID)
	page := read(ctx, "")
	require.Len(t, page.Groups, 1)
	assert.Equal(t, w.adas.ID, page.Groups[0].TaskID)
	assert.Equal(t, len(page.Groups[0].Rows), page.Unread)
	assert.Equal(t, 1, page.Waiting)
	assert.Empty(t, read(ctx, w.bobs.ID).Groups)
	assert.Empty(t, read(ctx, w.caras.ID).Groups)

	// A mark of a row it is not given is passed over.
	var ids []string
	for _, g := range all.Groups {
		for _, r := range g.Rows {
			ids = append(ids, r.ID)
		}
	}
	yes := true
	require.NoError(t, w.tasks.Mark(ctx, w.org, me, ids, task.InboxMarks{Read: &yes}))
	after := read(context.Background(), "")
	assert.Equal(t, all.Unread-len(page.Groups[0].Rows), after.Unread)

	// With its owner alone the rows of no task are shown too.
	assert.Contains(t, groups(read(w.in("", w.cara.ID), "")), link)
}

func TestTaskHeld_TheWorkOfABotIsOfTasksWhoAskedAreIn(t *testing.T) {
	w := newHeldTasks(t, "heldwork")
	execSQL(t, w.pool, `UPDATE tasks SET done_at = now() WHERE org_grn = $1`, w.org.String())
	listing := task.WorkListing{Bots: []string{w.bot.ID}, DoneSince: w.made.MadeAt.Add(-1), Who: w.bot.ID, Max: 10}
	got, err := w.tasks.Work(w.in("", w.ada.ID), w.org, listing)
	require.NoError(t, err)
	assert.Len(t, got.Work, 1)
	got, err = w.tasks.Work(context.Background(), w.org, listing)
	require.NoError(t, err)
	assert.Len(t, got.Work, 3)
}

// The task a run is on is read with the run, which is what the exception
// is of.
func TestTaskHeld_ARunStandsWithTheTaskItIsOn(t *testing.T) {
	w := newBotRunWorld(t, "heldstands")
	run := w.begin(w.beginning())
	got, err := w.standing(run.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Task)
	on := uuid.NewString()
	execSQL(t, w.pool, `UPDATE bot_runs SET task_id = $2 WHERE id = $1`, run.ID, on)
	got, err = w.standing(run.ID)
	require.NoError(t, err)
	assert.Equal(t, on, got.Task)
}

// A page of the tasks that link a thing is cut of those read.
func TestTaskHeld_TheTasksThatLinkAThingArePagedOfThoseRead(t *testing.T) {
	w := newHeldTasks(t, "heldlinks")
	target := "grn:" + w.org.Identifier + "/iam/document/" + uuid.NewString()
	for _, of := range []struct {
		by task.Actor
		id string
	}{{w.ada, w.adas.ID}, {w.bob, w.bobs.ID}, {w.cara, w.caras.ID}} {
		cur, err := w.tasks.Read(t.Context(), w.org, of.by.ID, of.id)
		require.NoError(t, err)
		_, err = w.tasks.Link(t.Context(), w.org, of.by, of.id, task.Link{Service: "cowork", Target: target}, cur.Version)
		require.NoError(t, err)
	}
	got, err := w.tasks.Linking(w.in("", w.ada.ID), w.org, w.bot.ID, target, nil, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{w.adas.ID}, taskIDs(got))
}

// ADR-0475 decision 6: the rows of no organization are the bot's own.
func TestTaskHeld_TheRowsOfNoOrganizationAreTheBotsOwn(t *testing.T) {
	w := newHeldTasks(t, "heldoutside")
	me := w.bot.ID
	var row string
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO inbox_rows (owner_grn, kind, link, of_type, service, event, event_kind, locator)
		VALUES ($1, 'event', $2, 'event', 'cowork', 1, 'shared', '') RETURNING id::text`,
		me, "grn:root/cowork/shared/"+uuid.NewString()).Scan(&row))
	read := func(ctx context.Context) task.InboxPage {
		t.Helper()
		page, err := w.tasks.Inbox(ctx, grn.GRN{}, task.InboxListing{Who: me, Max: 10, PerTask: 10})
		require.NoError(t, err)
		return page
	}
	marked := func() (done bool) {
		require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT done_at IS NOT NULL FROM inbox_rows WHERE id = $1`, row).Scan(&done))
		return done
	}
	done := true

	ctx := w.in(w.adas.ID, w.ada.ID)
	page := read(ctx)
	assert.Empty(t, page.Groups)
	assert.Zero(t, page.Unread)
	require.NoError(t, w.tasks.Mark(ctx, grn.GRN{}, me, []string{row}, task.InboxMarks{Done: &done}))
	assert.False(t, marked())

	ctx = w.in(w.caras.ID, w.cara.ID)
	page = read(ctx)
	assert.Len(t, page.Groups, 1)
	assert.Equal(t, 1, page.Unread)
	require.NoError(t, w.tasks.Mark(ctx, grn.GRN{}, me, []string{row}, task.InboxMarks{Done: &done}))
	assert.True(t, marked())
}
