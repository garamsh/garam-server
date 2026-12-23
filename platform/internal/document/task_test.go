package document_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
)

func value(t *testing.T, n document.Node, id string) string {
	t.Helper()
	raw, ok := n.Properties[id]
	if !ok {
		return ""
	}
	var s string
	require.NoError(t, json.Unmarshal(raw, &s))
	return s
}

// TestServerProperties_AreRefusedInEveryWriteThatNamesOne holds garam
// ADR-0377 decision 7 in the writes that carry values or a sheet. Each
// refusal has a value beside it that is let through.
func TestServerProperties_AreRefusedInEveryWriteThatNamesOne(t *testing.T) {
	for _, id := range []string{"next", "requested_by", "origin"} {
		mine, other := page("n", map[string]any{id: pAda}).Properties, page("n", map[string]any{"assignee": pAda}).Properties
		_, err := document.NodeDraft{Title: "x", Properties: mine}.Prepare(nil)
		assert.ErrorIs(t, err, document.ErrServerProperty, "making a page with %s", id)

		sheet := func(as string) *cowork.Sheet {
			return &cowork.Sheet{Properties: []cowork.Definition{{ID: cowork.PropertyID(as), Name: "Mine", Kind: cowork.KindText}}}
		}
		_, err = document.NodeDraft{Title: "x", Sheet: sheet(id)}.Prepare(nil)
		assert.ErrorIs(t, err, document.ErrServerProperty, "making a page whose sheet declares %s", id)

		cur := page("n", map[string]any{id: pAda})
		cur.Version = 1
		for name, raw := range map[string]string{"set": `"` + pBob + `"`, "cleared": `null`, "as it stands": `"` + pAda + `"`} {
			_, err = document.ApplyProperties(cur, nil, pAda, 1, map[string]json.RawMessage{id: json.RawMessage(raw)})
			assert.ErrorIs(t, err, document.ErrServerProperty, "%s %s", id, name)
		}
		_, err = document.ApplySheet(cur, nil, pAda, *sheet(id), 1)
		assert.ErrorIs(t, err, document.ErrServerProperty, "a sheet that declares %s", id)

		_, err = document.NodeDraft{Title: "x", Properties: other, Sheet: sheet("mine")}.Prepare(nil)
		require.NoError(t, err)
		_, err = document.ApplyProperties(cur, nil, pAda, 1, other)
		require.NoError(t, err)
		_, err = document.ApplySheet(cur, nil, pAda, *sheet("mine"), 1)
		require.NoError(t, err)
	}
}

