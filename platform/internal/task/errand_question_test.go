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
