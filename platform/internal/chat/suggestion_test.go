package chat_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/chat"
)

func TestSuggestions_AreAnsweredToTheirConversationAndAnswerAlone(t *testing.T) {
	var held chat.Suggestions
	mine := chat.Dialogue{Org: "org", Person: "me", Bot: "bot"}

	held.Hold(chat.Suggestion{Dialogue: mine, After: "reply-1", Text: "and the logs?"})

	assert.Equal(t, "and the logs?", held.After(mine, "reply-1"))
	assert.Empty(t, held.After(mine, "reply-2"), "a later message")
	assert.Empty(t, held.After(chat.Dialogue{Org: "org", Person: "you", Bot: "bot"}, "reply-1"), "another person")
	assert.Empty(t, held.After(chat.Dialogue{Org: "other", Person: "me", Bot: "bot"}, "reply-1"), "another organization")

	held.Forget(mine)

	assert.Empty(t, held.After(mine, "reply-1"))
}

func TestShowable_IsOneShortLine(t *testing.T) {
	assert.True(t, chat.Showable("로그도 보여 줘"))
	assert.True(t, chat.Showable(strings.Repeat("a", chat.MaxSuggestionBytes)))
	for name, text := range map[string]string{
		"empty": "", "blank": "  ", "two lines": "a\nb", "a control": "a\x1bb",
		"too long": strings.Repeat("a", chat.MaxSuggestionBytes+1), "not UTF-8": "a\xff",
	} {
		assert.False(t, chat.Showable(text), name)
	}
}
