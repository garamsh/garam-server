package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// bot is a personal bot of cara's, active in the organization.
func (w rowWorld) bot(t *testing.T) task.Actor {
	t.Helper()
	ctx := context.Background()
	cara, err := grn.Parse(w.cara.ID)
	require.NoError(t, err)
	requested, err := w.store.Request(ctx, w.org, cara, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	return task.Actor{ID: requested.GRN.String(), Bot: true, Owner: w.cara.ID}
}

// A maker who is not in its task is answered what it sent, and nothing
// written since.
func TestTaskStore_AMakerOutsideItsTaskIsAnsweredItsDraftAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskmaker")
	bot := w.bot(t)
	bot.Messages = true
	draft := task.Draft{ID: uuid.NewString(), Title: "Order tape", Assignee: w.bob.ID, RequestedBy: w.cara.ID}
	made, err := w.tasks.Make(ctx, w.org, bot, draft)
	require.NoError(t, err)
	require.NotContains(t, made.People, bot.ID)
	_, err = w.tasks.Read(ctx, w.org, bot.ID, draft.ID)
	require.ErrorIs(t, err, task.ErrNotFound)

	w.move(t, w.bob, made, task.Step{Move: rules.MoveAsk, Note: "for your eyes", Ask: &rules.Question{Text: "Which tape?"}})

	got, err := w.tasks.Make(ctx, w.org, bot, draft)
	require.NoError(t, err)
	assert.Equal(t, int64(1), got.Version)
	assert.Equal(t, "Order tape", got.Head.Title)
	assert.Equal(t, rules.StatusPlanned, got.Head.Status)
	assert.Empty(t, got.Head.Next)
	assert.Empty(t, got.Questions)
	assert.Empty(t, got.Last.Note)
	assert.Equal(t, made.Last.ID, got.Last.ID)
	assert.Empty(t, got.People)

	got, err = w.tasks.Make(ctx, w.org, bot, task.Draft{ID: draft.ID})
	assert.ErrorIs(t, err, task.ErrID, "an empty draft under the ID")
	assert.Empty(t, got)
}

// The whole first draft tells a resend from another, at any version.
func TestTaskStore_AnotherDraftUnderAnIDIsRefusedAtAnyVersion(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskdigest")
	draft := task.Draft{ID: uuid.NewString(), Title: "Once", Assignee: w.bob.ID}
	made, err := w.tasks.Make(ctx, w.org, w.ada, draft)
	require.NoError(t, err)
	others := map[string]task.Draft{}
	other := draft
	other.Assignee = w.cara.ID
	others["assignee"] = other
	other = draft
	other.Accountable = w.cara.ID
	others["accountable"] = other
	other = draft
	other.RequestedBy = w.bob.ID
	others["requested by"] = other
	other = draft
	other.Origin = "page/" + uuid.NewString()
	others["origin"] = other
	other = draft
	other.Ask = &rules.Question{Text: "Today?"}
	others["question"] = other
	refused := func() {
		t.Helper()
		for name, d := range others {
			got, err := w.tasks.Make(ctx, w.org, w.ada, d)
			assert.ErrorIs(t, err, task.ErrID, name)
			assert.Empty(t, got, name)
		}
		again, err := w.tasks.Make(ctx, w.org, w.ada, draft)
		require.NoError(t, err)
		assert.Equal(t, draft.ID, again.ID)
	}
	refused()
	w.move(t, w.bob, made, task.Step{Move: rules.MoveTake})
	refused()

	got, err := w.tasks.Make(ctx, w.org, w.cara, draft)
	assert.ErrorIs(t, err, task.ErrID)
	assert.Empty(t, got, "another's task is not answered with the refusal")
}

