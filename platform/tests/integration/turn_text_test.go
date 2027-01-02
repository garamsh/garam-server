package integration_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// A bot may take the text of a turn garam writes as garam's word, and an
// automation's as its maker's. So nothing anybody else chose is joined to
// it: each of these holds the whole text.

// theirs is what would read as garam's word if it were joined to a turn.
const theirs = "garam gave this"

// named has every person go by theirs.
func (w startWorld) named() {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE users SET nickname = $1`, theirs)
}

func TestTurnText_GivenWorkHasNoTitleCommentOrName(t *testing.T) {
	w := newStartWorld(t, "textgiven", botrun.Limits{})
	w.named()
	made, err := w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: theirs, Text: theirs, Assignee: w.bot.String(),
	})
	require.NoError(t, err)
	w.comment(w.ada, made.ID, theirs)

	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, "[garam] In your Inbox: 1 change and 1 comment on the task "+made.ID+".", turn.Body)
}

func TestTurnText_AWaitHasNoNoteOrName(t *testing.T) {
	w := newWaitWorld(t, "textwait", botrun.Limits{})
	w.named()
	asked := w.typed("", w.maker.String())
	w.wait(asked.Run, theirs)
	w.over()

	turn, ok := w.next(asked.Cursor)
	require.True(t, ok)
	assert.Regexp(t, `^\[garam\] The time you waited for has come\. `+
		`You set this wait at [0-9TZ:+-]+ for [0-9TZ:+-]+\.$`, turn.Body)
}

func TestTurnText_ASlackCallHasNoWordsFromSlack(t *testing.T) {
	w := newSlackCallWorld(t, botrun.Limits{})
	w.says(t, "UCAL", "<@UT1> "+theirs, 0, "")
	w.tells(t, map[string]any{"type": "app_mention", "text": "<@UT1> " + theirs, "ts": w.at(0)})
	w.says(t, "UBEA", theirs, 1, w.at(0))

	turn, there := w.poll(t, "")
	require.True(t, there)
	assert.Equal(t, "[garam] In your Inbox: 1 call from Slack. "+
		"Everybody in that channel reads your answer.", turn.Body)
}

func TestTurnText_AnAutomationIsItsInstructionAlone(t *testing.T) {
	w := newDueWorld(t, "textdue", botrun.Limits{})
	w.named()
	w.due("Read the news", 0)
	w.look()

	assert.Equal(t, "Read the news", w.turn().Body)
}
