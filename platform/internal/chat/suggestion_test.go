package chat_test

import (
	"testing"
	"time"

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

func TestSuggestions_AgeOutAndOneWithNoTextDropsAChats(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	held := chat.Suggestions{Now: func() time.Time { return now }}
	mine := chat.Dialogue{Org: "org", Person: "me", Bot: "bot"}
	said := chat.Suggestion{Dialogue: mine, After: "reply", Text: "and the logs?"}
	held.Hold(said)

	now = now.Add(24*time.Hour - time.Second)
	assert.Equal(t, said.Text, held.After(mine, "reply"))
	now = now.Add(time.Second)
	assert.Empty(t, held.After(mine, "reply"), "a day on")

	held.Hold(said)
	held.Hold(chat.Suggestion{Dialogue: mine})

	assert.Empty(t, held.After(mine, "reply"), "told the chat is gone")
}