// Whatever a task's people say, who left the organization, is suspended
// or is a bot that ended reaches nothing of it.
func TestTaskStore_WhoIsNoLongerOfTheOrganizationReachesNothing(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskgoneaway")
	bot := w.bot(t)
	made := w.given(t, bot.ID)
	accountable, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Watch", Assignee: w.bob.ID, Accountable: w.cara.ID,
	})
	require.NoError(t, err)

	require.NoError(t, w.store.End(ctx, mustGRN(t, bot.ID)))
	_, err = w.tasks.Read(ctx, w.org, bot.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound, "an ended bot")
	_, err = w.tasks.Move(ctx, w.org, bot, made.ID, task.Step{Move: rules.MoveTake, Over: made.Last.ID})
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "More"})
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound, "the owner of an ended bot is not in its task")
	_, err = w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "To the ended", Assignee: bot.ID})
	assert.ErrorIs(t, err, task.ErrOrg)

	_, err = w.orgs.SuspendMember(ctx, w.org, mustGRN(t, w.cara.ID), org.RoleMember)
	require.NoError(t, err)
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, accountable.ID)
	assert.ErrorIs(t, err, task.ErrNotFound, "a suspended member")
	_, err = w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "To them", Assignee: w.cara.ID})
	assert.ErrorIs(t, err, task.ErrOrg)
	_, err = w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "For them", RequestedBy: w.cara.ID})
	assert.ErrorIs(t, err, task.ErrOrg)

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, mustGRN(t, w.bob.ID), org.RoleMember))
	_, err = w.tasks.Read(ctx, w.org, w.bob.ID, accountable.ID)
	assert.ErrorIs(t, err, task.ErrNotFound, "a removed member")
}

func TestTaskStore_WhoATaskIsAskedForIsAMember(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskfor")
	bot := w.bot(t)
	eve := grnOf("user", "taskfor-eve")
	for name, who := range map[string]string{"an outsider": eve.String(), "a bot": bot.ID} {
		_, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "For", RequestedBy: who})
		assert.ErrorIs(t, err, task.ErrOrg, name)
	}
}

// A bot brings somebody in as accountable by the right to message alone,
// asks nothing on a task it is not in, and leaves no task without a
// person.
func TestTaskStore_WhatABotMayNotDoToATask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskbotnot")
	bot := w.bot(t)
	_, err := w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "Mine", Accountable: w.bob.ID})
	assert.ErrorIs(t, err, task.ErrMessage)

	bot.Messages = true
	_, err = w.tasks.Make(ctx, w.org, bot, task.Draft{
		ID: uuid.NewString(), Title: "For cara", Assignee: w.bob.ID, RequestedBy: w.cara.ID,
		Ask: &rules.Question{Text: "Now?"},
	})
	assert.ErrorIs(t, err, task.ErrOwnerQuestion)
}

// A write waits for the organization before it takes its task, so that a
// deletion of the organization, which holds the two in that order, never
// meets it in a circle.
func TestTaskStore_AWriteTakesTheOrganizationBeforeItsTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasklockorder")
	made := w.given(t, w.bob.ID)
	for name, write := range map[string]func() error{
		"a move": func() error {
			_, err := w.tasks.Move(ctx, w.org, w.bob, made.ID, task.Step{Move: rules.MoveTake, Over: made.Last.ID})
			return err
		},
		"an edit": func() error {
			title := "Weigh them"
			_, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Version: 1, Title: &title})
			return err
		},
		"a comment": func() error {
			_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "Said.")
			return err
		},
		"a comment's change": func() error {
			_, err := w.tasks.ChangeComment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "Said.")
			return err
		},
		"a deletion": func() error { return w.tasks.Delete(ctx, w.org, w.cara, made.ID) },
		"a withdrawal": func() error {
			_, err := w.tasks.Withdraw(ctx, w.org, w.bob, made.ID, uuid.NewString())
			return err
		},
	} {
		tx, err := w.pool.Begin(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		_, err = tx.Exec(ctx, `SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE`, w.org.String())
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- write() }()
		awaitLockWaiters(t, w.pool, tx, 1)
		quick, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		_, err = tx.Exec(quick, `SELECT 1 FROM tasks WHERE id = $1 FOR UPDATE`, made.ID)
		cancel()
		assert.NoError(t, err, "%s holds its task while it waits for the organization", name)
		require.NoError(t, tx.Rollback(ctx))
		<-done
	}
}

// A write that names somebody waits for a member's removal, which holds
// the organization's names, and reads them as they stand after it.
func TestTaskStore_ANameIsReadAfterAMembersRemoval(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskremoved")
	made := w.given(t, w.bob.ID)
	for name, write := range map[string]func() error{
		"a new task": func() error {
			_, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "To cara", Assignee: w.cara.ID})
			return err
		},
		"a move": func() error {
			_, err := w.tasks.Move(ctx, w.org, w.ada, made.ID,
				task.Step{Move: rules.MoveAssign, To: w.cara.ID, Over: made.Last.ID})
			return err
		},
	} {
		tx, err := w.pool.Begin(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.org.String())
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- write() }()
		awaitLockWaiters(t, w.pool, tx, 1)
		_, err = tx.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
			w.org.String(), w.cara.ID)
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))
		assert.ErrorIs(t, <-done, task.ErrOrg, name)
		execSQL(t, w.pool, `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`, w.cara.ID)
	}
}

