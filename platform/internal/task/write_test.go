package task_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

var (
	ada = task.Actor{ID: "grn:o/iam/user/ada"}
	// hand is a bot its organization runs, which may message people.
	hand  = task.Actor{ID: "grn:o/iam/bot/hand", Bot: true, Messages: true}
	other = task.Party{ID: "grn:o/iam/bot/other", Bot: true}
	bob   = task.Party{ID: "grn:o/iam/user/bob"}
)

func draft() task.Draft { return task.Draft{ID: "1", Title: "Count"} }

func TestMake_AnOrganizationsBotKeepsAPersonInItsTask(t *testing.T) {
	_, err := task.Make(draft(), hand, other, nil, nil)
	assert.ErrorIs(t, err, task.ErrNoPerson)

	for name, make := range map[string]func() (task.Change, error){
		"a person has it": func() (task.Change, error) { return task.Make(draft(), hand, bob, nil, nil) },
		"a personal bot has it": func() (task.Change, error) {
			return task.Make(draft(), hand, task.Party{ID: other.ID, Bot: true, Owner: bob.ID}, nil, nil)
		},
		"a person answers for it": func() (task.Change, error) { return task.Make(draft(), hand, other, &bob, nil) },
		"a person asked for it": func() (task.Change, error) {
			d := draft()
			d.RequestedBy = bob.ID
			return task.Make(d, hand, other, nil, nil)
		},
	} {
		_, err := make()
		assert.NoError(t, err, name)
	}
}

func TestMove_ABotKeepsAPersonInTheTaskItGivesOn(t *testing.T) {
	// The bot has the task from itself, and bob was asked in it.
	s := task.State{
		Record: task.Record{Head: task.Head{Task: rules.Task{Status: rules.StatusPlanned, Assignee: hand.ID, RequestedBy: hand.ID}}},
		Last:   task.Moved{ID: "m"},
		People: []string{hand.ID},
	}
	step := task.Step{Move: rules.MoveAssign, Over: "m", To: other.ID}
	_, err := s.Move(hand, step, &other)
	assert.ErrorIs(t, err, task.ErrNoPerson)

	_, err = s.Move(hand, task.Step{Move: rules.MoveAssign, Over: "m", To: bob.ID}, &bob)
	assert.NoError(t, err)

	s.People, s.Persons = []string{hand.ID, bob.ID}, []string{bob.ID}
	_, err = s.Move(hand, step, &other)
	assert.ErrorIs(t, err, task.ErrNoPerson, "bob is only asked, and hand's going leaves no party a person")
}

func TestMake_ABotBringsSomebodyInOnlyWhereItMayMessageThem(t *testing.T) {
	quiet := task.Actor{ID: "grn:o/iam/bot/mine", Bot: true, Owner: ada.ID}
	_, err := task.Make(draft(), quiet, bob, nil, nil)
	assert.ErrorIs(t, err, task.ErrMessage)

	for _, to := range []task.Party{{ID: ada.ID}, {ID: quiet.ID, Bot: true, Owner: ada.ID}} {
		_, err := task.Make(draft(), quiet, to, nil, nil)
		require.NoError(t, err, "itself and its owner are no news")
	}
}

func TestCheckComment_ABotMentionsAnotherThanAPartyOnlyWhereItMayMessageThem(t *testing.T) {
	quiet := task.Actor{ID: "grn:o/iam/bot/mine", Bot: true, Owner: ada.ID}
	s := task.State{
		Record: task.Record{Head: task.Head{Task: rules.Task{Status: rules.StatusPlanned, Assignee: quiet.ID, RequestedBy: ada.ID}}},
		People: []string{ada.ID, quiet.ID, bob.ID},
	}
	asked := "[@Bob](person:" + bob.ID + ")"
	assert.ErrorIs(t, s.CheckComment(quiet, asked), task.ErrMessage)
	assert.NoError(t, s.CheckComment(quiet, "[@Ada](person:"+ada.ID+")"))
	assert.NoError(t, s.CheckComment(hand, asked))
}

func TestEdit_ABotBringsSomebodyInOnlyWhereItMayMessageThem(t *testing.T) {
	quiet := task.Actor{ID: "grn:o/iam/bot/mine", Bot: true, Owner: ada.ID}
	s := task.State{
		Record: task.Record{Version: 1, Head: task.Head{Title: "Count", Task: rules.Task{
			// The bot asked for it, so it says who is accountable.
			Status: rules.StatusPlanned, Assignee: ada.ID, RequestedBy: quiet.ID,
		}}},
		People: []string{ada.ID, quiet.ID},
	}
	_, err := s.Edit(quiet, task.Edit{Version: 1, Accountable: &bob.ID}, &bob, nil)
	assert.ErrorIs(t, err, task.ErrMessage)
	_, err = s.SetReaders(quiet, []string{bob.ID}, nil)
	assert.ErrorIs(t, err, task.ErrMessage)
	_, err = s.SetReaders(quiet, []string{ada.ID}, nil)
	require.NoError(t, err, "one already in the task is brought nowhere")

	quiet.Messages = true
	_, err = s.Edit(quiet, task.Edit{Version: 1, Accountable: &bob.ID}, &bob, nil)
	require.NoError(t, err)
	_, err = s.SetReaders(quiet, []string{bob.ID}, nil)
	require.NoError(t, err)
}

// Who has another question of the task to answer does not thereby answer
// their own, though the task's move would stay as it is.
func TestAnswer_NobodyAnswersTheirOwnQuestionWhileAnotherWaitsOnThem(t *testing.T) {
	ask := rules.Question{Text: "Which?"}
	s := task.State{
		Record:    task.Record{Head: task.Head{Task: rules.Task{Status: rules.StatusPlanned, Assignee: bob.ID, RequestedBy: ada.ID}}},
		Questions: []task.Asked{{ID: "own", By: bob.ID, Question: ask}, {ID: "theirs", By: ada.ID, Question: ask}},
		People:    []string{ada.ID, bob.ID},
	}
	_, err := s.Answer(task.Actor{ID: bob.ID}, "own", nil, "me")
	assert.ErrorIs(t, err, rules.ErrParty)
}

func TestMake_APersonAsksForTheirOwnTask(t *testing.T) {
	d := draft()
	d.RequestedBy = bob.ID
	_, err := task.Make(d, ada, bob, nil, nil)
	assert.ErrorIs(t, err, rules.ErrParty)
}

func TestMake_AnOrganizationsBotGivesItsTaskForWhoAskedIt(t *testing.T) {
	d := draft()
	d.Asker = bob.ID
	hand := hand
	hand.Messages = true

	c, err := task.Make(d, hand, other, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, bob.ID, c.Head.RequestedBy)
	unasked := d
	unasked.Asker = ""
	assert.Equal(t, unasked.Digest(), d.Digest(), "who asked is no part of what was sent")

	// The bot is in no such task, so it could not read the answer.
	d.Ask = &rules.Question{Text: "Today?"}
	_, err = task.Make(d, hand, other, nil, nil)
	assert.ErrorIs(t, err, task.ErrOwnerQuestion)

	// A bot with an owner takes nobody from its turns.
	personal := task.Actor{ID: hand.ID, Bot: true, Owner: "someone", Messages: true}
	c, err = task.Make(d, personal, other, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, personal.ID, c.Head.RequestedBy)
}
