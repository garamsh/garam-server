package document_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func TestWithQuestions_PutsEachQuestionAfterItsLineAndTakesItOutAgain(t *testing.T) {
	names := map[string]string{"a": "Ada", "b": "Bob"}
	one, at := 1, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	asked := []document.Asked{
		{ID: "q1", By: "a", Question: cowork.Question{Text: "Which\nof them?", Buttons: []cowork.Button{{Label: "Red"}, {Label: "Blue", Note: "as before"}}},
			Answer: &document.Answered{Button: &one, By: "b"}},
		{ID: "q2", By: "b", Question: cowork.Question{Text: "When?"}, WithdrawnAt: &at},
		{ID: "q3", By: "nobody", Question: cowork.Question{Text: "Why?"}},
		{ID: "q4", By: "a", Question: cowork.Question{Text: "Who?"}, Answer: &document.Answered{Words: "Me", By: "b"}},
	}
	body := "one\n\n[](question:q1)\n\n[](question:other)\n[](question:q2)\nmid\n[](question:q3)\n[](question:q4)"
	read := document.WithQuestions(body, asked, names)
	assert.Equal(t, "one\n\n[](question:q1)\n\n> **Question** from Ada: Which\n> of them?\n>\n> - Red\n> - Blue: as before\n>\n> **Answer** from Bob: Blue\n\n"+
		"\n[](question:other)\n[](question:q2)\n\n> **Question** from Bob: When?\n>\n> Taken back.\n\nmid\n"+
		"[](question:q3)\n\n> **Question** from nobody: Why?\n>\n> Not answered yet.\n\n"+
		"[](question:q4)\n\n> **Question** from Ada: Who?\n>\n> **Answer** from Bob: Me\n\n", read)
	assert.Equal(t, body+"\n", document.WithoutQuestionText(read), "a bot that writes back what it read changes nothing")
	assert.Equal(t, "one\n\n\n[](node:x)\nmid\n", document.WithoutQuestions("one\n\n[](question:q1)\n\n[](node:x)\nmid\n"))
	assert.Equal(t, "one\n\n\nmid\n", document.WithoutQuestions("one\n\n[](question:q1)\n\n> **Question** from Ada: Which?\n\n\nmid\n"))

	quoted := "[](question:q1)\n\n> What a writer quoted\n"
	assert.Equal(t, quoted, document.WithoutQuestionText(quoted), "a writer's own quote stays")
	assert.False(t, document.HasQuestions("see [](question:q1) there\n"), "a question is drawn on a line of its own")
	assert.True(t, document.HasQuestions(body))
}
