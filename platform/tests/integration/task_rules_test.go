package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	rules "github.com/garamsh/garam/lib/task"
)

func TestTaskStore_CommentsAreReadByThoseInTheTaskAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskoverheard")
	made := w.given(t, w.bob.ID)
	_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "Seen.")
	require.NoError(t, err)

	said, err := w.tasks.Comments(ctx, w.org, w.cara.ID, made.ID, "", 10)
	assert.ErrorIs(t, err, task.ErrNotFound)
	assert.Empty(t, said)
}

// A bot brings each it names in once, however many places name them, and
// a write that is refused brings in nobody.
func TestTaskStore_ABotCountsWhomItBringsInOnce(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskbrings")
	bot := w.bot(t)
	bot.Messages = true
	var counted [][]string
	bot.Admit = func(who []string) error {
		counted = append(counted, who)
		return nil
	}

	made, err := w.tasks.Make(ctx, w.org, bot, task.Draft{
		ID: uuid.NewString(), Title: "Order tape", Assignee: bot.ID, Accountable: w.cara.ID,
	})
	require.NoError(t, err)
	assert.Empty(t, counted, "its owner is no news to it")

	_, err = w.tasks.SetReaders(ctx, w.org, bot, made.ID, []string{w.bob.ID, grnOf("user", "taskbrings-nobody").String()}, made.Version)
	require.Error(t, err)
	_, err = w.tasks.SetReaders(ctx, w.org, bot, made.ID, []string{w.bob.ID}, made.Version+1)
	require.Error(t, err)
	assert.Empty(t, counted)

	_, err = w.tasks.SetReaders(ctx, w.org, bot, made.ID, []string{w.bob.ID, w.ada.ID}, made.Version)
	require.NoError(t, err)
	require.Len(t, counted, 1)
	assert.ElementsMatch(t, []string{w.bob.ID, w.ada.ID}, counted[0])

	counted = nil
	_, err = w.tasks.Make(ctx, w.org, bot, task.Draft{
		ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID, Accountable: w.bob.ID,
	})
	require.NoError(t, err)
	require.Len(t, counted, 1)
	assert.Equal(t, []string{w.bob.ID}, counted[0])
}

func TestTaskStore_ABotWithoutTheRightLearnsNothingOfWhomItNames(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskblind")
	bot := w.bot(t)
	made, err := w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: bot.ID})
	require.NoError(t, err)

	for name, who := range map[string]string{"a member": w.bob.ID, "no member": grnOf("user", "taskblind-nobody").String()} {
		_, err = w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: who})
		assert.ErrorIs(t, err, task.ErrMessage, "made for %s", name)
		_, err = w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: bot.ID, Accountable: who})
		assert.ErrorIs(t, err, task.ErrMessage, "answered for by %s", name)
		_, err = w.tasks.Move(ctx, w.org, bot, made.ID, task.Step{Move: rules.MoveAssign, Over: made.Last.ID, To: who})
		assert.ErrorIs(t, err, task.ErrMessage, "given to %s", name)
		_, err = w.tasks.Edit(ctx, w.org, bot, made.ID, task.Edit{Version: made.Version, Accountable: &who})
		assert.ErrorIs(t, err, task.ErrMessage, "handed to %s", name)
	}
}

func TestTaskStore_APageTokenNobodyWasGivenIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasktokens")
	made, other := w.given(t, w.bob.ID), w.given(t, w.bob.ID)
	for _, body := range []string{"one", "two"} {
		_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), body)
		require.NoError(t, err)
	}
	page, err := w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, "", 1)
	require.NoError(t, err)
	require.Len(t, page, 1)

	for name, token := range map[string]string{"words": "next", "a number": "1", "a forged one": "1.AAAA"} {
		_, err = w.tasks.Comments(ctx, w.org, w.bob.ID, made.ID, token, 10)
		assert.ErrorIs(t, err, listfilter.ErrToken, name)
		_, err = w.tasks.Moves(ctx, w.org, w.bob.ID, made.ID, token, 10)
		assert.ErrorIs(t, err, listfilter.ErrToken, "moves: %s", name)
	}
	_, err = w.tasks.Comments(ctx, w.org, w.bob.ID, other.ID, page[0].Next, 10)
	assert.ErrorIs(t, err, listfilter.ErrToken, "another task's")
	_, err = w.tasks.Moves(ctx, w.org, w.bob.ID, made.ID, uuid.NewString(), 10)
	assert.ErrorIs(t, err, listfilter.ErrToken, "a move the task does not have")
	_, err = w.tasks.Moves(ctx, w.org, w.bob.ID, made.ID, made.Last.ID, 10)
	assert.NoError(t, err)
}

func TestTaskStore_AWriteOverWhatDoesNotOpenIsAStateAndNoFault(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskshutcode")
	made := w.given(t, w.bob.ID)
	damage(t, w, "tasks", "text", made.ID)

	title := "Over it"
	_, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Version: made.Version, Title: &title})
	require.Error(t, err)
	assert.True(t, errorx.IsKind(err, errorx.KindFailedPrecondition), err)
}