// TestWritten_AStatusOrAnAssigneeSetAsAValueFollowsTheRulesOfAMove holds
// ADR-0377 decision 3 for a write that is no move.
func TestWritten_AStatusOrAnAssigneeSetAsAValueFollowsTheRulesOfAMove(t *testing.T) {
	write := func(before *document.Node, by string, props map[string]any) (document.Node, *document.TaskWrite) {
		t.Helper()
		next := page("n", props)
		next.Editor = by
		out, w, err := document.Written(before, next, false)
		require.NoError(t, err)
		return out, w
	}
	_, w := write(nil, pAda, map[string]any{"status": "doing"})
	assert.Nil(t, w, "a page with no assignee is no task")

	given, w := write(nil, pAda, map[string]any{"assignee": pBob, "next": pEve, "requested_by": pEve})
	assert.Equal(t, document.Moved{Kind: document.MovedChange, By: pAda, To: pBob}, w.Move)
	assert.Equal(t, pAda, value(t, given, "requested_by"), "whoever gives it asks for it")
	assert.Empty(t, value(t, given, "next"), "a value a move alone writes is not taken from the write")

	review, w := write(&given, pBob, map[string]any{"assignee": pBob, "status": "review"})
	assert.Equal(t, document.Moved{Kind: document.MovedChange, By: pBob}, w.Move)
	assert.Equal(t, pAda, value(t, review, "next"), "a review waits on whoever asked for it")

	_, w = write(&review, pBob, map[string]any{"assignee": pBob, "status": "review", "priority": "high"})
	assert.Nil(t, w, "another value moves no task")

	taken, w := write(&review, pEve, map[string]any{"assignee": pEve, "status": "review"})
	assert.Equal(t, pEve, w.Move.To)
	assert.Equal(t, "planned", value(t, taken, "status"), "one given to someone else is not begun")
	assert.Empty(t, value(t, taken, "next"))
	assert.Equal(t, pAda, value(t, taken, "requested_by"), "who first asked for it stays")

	begun, w := write(&given, pAda, map[string]any{"assignee": pEve, "status": "doing"})
	assert.Equal(t, "doing", value(t, begun, "status"), "a status written with a new assignee stands")
	require.NotNil(t, w.Given)
	assert.Equal(t, document.Moved{Kind: document.MovedChange, By: pAda, To: pEve, Status: cowork.StatusPlanned}, *w.Given, "after they were given it")
	assert.Equal(t, document.Moved{Kind: document.MovedChange, By: pAda}, w.Move)
	asks, _ := write(&given, pBob, map[string]any{"assignee": pEve, "status": "review"})
	assert.Equal(t, pAda, value(t, asks, "next"))
	same := page("n", map[string]any{"assignee": pEve, "status": "review"})
	same.Editor = pEve
	same, w, err := document.Written(&review, same, true)
	require.NoError(t, err)
	assert.Equal(t, "review", value(t, same, "status"), "and so does one named that it had")
	assert.Equal(t, pAda, value(t, same, "next"))
	assert.NotNil(t, w.Given)

	off, w := write(&review, pAda, map[string]any{"status": "review"})
	assert.Equal(t, document.MovedUnassign, w.Move.Kind)
	assert.Empty(t, value(t, off, "requested_by"))
	assert.Empty(t, value(t, off, "next"))

	_, w = write(&given, pAda, map[string]any{"assignee": pBob, "accountable": pEve})
	require.NotNil(t, w, "the index follows whoever answers for it")
	assert.Empty(t, w.Move.Kind, "and that is no move")

	old := page("n", map[string]any{"assignee": pBob})
	old.Author = pEve
	assert.Equal(t, pEve, document.TaskOf(old).RequestedBy, "one given before garam kept who asked was asked for by its maker")
}

// TestStep_GoesOverTheLastMoveAndByTheRules holds what a move is refused
// for beside lib/cowork's own rules.
func TestStep_GoesOverTheLastMoveAndByTheRules(t *testing.T) {
	n := page("n", map[string]any{"assignee": pBob, "requested_by": pAda})
	ask := &cowork.Question{Text: "Which?"}
	_, _, err := n.Step(pBob, "m-2", document.TaskStep{Move: cowork.MoveTake, Over: "m-1"})
	assert.ErrorIs(t, err, document.ErrTaskMoved)
	_, _, err = n.Step(pAda, "m-1", document.TaskStep{Move: cowork.MoveAssign, Over: "m-1", To: pAda, Ask: ask})
	assert.ErrorIs(t, err, cowork.ErrTaskTo, "nobody asks themselves")
	_, _, err = n.Step(pBob, "m-1", document.TaskStep{Move: cowork.MoveAsk, Over: "m-1"})
	assert.ErrorIs(t, err, cowork.ErrTaskNote, "an ask asks a question")

	next, w, err := n.Step(pBob, "m-1", document.TaskStep{Move: cowork.MoveAsk, Over: "m-1", Ask: ask})
	require.NoError(t, err)
	assert.Equal(t, document.Moved{Kind: "ask", By: pBob, To: pAda}, w.Move, "it goes to whoever asked for the task")
	assert.Equal(t, "review", value(t, next, "status"))
	assert.Equal(t, pAda, value(t, next, "next"))

	next, err = next.Asking(w, "q-1", *ask)
	require.NoError(t, err)
	assert.Equal(t, "[](question:q-1)\n", next.Body)
	next.Body = "one\n\n"
	next, err = next.Asking(w, "q-2", *ask)
	require.NoError(t, err)
	assert.Equal(t, "one\n\n[](question:q-2)\n", next.Body)
}
