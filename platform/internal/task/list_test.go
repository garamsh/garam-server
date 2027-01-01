package task_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

func TestCounts_WhatOneGaveThemselvesAndHasNotBegunCallsOnlyWithAQuestion(t *testing.T) {
	head := task.Head{Task: rules.Task{Status: rules.StatusPlanned, Assignee: "ada", RequestedBy: "ada"}}
	var quiet, asked task.Counts
	quiet.Count(head, "", "ada", false)
	asked.Count(head, "", "ada", true)
	assert.Equal(t, 0, quiet.Yours)
	assert.Equal(t, 1, asked.Yours)
}
