package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// damage flips the last byte of a sealed value, so that it does not open.
func damage(t *testing.T, w rowWorld, table, column, id string) []byte {
	t.Helper()
	var held []byte
	require.NoError(t, w.pool.QueryRow(context.Background(), `UPDATE `+table+` SET `+column+` = set_byte(`+column+`,
		octet_length(`+column+`) - 1, (get_byte(`+column+`, octet_length(`+column+`) - 1) + 1) % 256)
		WHERE id = $1 RETURNING `+column, id).Scan(&held))
	return held
}

func TestTaskStore_WhoIsAccountableIsNotTheAssigneesToSay(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskanswers")
	made := w.given(t, w.bob.ID)
	set := func(by task.Actor, s task.State, to string) (task.State, error) {
		return w.tasks.Edit(ctx, w.org, by, s.ID, task.Edit{Version: s.Version, Accountable: &to})
	}

	_, err := set(w.bob, made, w.bob.ID)
	assert.ErrorIs(t, err, rules.ErrParty)
	_, err = set(w.bob, made, grnOf("user", "taskanswers-nobody").String())
	assert.ErrorIs(t, err, rules.ErrParty, "refused before whom it names is looked up")
	assert.ErrorIs(t, w.tasks.Delete(ctx, w.org, w.bob, made.ID), rules.ErrParty, "so the assignee does not come to delete")

	answered, err := set(w.ada, made, w.cara.ID)
	require.NoError(t, err)
	_, err = set(w.bob, answered, "")
	assert.ErrorIs(t, err, rules.ErrParty, "nor to clear it")
	same, err := set(w.bob, answered, w.cara.ID)
	require.NoError(t, err, "naming who is accountable already changes nothing")
	assert.Equal(t, answered.Version, same.Version)
	cleared, err := set(w.cara, answered, "")
	require.NoError(t, err)
	assert.Empty(t, cleared.Head.Accountable)
}

func TestTaskStore_WhoMayNotMoveATaskLearnsNothingOfWhomTheyName(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskprobe")
	made := w.given(t, w.bob.ID)
	read, err := w.tasks.SetReaders(ctx, w.org, w.ada, made.ID, []string{w.cara.ID}, made.Version)
	require.NoError(t, err)

	outsider := grnOf("user", "taskprobe-nobody").String()
	for name, to := range map[string]string{"a member": w.bob.ID, "no member": outsider} {
		for _, step := range []task.Step{
			{Move: rules.MoveAssign, Over: read.Last.ID, To: to},
			{Move: rules.MoveAsk, Over: read.Last.ID, To: to, Ask: &rules.Question{Text: "Where?"}},
		} {
			_, err := w.tasks.Move(ctx, w.org, w.cara, made.ID, step)
			assert.ErrorIs(t, err, rules.ErrParty, "%s, %s", step.Move, name)
		}
	}
}

func TestTaskStore_AVersionTheTaskHasNotReachedIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskahead")
	made := w.given(t, w.bob.ID)
	link := task.Link{Service: "cowork", Target: "grn:" + w.org.Identifier + ":cowork:page/1"}
	linked, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, link, made.Version)
	require.NoError(t, err)
	ahead := linked.Version + 1

	_, err = w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Version: ahead, Text: ptr("Over it")})
	assert.ErrorIs(t, err, rules.ErrChanged)
	_, err = w.tasks.Link(ctx, w.org, w.ada, made.ID, task.Link{Service: "cowork", Target: link.Target + "2"}, ahead)
	assert.ErrorIs(t, err, rules.ErrChanged)
	_, err = w.tasks.Unlink(ctx, w.org, w.ada, made.ID, link, ahead)
	assert.ErrorIs(t, err, rules.ErrChanged)
	_, err = w.tasks.SetReaders(ctx, w.org, w.ada, made.ID, []string{w.cara.ID}, ahead)
	assert.ErrorIs(t, err, rules.ErrChanged)
}

