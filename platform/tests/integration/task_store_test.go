package integration_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	rules "github.com/garamsh/garam/lib/task"
)

type rowWorld struct {
	registrationWorld
	tasks *taskpg.Store
	// ada gives work, bob does it and cara is a member in none of it.
	ada, bob, cara task.Actor
}

func newRowWorld(t *testing.T, name string) rowWorld {
	t.Helper()
	ctx := context.Background()
	w := newRegistrationWorld(t, name)
	cara := grnOf("user", name+"-cara")
	require.NoError(t, w.users.Create(ctx, user.New(cara, "Cara")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, cara, org.RoleMember)))
	return rowWorld{
		registrationWorld: w,
		tasks:             taskpg.New(keySpace(t, w.pool).Scoped(seal.Tasks)),
		ada:               task.Actor{ID: w.owner.String()},
		bob:               task.Actor{ID: w.sender.String()},
		cara:              task.Actor{ID: cara.String()},
	}
}

// given is a task ada gives to whom.
func (w rowWorld) given(t *testing.T, to string) task.State {
	t.Helper()
	got, err := w.tasks.Make(context.Background(), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count the parcels", Text: "All of them.", Assignee: to,
	})
	require.NoError(t, err)
	return got
}

func (w rowWorld) move(t *testing.T, by task.Actor, s task.State, step task.Step) task.State {
	t.Helper()
	step.Over = s.Last.ID
	got, err := w.tasks.Move(context.Background(), w.org, by, s.ID, step)
	require.NoError(t, err)
	return got
}

func TestTaskStore_OnlyWhoIsInATaskReachesIt(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskreach")
	made := w.given(t, w.bob.ID)

	for _, who := range []task.Actor{w.ada, w.bob} {
		got, err := w.tasks.Read(ctx, w.org, who.ID, made.ID)
		require.NoError(t, err)
		assert.Equal(t, "Count the parcels", got.Head.Title)
		assert.Equal(t, "All of them.", got.Text)
	}
	_, err := w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Moves(ctx, w.org, w.cara.ID, made.ID, "", 10)
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Move(ctx, w.org, w.cara, made.ID, task.Step{Move: rules.MoveFinish, Over: made.Last.ID})
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Answer(ctx, w.org, w.cara, made.ID, uuid.NewString(), nil, nil, "yes")
	assert.ErrorIs(t, err, task.ErrNotFound)
	_, err = w.tasks.Withdraw(ctx, w.org, w.cara, made.ID, uuid.NewString())
	assert.ErrorIs(t, err, task.ErrNotFound)

	var head, text []byte
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT head, text FROM tasks WHERE id = $1`, made.ID).Scan(&head, &text))
	assert.False(t, bytes.Contains(head, []byte("parcels")) || bytes.Contains(text, []byte("All of them")))
}

func TestTaskStore_AnIDMakesOneTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskid")
	draft := task.Draft{ID: uuid.NewString(), Title: "Once", Assignee: w.bob.ID}
	first, err := w.tasks.Make(ctx, w.org, w.ada, draft)
	require.NoError(t, err)
	again, err := w.tasks.Make(ctx, w.org, w.ada, draft)
	require.NoError(t, err)
	assert.Equal(t, first.Last.ID, again.Last.ID, "the same draft makes no second task")

	_, err = w.tasks.Make(ctx, w.org, w.bob, draft)
	assert.ErrorIs(t, err, task.ErrID, "another maker")
	other := draft
	other.Title = "Twice"
	_, err = w.tasks.Make(ctx, w.org, w.ada, other)
	assert.ErrorIs(t, err, task.ErrID, "another task")

	_, err = w.pool.Exec(ctx, `DELETE FROM tasks WHERE id = $1`, draft.ID)
	require.NoError(t, err)
	_, err = w.tasks.Make(ctx, w.org, w.ada, draft)
	assert.ErrorIs(t, err, task.ErrID, "an ID a task had")
}

func TestTaskStore_AQuestionIsAnsweredOnceAndMovesTheTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskask")
	made := w.given(t, w.bob.ID)
	doing := w.move(t, w.bob, made, task.Step{Move: rules.MoveTake})

	_, err := w.tasks.Move(ctx, w.org, w.bob, made.ID, task.Step{Move: rules.MoveFinish, Over: made.Last.ID})
	assert.ErrorIs(t, err, task.ErrMoved, "over a move that is no longer the last")

	asked := w.move(t, w.bob, doing, task.Step{Move: rules.MoveAsk, To: w.cara.ID, Ask: &rules.Question{
		Text: "Which shelf?", Buttons: []rules.Button{{Label: "Top", Kind: rules.ButtonPrimary}},
	}})
	assert.Equal(t, rules.StatusReview, asked.Head.Status)
	assert.Equal(t, w.cara.ID, asked.Head.Next)
	require.Len(t, asked.Questions, 1)
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	require.NoError(t, err, "whoever is asked is in the task")

	button := 0
	question := asked.Questions[0].ID
	answered, err := w.tasks.Answer(ctx, w.org, w.cara, made.ID, question, &button, nil, "")
	require.NoError(t, err)
	assert.Equal(t, rules.StatusPlanned, answered.Head.Status)
	assert.Empty(t, answered.Head.Next)
	require.NotNil(t, answered.Questions[0].Answer)
	assert.Equal(t, w.cara.ID, answered.Questions[0].Answer.By)
	_, err = w.tasks.Answer(ctx, w.org, w.cara, made.ID, question, &button, nil, "")
	assert.ErrorIs(t, err, task.ErrAnswered)
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	require.NoError(t, err, "and stays in it once answered")

	all, err := w.tasks.Moves(ctx, w.org, w.ada.ID, made.ID, "", 10)
	require.NoError(t, err)
	kinds := []task.MoveKind{}
	for _, m := range all {
		kinds = append(kinds, m.Kind)
	}
	assert.Equal(t, []task.MoveKind{"answer", "ask", "take", "assign"}, kinds)
	rest, err := w.tasks.Moves(ctx, w.org, w.ada.ID, made.ID, all[1].ID, 10)
	require.NoError(t, err)
	assert.Equal(t, all[2:], rest)

	var changes []string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT array_agg(version || ' ' || via || ' ' || array_to_string(parts, ',') ORDER BY version)
		FROM task_changes WHERE task_id = $1`, made.ID).Scan(&changes))
	assert.Equal(t, []string{"1 person made", "2 person move", "3 person move,question", "4 person answer"}, changes)
}

