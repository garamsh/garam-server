package document_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
)

// TestLinkTo_WritesALinkWhoseTextCannotEndEarly holds ADR-0298's link: a
// node's name is the text and `(node:<id>)` the target, and what would
// end the text or the line is left out of the name.
func TestLinkTo_WritesALinkWhoseTextCannotEndEarly(t *testing.T) {
	assert.Equal(t, "[Deploy recovery](node:n1)", document.LinkTo("Deploy recovery", "n1"))
	assert.Equal(t, "[a b c](node:n2)", document.LinkTo("[a]\nb c", "n2"))
	assert.Equal(t, "(node:n1)", document.LinkTarget("n1"))
	assert.Equal(t, "- [ ] [Check the copy](node:n3)", document.ActionItemLine(document.Node{ID: "n3", Name: "Check the copy"}))
}

func TestReferences_ReadNodeLinksAndMentionsFromMarkdownOnce(t *testing.T) {
	body := "# Plan\nSee [Roadmap](node:n-1) and [Roadmap](node:n-1), [docs](https://x.example) " +
		"and [Notes](node:n-2).\n[@Ada](person:grn:acme/iam/user/ada) asks [@Bot](person:grn:acme/iam/bot/b1)."
	assert.Equal(t, []string{"n-1", "n-2"}, document.Links(body))
	assert.Equal(t, []string{"grn:acme/iam/user/ada", "grn:acme/iam/bot/b1"}, document.Mentions(body))
	assert.Empty(t, document.Links("# node:n-1 is no link, nor is [x](node: n-1)"))
	assert.Equal(t, "(node:n-1)", document.LinkTarget("n-1"))
}

func TestWakes_CallOnWhomAChangeNewlyMentionsOrAssignsAndNeverTheEditor(t *testing.T) {
	bot, other, editor := "grn:acme/iam/bot/b1", "grn:acme/iam/bot/b2", "grn:acme/iam/user/ada"
	before := document.Node{Type: document.NodeTodo, Body: "for [@B1](person:" + bot + ")", Editor: editor,
		Properties: document.Properties{"Owner": editor}}
	after := before
	after.Body = before.Body + " and [@me](person:" + editor + ")"
	after.Properties = document.Properties{"Owner": editor, "Helpers": []any{bot, other}}

	assert.Equal(t, []document.Wake{
		{Who: bot, Reason: document.WakeAssigned}, {Who: other, Reason: document.WakeAssigned},
	}, document.Wakes(&before, after), "a mention kept wakes nobody again; the editor is never woken")

	page := after
	page.Type = document.NodePage
	assert.Empty(t, document.Wakes(&before, page), "a page's properties assign nobody")
	assert.Equal(t, []document.Wake{{Who: bot, Reason: document.WakeMentioned}}, document.Wakes(nil, page),
		"a new node calls on whom it mentions")
}

func TestStarts_IsAMeetingsEarliestTimeOfDay(t *testing.T) {
	meeting := document.Node{Type: document.NodeSchedule, Properties: document.Properties{
		"Day": "2026-12-14", "Start": "2026-12-14T10:00:00+09:00", "End": "2026-12-14T11:00:00+09:00",
	}}
	at, ok := document.Starts(meeting)
	assert.True(t, ok)
	assert.True(t, at.Equal(time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)))

	_, ok = document.Starts(document.Node{Type: document.NodeSchedule, Properties: document.Properties{"Day": "2026-12-14"}})
	assert.False(t, ok, "a date alone is no start")
	meeting.Type = document.NodeTodo
	_, ok = document.Starts(meeting)
	assert.False(t, ok, "only a meeting starts")
}

func TestReaches_KeepsEachBotToItsOwnMemoryDrawer(t *testing.T) {
	mine := document.MemoryOf("b1")
	assert.Equal(t, ".memory/b1", mine)
	assert.True(t, document.Reaches("Plans/A", ""))
	assert.False(t, document.Reaches(".memory/b1/note", ""), "a member reaches no memory")
	assert.True(t, document.Reaches(".memory/b1/note", mine))
	assert.True(t, document.Reaches(mine, mine))
	assert.False(t, document.Reaches(".memory/b2/note", mine), "nor a bot another's")
	assert.False(t, document.Reaches(".memory/b10", mine))
}
