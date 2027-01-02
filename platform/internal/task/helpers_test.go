package task_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// helped is a task ada asked for and quiet, a bot of theirs, has.
func helped(quiet task.Actor, helpers, persons []string) task.State {
	return task.State{
		Record: task.Record{Version: 1, Head: task.Head{Title: "Count", Task: rules.Task{
			Status: rules.StatusPlanned, Assignee: quiet.ID, RequestedBy: quiet.ID, Helpers: helpers,
		}}},
		People:  append([]string{quiet.ID}, helpers...),
		Persons: persons,
	}
}

func TestHelpers_ABotBringsOneInOnlyWhereItMayMessageThem(t *testing.T) {
	quiet := task.Actor{ID: "grn:o/iam/bot/mine", Bot: true, Owner: ada.ID}
	named := draft()
	named.Helpers = []string{bob.ID}
	_, err := task.Make(named, quiet, task.Party{ID: ada.ID}, nil, []task.Party{bob})
	assert.ErrorIs(t, err, task.ErrMessage)
	_, err = helped(quiet, nil, nil).SetHelpers(quiet, []string{bob.ID}, []task.Party{bob}, nil)
	assert.ErrorIs(t, err, task.ErrMessage)

	quiet.Messages = true
	_, err = task.Make(named, quiet, task.Party{ID: ada.ID}, nil, []task.Party{bob})
	require.NoError(t, err)
	_, err = helped(quiet, nil, nil).SetHelpers(quiet, []string{bob.ID}, []task.Party{bob}, nil)
	require.NoError(t, err)
}

func TestHelpers_WhoIsBroughtInIsCounted(t *testing.T) {
	full := errors.New("no more today")
	var counted []string
	quiet := task.Actor{
		ID: "grn:o/iam/bot/mine", Bot: true, Owner: ada.ID, Messages: true,
		Admit: func(in []string) error { counted = in; return full },
	}
	named := draft()
	named.Helpers = []string{bob.ID}
	_, err := task.Make(named, quiet, task.Party{ID: ada.ID}, nil, []task.Party{bob})
	assert.ErrorIs(t, err, full)
	assert.Equal(t, []string{bob.ID}, counted)

	counted = nil
	_, err = helped(quiet, nil, nil).SetHelpers(quiet, []string{bob.ID}, []task.Party{bob}, nil)
	assert.ErrorIs(t, err, full)
	assert.Equal(t, []string{bob.ID}, counted)
}

func TestHelpers_ABotTakesTheLastPersonOffNoTask(t *testing.T) {
	quiet := task.Actor{ID: "grn:o/iam/bot/mine", Bot: true, Messages: true}
	s := helped(quiet, []string{bob.ID}, []string{bob.ID})
	_, err := s.SetHelpers(quiet, []string{}, nil, nil)
	assert.ErrorIs(t, err, task.ErrNoPerson)
	_, err = s.SetHelpers(quiet, []string{ada.ID}, []task.Party{{ID: ada.ID}}, nil)
	require.NoError(t, err, "another person comes in")
}
