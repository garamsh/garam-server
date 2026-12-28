// Package task keeps the tasks of an organization, which are the base's
// (ADR-0467).
package task

// The columns of a task's sealed values, as their bindings name them.
const (
	ColumnHead     = "tasks.head"
	ColumnText     = "tasks.text"
	ColumnMove     = "task_moves.said"
	ColumnQuestion = "task_questions.said"
	ColumnAnswer   = "task_answers.said"
	ColumnComment  = "task_comments.said"
)