func TestTaskStore_AGivenOnTaskTakesBackItsQuestions(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskgive")
	made := w.given(t, w.bob.ID)
	asked := w.move(t, w.bob, made, task.Step{Move: rules.MoveAsk, Ask: &rules.Question{Text: "Today?"}})
	given := w.move(t, w.ada, asked, task.Step{Move: rules.MoveAssign, To: w.cara.ID})

	require.Len(t, given.Questions, 1)
	assert.NotNil(t, given.Questions[0].WithdrawnAt)
	assert.Equal(t, rules.StatusPlanned, given.Head.Status)
	assert.NotContains(t, given.People, w.bob.ID)
	_, err := w.tasks.Read(ctx, w.org, w.bob.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound, "a former assignee who was asked nothing is out of it")

	_, err = w.tasks.Answer(ctx, w.org, w.ada, made.ID, given.Questions[0].ID, nil, nil, "yes")
	assert.ErrorIs(t, err, task.ErrQuestionWithdrawn)
}

func TestTaskStore_ATaskGoesToTheOrganizationAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskorg")
	outsider := grnOf("user", "taskorg-eve")
	require.NoError(t, w.users.Create(ctx, user.New(outsider, "Eve")))

	_, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "Away", Assignee: outsider.String()})
	assert.ErrorIs(t, err, task.ErrOrg)
	_, err = w.tasks.Make(ctx, w.org, w.ada, task.Draft{ID: uuid.NewString(), Title: "Away", Accountable: outsider.String()})
	assert.ErrorIs(t, err, task.ErrOrg)
	made := w.given(t, w.bob.ID)
	_, err = w.tasks.Move(ctx, w.org, w.ada, made.ID,
		task.Step{Move: rules.MoveAssign, To: outsider.String(), Over: made.Last.ID})
	assert.ErrorIs(t, err, task.ErrOrg)
}

