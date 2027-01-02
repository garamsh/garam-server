package integration_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/task"
)

func (w startWorld) forgets() []string {
	w.t.Helper()
	page, err := listfilter.ParsePage(nil, nil, chat.ForgetPageSize)
	require.NoError(w.t, err)
	names, _, err := w.chats().Forgets(w.t.Context(), w.bot, page)
	require.NoError(w.t, err)
	return names
}

func (w startWorld) namesKept() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM bot_task_conversations WHERE bot_grn = $1`, w.bot.String())
}

// A task's work has a conversation, which deleting the task has
// forgotten, also once the run that named it was removed.
func TestTaskForget_DeletingATaskHasItsConversationForgotten(t *testing.T) {
	w := newStartWorld(t, "forgettask", botrun.Limits{})
	conversations := map[string]string{}
	var gone, stays task.State
	for _, made := range []*task.State{&gone, &stays} {
		*made = w.give(w.ada)
		turn, ok := w.poll("")
		require.True(t, ok)
		conversations[made.ID] = turn.Context
		w.done(turn)
	}
	require.Len(t, conversations, 2)
	require.Equal(t, 2, w.namesKept())
	execSQL(t, w.pool, `DELETE FROM bot_runs`)
	assert.Empty(t, w.forgets())

	require.NoError(t, w.tasks.Delete(w.by(w.ada), w.org, w.ada, gone.ID))

	assert.Equal(t, []string{conversations[gone.ID]}, w.forgets())
	assert.Equal(t, 1, w.namesKept(), "the other task's is kept: "+stays.ID)
	require.NoError(t, w.chats().Forgot(t.Context(), w.bot, conversations[gone.ID]))
	assert.Empty(t, w.forgets())
}

func TestTaskForget_NothingIsKeptForABotThatIsGone(t *testing.T) {
	w := newStartWorld(t, "forgetgone", botrun.Limits{})
	w.give(w.ada)
	turn, ok := w.poll("")
	require.True(t, ok)
	w.done(turn)
	require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))
	assert.Equal(t, 1, w.namesKept(), "a bot that is placed keeps them")

	execSQL(t, w.pool, `DELETE FROM bot_declarations WHERE id = $1`, w.bot.Identifier)
	require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))
	assert.Zero(t, w.namesKept())
}

// A name kept as its task was deleted is found by the sweep.
func TestTaskForget_ANameLeftWithoutATaskIsForgotten(t *testing.T) {
	w := newStartWorld(t, "forgetleft", botrun.Limits{})
	var left string
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_task_conversations
		(org_grn, task_id, bot_grn, conversation) VALUES ($1, gen_random_uuid(), $2, gen_random_uuid())
		RETURNING conversation::text`, w.org.String(), w.bot.String()).Scan(&left))

	require.NoError(t, w.chats().EndOrphanedTurns(t.Context()))

	assert.Equal(t, []string{left}, w.forgets())
	assert.Zero(t, w.namesKept())
}
