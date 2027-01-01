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
	// ColumnErrandQuestion and ColumnErrandAnswer are what an errand's
	// bot asked its owner, and the answer.
	ColumnErrandQuestion = "task_errand_questions.said"
	ColumnErrandAnswer   = "task_errand_answers.said"
	// ColumnCommentPage is of no column: what a page token of a task's
	// comments is sealed as.
	ColumnCommentPage = "task_comments.page"
	// ColumnWorkPage is such a one: of a page of what bots have done or
	// wait with.
	ColumnWorkPage = "tasks.work_page"
)