func TestTaskStore_ABotsOwnerReadsItsTaskAndABotBringsInWithTheRightAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskbot")
	requested, err := w.store.Request(ctx, w.org, grnOf("user", "taskbot-cara"), offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	bot := requested.GRN
	asBot := task.Actor{ID: bot.String(), Bot: true, Owner: w.cara.ID}

	// ada gives cara's bot a task, which cara reads by being its owner.
	made := w.given(t, bot.String())
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	require.NoError(t, err)

	step := task.Step{Move: rules.MoveAsk, To: w.bob.ID, Over: made.Last.ID, Ask: &rules.Question{Text: "Where?"}}
	_, err = w.tasks.Move(ctx, w.org, asBot, made.ID, step)
	assert.ErrorIs(t, err, task.ErrMessage)
	asBot.Messages = true
	_, err = w.tasks.Move(ctx, w.org, asBot, made.ID, step)
	require.NoError(t, err)
}

// TestTaskStore_ADraftSentTwiceAtOnceMakesOneTask holds the second of
// two that met: it answers the first's task and not a refusal.
func TestTaskStore_ADraftSentTwiceAtOnceMakesOneTask(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasktwice")
	for range 20 {
		draft := task.Draft{ID: uuid.NewString(), Title: "Once", Assignee: w.bob.ID}
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				_, err := w.tasks.Make(ctx, w.org, w.ada, draft)
				errs <- err
			}()
		}
		require.NoError(t, <-errs)
		require.NoError(t, <-errs)
	}
}

