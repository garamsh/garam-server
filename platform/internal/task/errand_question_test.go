package task_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/task"
)

// A question whose words did not open has no kind, and takes no answer.
func TestErrandQuestion_OneThatDidNotOpenTakesNoAnswer(t *testing.T) {
	answer := task.ErrandAnswer{Words: "go on"}
	assert.NoError(t, task.ErrandQuestion{Kind: task.ErrandAsksQuestion}.Takes(answer), "control")
	assert.ErrorIs(t, task.ErrandQuestion{}.Takes(answer), task.ErrErrandAnswer)
}

// A question a new conversation would meet again is not started over.
func TestErrandQuestion_NoStartOverWhereANewConversationMeetsTheSame(t *testing.T) {
	over := task.ErrandAnswer{Press: task.ErrandStartOver}
	q := task.ErrandQuestion{Kind: task.ErrandAsksReaders, Many: true}
	assert.NoError(t, q.Takes(over), "control")
	q.NoStartOver = true
	assert.ErrorIs(t, q.Takes(over), task.ErrErrandAnswer)
}