func TestTaskStore_ALinkIsOneByWhereItPoints(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasklink")
	made := w.given(t, w.bob.ID)
	target := "grn:" + w.org.Identifier + ":cowork:page/1"
	for name, bad := range map[string]task.Link{
		"a locator in the target": {Service: "cowork", Target: target + "#a"},
		"no service":              {Target: target},
		"no target":               {Service: "cowork"},
	} {
		_, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, bad, made.Version)
		assert.ErrorIs(t, err, rules.ErrLinks, name)
	}

	linked, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, task.Link{Service: "cowork", Target: target}, made.Version)
	require.NoError(t, err)
	again, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, task.Link{Service: "other", Target: target}, linked.Version)
	require.NoError(t, err, "the task has that link")
	assert.Equal(t, linked.Version, again.Version)
	placed, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, task.Link{Service: "cowork", Target: target, Locator: "a"}, linked.Version)
	require.NoError(t, err)
	kept, err := w.tasks.Unlink(ctx, w.org, w.ada, made.ID, task.Link{Target: target + "#a"}, placed.Version)
	require.NoError(t, err)
	assert.Equal(t, placed.Version, kept.Version, "that names no link the task holds")
	linked, err = w.tasks.Unlink(ctx, w.org, w.ada, made.ID, task.Link{Target: target, Locator: "a"}, placed.Version)
	require.NoError(t, err)
	gone, err := w.tasks.Unlink(ctx, w.org, w.ada, made.ID, task.Link{Target: target}, linked.Version)
	require.NoError(t, err)
	assert.Empty(t, gone.Links)
}

func TestTaskStore_NothingIsSavedOverACommentThatDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskshut")
	made := w.given(t, w.bob.ID)
	id := uuid.NewString()
	_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Done by noon.")
	require.NoError(t, err)
	held := damage(t, w, "task_comments", "said", id)

	_, err = w.tasks.ChangeComment(ctx, w.org, w.bob, made.ID, id, "Done by one.")
	assert.ErrorContains(t, err, "does not open")
	all, err := w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, "", 10)
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.True(t, all[0].Unreadable)
	var after []byte
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT said FROM task_comments WHERE id = $1`, id).Scan(&after))
	assert.Equal(t, held, after)
}

func TestTaskStore_AnEditedCommentsIDTakesNoOtherWords(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskresay")
	made := w.given(t, w.bob.ID)
	id := uuid.NewString()
	_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Done by noon.")
	require.NoError(t, err)
	for _, body := range []string{"Done by one.", "Done by two."} {
		_, err = w.tasks.ChangeComment(ctx, w.org, w.bob, made.ID, id, body)
		require.NoError(t, err)
	}

	got, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Done by noon.")
	require.NoError(t, err, "what was first sent is answered the comment as it is")
	assert.Equal(t, "Done by two.", got.Body)
	for _, other := range []string{"Not at all.", "Done by two."} {
		_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, other)
		assert.ErrorIs(t, err, task.ErrID, other)
	}
}

func TestTaskStore_CommentsGoOnAfterTheOneAPageEndedAtIsDeleted(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskpages")
	made := w.given(t, w.bob.ID)
	for _, body := range []string{"one", "two", "three", "four"} {
		_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), body)
		require.NoError(t, err)
	}
	first, err := w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, "", 2)
	require.NoError(t, err)
	require.Len(t, first, 2)
	require.NoError(t, w.tasks.DeleteComment(ctx, w.org, w.bob, made.ID, first[1].ID))

	rest, err := w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, first[1].Next, 10)
	require.NoError(t, err)
	require.Len(t, rest, 2)
	assert.Equal(t, []string{"three", "four"}, []string{rest[0].Body, rest[1].Body})
	_, err = w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, first[0].ID, 10)
	assert.ErrorIs(t, err, listfilter.ErrToken)
}

func TestTaskStore_ATaskThatDoesNotOpenIsDeletedByItsAskerAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasksealedshut")
	made, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID, Accountable: w.cara.ID,
	})
	require.NoError(t, err)
	damage(t, w, "tasks", "text", made.ID)

	// Who is accountable is in the sealed head alone.
	for _, who := range []task.Actor{w.bob, w.cara} {
		err := w.tasks.Delete(ctx, w.org, who, made.ID)
		assert.ErrorContains(t, err, "does not open")
		assert.NotErrorIs(t, err, rules.ErrParty)
	}
	require.NoError(t, w.tasks.Delete(ctx, w.org, w.ada, made.ID))

	// Who a bot asked for is in the sealed head too, so its row says of
	// nobody that they asked.
	requested, err := w.store.Request(ctx, w.org, grnOf("user", "tasksealedshut-cara"), offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	bot := task.Actor{ID: requested.GRN.String(), Bot: true, Owner: w.cara.ID}
	theirs, err := w.tasks.Make(ctx, w.org, bot, task.Draft{
		ID: uuid.NewString(), Title: "Count", RequestedBy: w.cara.ID,
	})
	require.NoError(t, err)
	damage(t, w, "tasks", "text", theirs.ID)
	for _, who := range []task.Actor{w.cara, bot} {
		assert.ErrorContains(t, w.tasks.Delete(ctx, w.org, who, theirs.ID), "does not open")
	}
}