func TestTaskStore_AWriteOfTheWordsNamesTheVersionItRead(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskedit")
	made := w.given(t, w.bob.ID)
	taken := w.move(t, w.bob, made, task.Step{Move: rules.MoveTake})

	first, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Version: made.Version, Title: ptr("Weigh them")})
	require.NoError(t, err, "a move since refuses no edit")
	assert.Equal(t, "Weigh them", first.Head.Title)
	assert.Equal(t, taken.MovedAt, first.MovedAt, "an edit is no move")
	_, err = w.tasks.Edit(ctx, w.org, w.bob, made.ID, task.Edit{Version: taken.Version, Text: ptr("Mine")})
	assert.ErrorIs(t, err, rules.ErrChanged)

	second, err := w.tasks.Edit(ctx, w.org, w.ada, made.ID, task.Edit{Version: first.Version, Text: ptr("Half of them.")})
	require.NoError(t, err)
	var changes []string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT array_agg(version || ' ' || array_to_string(parts, ',') ORDER BY version)
		FROM task_changes WHERE task_id = $1`, made.ID).Scan(&changes))
	assert.Equal(t, []string{"1 made", "2 move", "4 text,title"}, changes, "one writer's edits are one row")
	_, err = w.tasks.Edit(ctx, w.org, w.bob, made.ID, task.Edit{Version: first.Version, Due: ptr("2027-01-01")})
	assert.ErrorIs(t, err, rules.ErrChanged, "the merged row is after the version too")
	assert.Equal(t, "Half of them.", second.Text)
}

func TestTaskStore_AReaderReadsAndCommentsAndChangesNothing(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskreader")
	made := w.given(t, w.bob.ID)
	link := task.Link{Service: "cowork", Target: "grn:" + w.org.Identifier + ":cowork:page/1"}
	linked, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, link, made.Version)
	require.NoError(t, err)
	assert.Equal(t, []task.Link{link}, linked.Links)
	again, err := w.tasks.Link(ctx, w.org, w.ada, made.ID, link, made.Version)
	require.NoError(t, err, "a link the task has answers the task as it is")
	assert.Equal(t, linked.Version, again.Version)

	added, err := w.tasks.SetReaders(ctx, w.org, w.bob, made.ID, []string{w.cara.ID}, linked.Version)
	require.NoError(t, err)
	assert.Equal(t, []string{w.cara.ID}, added.Readers)
	_, err = w.tasks.SetReaders(ctx, w.org, w.bob, made.ID, []string{}, linked.Version)
	assert.ErrorIs(t, err, rules.ErrChanged)

	_, err = w.tasks.Edit(ctx, w.org, w.cara, made.ID, task.Edit{Version: added.Version, Title: ptr("Mine")})
	assert.ErrorIs(t, err, rules.ErrParty)
	_, err = w.tasks.Link(ctx, w.org, w.cara, made.ID, link, added.Version)
	assert.ErrorIs(t, err, rules.ErrParty)
	_, err = w.tasks.Unlink(ctx, w.org, w.cara, made.ID, link, added.Version)
	assert.ErrorIs(t, err, rules.ErrParty)
	_, err = w.tasks.SetReaders(ctx, w.org, w.cara, made.ID, nil, added.Version)
	assert.ErrorIs(t, err, rules.ErrParty)
	assert.ErrorIs(t, w.tasks.Delete(ctx, w.org, w.cara, made.ID), rules.ErrParty)
	assert.ErrorIs(t, w.tasks.Delete(ctx, w.org, w.bob, made.ID), rules.ErrParty, "nor the assignee")

	removed, err := w.tasks.SetReaders(ctx, w.org, w.bob, made.ID, []string{}, added.Version)
	require.NoError(t, err)
	assert.NotContains(t, removed.People, w.cara.ID)
	_, err = w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)

	require.NoError(t, w.tasks.Delete(ctx, w.org, w.ada, made.ID))
	_, err = w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	assert.ErrorIs(t, err, task.ErrNotFound)
}

func TestTaskStore_ACommentIsItsWritersAndSentOnce(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasksay")
	made := w.given(t, w.bob.ID)
	id := uuid.NewString()

	said, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Done by noon.")
	require.NoError(t, err)
	again, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Done by noon.")
	require.NoError(t, err)
	assert.Equal(t, said, again)
	_, err = w.tasks.Comment(ctx, w.org, w.ada, made.ID, id, "Done by noon.")
	assert.ErrorIs(t, err, task.ErrID)
	_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "[@Cara](person:"+w.cara.ID+")")
	assert.ErrorIs(t, err, rules.ErrMention)
	_, err = w.tasks.Comment(ctx, w.org, w.cara, made.ID, uuid.NewString(), "Me too")
	assert.ErrorIs(t, err, task.ErrNotFound)

	_, err = w.tasks.ChangeComment(ctx, w.org, w.ada, made.ID, id, "Not by noon.")
	assert.ErrorIs(t, err, rules.ErrCommentAuthor)
	changed, err := w.tasks.ChangeComment(ctx, w.org, w.bob, made.ID, id, "Done by one.")
	require.NoError(t, err)
	assert.NotNil(t, changed.EditedAt)

	all, err := w.tasks.Comments(ctx, w.org, w.ada.ID, made.ID, "", 10)
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.NotEmpty(t, all[0].Next)
	all[0].Next = ""
	assert.Equal(t, changed, all[0])
	got, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, got.Comments)
	assert.Equal(t, made.Version, got.Version, "a comment raises no version")

	require.NoError(t, w.tasks.DeleteComment(ctx, w.org, w.ada, made.ID, id), "whoever asked may delete it")
	_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, id, "Again")
	assert.ErrorIs(t, err, task.ErrID, "an ID a comment had")
}

func TestTaskStore_ATaskTakesNoCommentPastItsMost(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskfull")
	made := w.given(t, w.bob.ID)
	_, err := w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "One")
	require.NoError(t, err)
	_, err = w.pool.Exec(ctx, `INSERT INTO task_comments (org_grn, task_id, id, by_grn, said, key_version)
		SELECT org_grn, task_id, gen_random_uuid(), by_grn, said, key_version
		FROM task_comments, generate_series(2, $2) WHERE task_id = $1`, made.ID, rules.MaxComments)
	require.NoError(t, err)
	_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "One more")
	assert.ErrorIs(t, err, rules.ErrComments)
}
