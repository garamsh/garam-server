package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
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

// Whoever asked and then leaves the task has their open question taken
// back: they are told of no answer, and no answer gives them the task
// again.
func TestTaskInbox_WhoLeavesATaskTakesTheirQuestionWithThem(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxleft")
	ada, bob, cara := w.ada.ID, w.bob.ID, w.cara.ID

	made := w.given(t, ada)
	held, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &bob, Version: made.Version})
	require.NoError(t, err)
	asked := w.move(t, w.bob, held, task.Step{Move: rules.MoveAssign, To: cara, Ask: &rules.Question{Text: "Which?"}})
	require.Len(t, asked.Questions, 1)
	question := asked.Questions[0].ID
	inboxTaken(t, w)

	left, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &ada, Version: asked.Version})
	require.NoError(t, err)
	require.NotContains(t, left.People, bob)
	require.NotNil(t, left.Questions[0].WithdrawnAt)
	var parts []string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT parts FROM task_changes ORDER BY version DESC LIMIT 1`).Scan(&parts))
	assert.ElementsMatch(t, []string{task.PartAccountable, task.PartQuestion}, parts)

	_, err = w.tasks.Answer(ctx, w.org, w.cara, made.ID, question, nil, "that one")
	require.ErrorIs(t, err, task.ErrQuestionWithdrawn)
	assert.Empty(t, inboxTaken(t, w))
	_, err = w.tasks.Read(ctx, w.org, bob, made.ID)
	require.ErrorIs(t, err, task.ErrNotFound)
}

// One who gives a task away with a question, and is nothing else to it,
// leaves it by that move.
func TestTaskInbox_AQuestionOfOneWhoGivesTheTaskAwayIsTakenBack(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxaway")
	made := w.given(t, w.bob.ID)

	away := w.move(t, w.bob, made, task.Step{Move: rules.MoveAssign, To: w.cara.ID, Ask: &rules.Question{Text: "Which?"}})

	require.Len(t, away.Questions, 1)
	assert.NotNil(t, away.Questions[0].WithdrawnAt)
	_, err := w.tasks.Read(ctx, w.org, w.bob.ID, made.ID)
	require.ErrorIs(t, err, task.ErrNotFound)
}

// One who is still in the task, as a reader, keeps their question.
func TestTaskInbox_AQuestionStaysWhileItsAskerIsInTheTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxstays")
	ada, bob, cara := w.ada.ID, w.bob.ID, w.cara.ID
	made := w.given(t, ada)
	held, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &bob, Version: made.Version})
	require.NoError(t, err)
	read, err := w.tasks.SetReaders(ctx, w.org, w.ada, made.ID, []string{bob}, held.Version)
	require.NoError(t, err)
	asked := w.move(t, w.bob, read, task.Step{Move: rules.MoveAssign, To: cara, Ask: &rules.Question{Text: "Which?"}})

	stays, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &ada, Version: asked.Version})
	require.NoError(t, err)
	assert.Nil(t, stays.Questions[0].WithdrawnAt)

	gone, err := w.tasks.SetReaders(ctx, w.org, w.ada, made.ID, []string{}, stays.Version)
	require.NoError(t, err)
	assert.NotNil(t, gone.Questions[0].WithdrawnAt)
}

// A reopened task goes back to its assignee, who is told so.
func TestTaskInbox_AReopenedTaskIsARowForItsAssignee(t *testing.T) {
	w := newRowWorld(t, "taskinboxreopen")
	made := w.given(t, w.bob.ID)
	done := w.move(t, w.bob, made, task.Step{Move: rules.MoveFinish})
	inboxTaken(t, w)

	w.move(t, w.ada, done, task.Step{Move: rules.MoveReopen})

	assert.ElementsMatch(t, []string{w.bob.ID + " move"}, inboxTaken(t, w))
}

// A row is of one thing in one task: a comment ID used in two tasks is
// two things.
func TestTaskInbox_OneCommentIDInTwoTasksIsTwoRows(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxtwice")
	first, second := w.given(t, w.bob.ID), w.given(t, w.bob.ID)
	inboxTaken(t, w)
	comment := uuid.NewString()

	_, err := w.tasks.Comment(ctx, w.org, w.ada, first.ID, comment, "One.")
	require.NoError(t, err)
	_, err = w.tasks.Comment(ctx, w.org, w.ada, second.ID, comment, "Two.")
	require.NoError(t, err)

	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1`, w.bob.ID))
}

// An erased account's Inbox is erased, and a bot's of its owner with it.
func TestTaskInbox_AnErasedAccountLeavesNoRow(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxerased")
	w.given(t, w.bob.ID)
	w.given(t, w.cara.ID)
	accounts := accountpg.New(w.pool, keySpace(t, w.pool))
	_, _, err := accounts.Request(ctx, w.sender)
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = deletion_requested_at - interval '7 days',
		deletion_due_at = deletion_due_at - interval '7 days' WHERE grn = $1`, w.bob.ID)

	require.NoError(t, accounts.Erase(ctx, w.sender))

	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1`, w.bob.ID))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1`, w.cara.ID))
}

// The owner of a bot in a task is in it, and so keeps their question
// while the bot is.
func TestTaskInbox_AQuestionStaysWhileItsAskersBotIsInTheTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxowner")
	requested, err := w.store.Request(ctx, w.org, grnOf("user", "taskinboxowner-cara"), offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	ada, cara, bot := w.ada.ID, w.cara.ID, requested.GRN.String()

	made := w.given(t, ada)
	held, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &cara, Version: made.Version})
	require.NoError(t, err)
	asked := w.move(t, w.cara, held, task.Step{Move: rules.MoveAssign, To: bot, Ask: &rules.Question{Text: "Which?"}})

	stays, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &ada, Version: asked.Version})
	require.NoError(t, err)
	assert.Nil(t, stays.Questions[0].WithdrawnAt)
}

// A question answered already is not taken back as its asker leaves.
func TestTaskInbox_AnAnsweredQuestionStaysAsItsAskerLeaves(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxanswered")
	ada, bob, cara := w.ada.ID, w.bob.ID, w.cara.ID
	made := w.given(t, ada)
	held, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &bob, Version: made.Version})
	require.NoError(t, err)
	asked := w.move(t, w.bob, held, task.Step{Move: rules.MoveAssign, To: cara, Ask: &rules.Question{Text: "Which?"}})
	answered, err := w.tasks.Answer(ctx, w.org, w.cara, made.ID, asked.Questions[0].ID, nil, "that one")
	require.NoError(t, err)

	left, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Accountable: &ada, Version: answered.Version})
	require.NoError(t, err)

	assert.Nil(t, left.Questions[0].WithdrawnAt)
}

// A return and a finish go back to whoever is accountable too.
func TestTaskInbox_WhoIsAccountableIsToldOfAReturnAndAFinish(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskinboxanswers")
	ada, bob, cara := w.ada.ID, w.bob.ID, w.cara.ID
	made, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count", Assignee: bob, Accountable: cara,
	})
	require.NoError(t, err)
	inboxTaken(t, w)

	returned := w.move(t, w.bob, made, task.Step{Move: rules.MoveReturn, Note: "done"})
	assert.ElementsMatch(t, []string{ada + " move", cara + " move"}, inboxTaken(t, w))

	w.move(t, w.ada, returned, task.Step{Move: rules.MoveFinish})
	assert.ElementsMatch(t, []string{cara + " move"}, inboxTaken(t, w))
}
