package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// inboxTaken answers the rows written since it was last asked, as
// "owner kind-of-thing", and forgets them.
func inboxTaken(t *testing.T, w rowWorld) []string {
	t.Helper()
	rows, err := w.pool.Query(context.Background(), `
		WITH gone AS (DELETE FROM inbox_rows RETURNING owner_grn, of_type, of_id)
		SELECT owner_grn || ' ' || coalesce(
			(SELECT 'comment' FROM task_comments c WHERE of_type = 'comment' AND c.id = of_id),
			(SELECT 'move' FROM task_moves m WHERE of_type = 'move' AND m.id = of_id), 'nothing')
		FROM gone`)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

// A move tells those it calls on or goes back to, a comment the parties
// and whoever it mentions, and neither tells who did it.
func TestTaskInbox_WhatHappensInATaskIsARowForThoseItIsNewsTo(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinbox")
	ada, bob, cara := w.ada.ID, w.bob.ID, w.cara.ID

	made := w.given(t, bob)
	var link string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT link FROM inbox_rows`).Scan(&link))
	assert.Equal(t, "grn:"+w.org.Identifier+"/iam/task/"+made.ID, link)
	assert.ElementsMatch(t, []string{bob + " move"}, inboxTaken(t, w))

	w.given(t, ada)
	assert.Empty(t, inboxTaken(t, w), "a task of one's own")

	took := w.move(t, w.bob, made, task.Step{Move: rules.MoveTake})
	assert.Empty(t, inboxTaken(t, w), "a taking is the task's to show")

	asked := w.move(t, w.bob, took, task.Step{Move: rules.MoveAsk, To: cara, Ask: &rules.Question{Text: "Which?"}})
	assert.ElementsMatch(t, []string{cara + " move"}, inboxTaken(t, w))

	answered, err := w.tasks.Answer(ctx, w.org, w.cara, made.ID, asked.Questions[0].ID, nil, "that one")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{bob + " move"}, inboxTaken(t, w))

	returned := w.move(t, w.bob, answered, task.Step{Move: rules.MoveReturn, Note: "done"})
	assert.ElementsMatch(t, []string{ada + " move"}, inboxTaken(t, w))

	w.move(t, w.ada, returned, task.Step{Move: rules.MoveFinish})
	assert.Empty(t, inboxTaken(t, w), "who finished it asked for it")

	comment := uuid.NewString()
	_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, comment, "Seen.")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{ada + " comment"}, inboxTaken(t, w))

	_, err = w.tasks.ChangeComment(ctx, w.org, w.bob, made.ID, comment, "Seen, [@Cara](person:"+cara+").")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{cara + " comment"}, inboxTaken(t, w))
}

// Who is no longer of the organization is told nothing, and a task's
// rows go with it.
func TestTaskInbox_RowsAreOfMembersAndGoWithTheirTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxgone")
	made := w.given(t, w.bob.ID)
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.bob.ID)
	inboxTaken(t, w)
	_, err := w.tasks.Comment(ctx, w.org, w.ada, made.ID, uuid.NewString(), "Still there?")
	require.NoError(t, err)
	assert.Empty(t, inboxTaken(t, w))

	other := w.given(t, w.cara.ID)
	require.NoError(t, w.tasks.Delete(ctx, w.org, w.ada, other.ID))
	assert.Empty(t, inboxTaken(t, w))
}