// Who is in a task but not the one a write is for is refused it, and of
// two writes that meet, one is made.
func TestTaskStore_AWriteIsItsOwnPersonsAndMadeOnce(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskonce")
	for range 10 {
		made := w.given(t, w.bob.ID)
		asked := w.move(t, w.bob, made, task.Step{Move: rules.MoveAsk, To: w.cara.ID, Ask: &rules.Question{Text: "Which?"}})
		question := asked.Questions[0].ID
		_, err := w.tasks.Answer(ctx, w.org, w.ada, made.ID, question, nil, "mine")
		assert.ErrorIs(t, err, rules.ErrParty, "an answer by one not asked")
		_, err = w.tasks.Withdraw(ctx, w.org, w.cara, made.ID, question)
		assert.ErrorIs(t, err, rules.ErrParty, "a withdrawal by one who did not ask")

		errs := make(chan error, 2)
		go func() {
			_, err := w.tasks.Answer(ctx, w.org, w.cara, made.ID, question, nil, "this")
			errs <- err
		}()
		go func() {
			_, err := w.tasks.Withdraw(ctx, w.org, w.bob, made.ID, question)
			errs <- err
		}()
		first, second := <-errs, <-errs
		assert.True(t, (first == nil) != (second == nil), "%v, %v", first, second)

		over := w.given(t, w.bob.ID)
		for range 2 {
			go func() {
				_, err := w.tasks.Move(ctx, w.org, w.bob, over.ID, task.Step{Move: rules.MoveTake, Over: over.Last.ID})
				errs <- err
			}()
		}
		first, second = <-errs, <-errs
		assert.True(t, (first == nil) != (second == nil), "%v, %v", first, second)
	}
}

// Another organization's task under the same ID is not this one's.
func TestTaskStore_AnIDIsATasksWithinItsOrganization(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskorga")
	made := w.given(t, w.bob.ID)
	other := grnOf("org", "taskorgb")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "taskorgb")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, mustGRN(t, w.ada.ID), org.RoleMember)))
	_, err := w.tasks.Read(ctx, other, w.ada.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)
	theirs, err := w.tasks.Make(ctx, other, w.ada, task.Draft{ID: made.ID, Title: "Ours"})
	require.NoError(t, err)
	assert.Equal(t, "Ours", theirs.Head.Title)
}

// What the store wrote opens after its organization's key is rotated,
// which holds its places to the ones the rotation seals at.
func TestTaskStore_AWrittenTaskOpensAfterItsKeyIsRotated(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskrotate")
	made := w.given(t, w.bob.ID)
	asked := w.move(t, w.bob, made, task.Step{Move: rules.MoveAsk, Note: "n", Ask: &rules.Question{Text: "Which?"}})
	_, err := w.tasks.Answer(ctx, w.org, w.ada, made.ID, asked.Questions[0].ID, nil, "that one")
	require.NoError(t, err)
	before, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)

	pages := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	keys, err := pages.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := pages.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, pages.Seal(ctx))
	for _, table := range taskTables {
		assert.Zero(t, unopened(t, pages)[table], table)
		assert.Zero(t, underVersion(t, w.pool, table, 1), table)
	}

	after, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	assert.False(t, after.Unreadable)
	assert.Equal(t, before.Head, after.Head)
	assert.Equal(t, before.Text, after.Text)
	assert.Equal(t, before.Questions, after.Questions)
	assert.Equal(t, before.Last, after.Last)
}

// A deletion of the organization that meets moves of its tasks is made.
func TestTaskStore_AnOrganizationIsDeletedWhileItsTasksMove(t *testing.T) {
	ctx := context.Background()
	for range 10 {
		w := newRowWorld(t, "taskdelorg")
		made := w.given(t, w.bob.ID)
		moved := make(chan error, 1)
		go func() {
			_, err := w.tasks.Move(ctx, w.org, w.ada, made.ID,
				task.Step{Move: rules.MoveAssign, To: w.cara.ID, Over: made.Last.ID})
			moved <- err
		}()
		require.NoError(t, deleteOrg(ctx, orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)), w.org))
		if err := <-moved; err != nil {
			assert.ErrorIs(t, err, task.ErrNotFound)
		}
	}
}
