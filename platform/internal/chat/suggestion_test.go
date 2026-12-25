package chat_test

import (
	"strings"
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

func TestShowable_IsOneShortLine(t *testing.T) {
	assert.True(t, chat.Showable("로그도 보여 줘"))
	assert.True(t, chat.Showable(strings.Repeat("a", chat.MaxSuggestionBytes)))
	for name, text := range map[string]string{
		"empty": "", "blank": "  ", "two lines": "a\nb", "a control": "a\x1bb",
		"too long": strings.Repeat("a", chat.MaxSuggestionBytes+1), "not UTF-8": "a\xff",
	} {
		assert.False(t, chat.Showable(text), name)
	}
	// Each changes how the line reads, or is read as nothing at all.
	for name, r := range map[string]rune{
		"a right-to-left override": '\u202e', "a zero-width space": '\u200b',
		"a line separator": '\u2028', "a paragraph separator": '\u2029',
		"a soft hyphen": '\u00ad', "a byte order mark": '\ufeff',
		"a tag letter": '\U000e0061', "private use": '\ue000', "unassigned": '\u0378',
		"a braille blank": '\u2800', "a Hangul filler": '\u3164',
		"a choseong filler": '\u115f', "a variation selector": '\ufe0f',
	} {
		assert.False(t, chat.Showable("ls "+string(r)+"-a"), name)
	}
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
