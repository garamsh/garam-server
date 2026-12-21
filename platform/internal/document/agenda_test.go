package document_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/grn"
)

var (
	alice = grn.New(grn.RootOwner, "user", "alice").String()
	bob   = grn.New(grn.RootOwner, "user", "bob").String()
	loa   = grn.New("acme", "bot", "loa").String()
	now   = time.Date(2026, 12, 14, 9, 20, 0, 0, time.UTC)
)

func TestIsPerson_TellsAMemberFromABot(t *testing.T) {
	assert.True(t, document.IsPerson(alice))
	assert.False(t, document.IsPerson(loa))
	assert.False(t, document.IsPerson("alice"))
}

// page is a page holding the built-in values props.
func page(id string, props map[string]any) document.Node {
	p := document.Properties{}
	for k, v := range props {
		b, _ := json.Marshal(v)
		p[k] = b
	}
	return document.Node{ID: id, Title: id, Kind: document.NodePage, Properties: p, ChangedAt: now}
}

func TestApplyRun_TakesTheAssigneeBotsRunsOnly(t *testing.T) {
	cur := page("t", map[string]any{"assignee": loa, "status": "doing"})
	run, err := document.ApplyRun(cur, loa, document.Run{At: now, Outcome: document.RunFailed, Note: "registry refused"})
	require.NoError(t, err)
	assert.Equal(t, document.Run{Bot: loa, At: now, Outcome: document.RunFailed, Note: "registry refused"}, run)

	other := grn.New("acme", "bot", "other").String()
	_, err = document.ApplyRun(cur, other, document.Run{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee)
	_, err = document.ApplyRun(cur, loa, document.Run{Outcome: "maybe"})
	assert.ErrorIs(t, err, document.ErrRun)
	_, err = document.ApplyRun(page("u", nil), loa, document.Run{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee, "a page assigned to no one takes no run")
	person := page("v", map[string]any{"assignee": alice})
	_, err = document.ApplyRun(person, alice, document.Run{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee, "a person records no run")

	at := now
	trashed := cur
	trashed.TrashedAt = &at
	_, err = document.ApplyRun(trashed, loa, document.Run{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrReserved)
}

func TestAssigned_NotDoneNamingMeEarliestDueFirstUndatedLast(t *testing.T) {
	late := page("late", map[string]any{"assignee": alice, "due": map[string]any{"start": "2026-12-20"}})
	soon := page("soon", map[string]any{"accountable": alice, "due": map[string]any{"start": "2026-12-15"}, "status": "doing"})
	undated := page("undated", map[string]any{"assignee": alice})
	done := page("done", map[string]any{"assignee": alice, "status": "done"})
	notMine := page("bobs", map[string]any{"assignee": bob})
	attending := page("meeting", map[string]any{"attendees": []string{alice}})

	got := document.Assigned([]document.Node{undated, late, done, notMine, soon, attending}, alice)
	require.Len(t, got, 3)
	assert.Equal(t, []string{"soon", "late", "undated"}, []string{got[0].Node.ID, got[1].Node.ID, got[2].Node.ID})
	assert.Equal(t, []document.AgendaRole{document.AgendaAccountable}, got[0].Roles)
	assert.Equal(t, []document.AgendaRole{document.AgendaAssignee}, got[1].Roles)
}

func TestScheduled_MeetingsOfTheSpanNamingMeByAttendanceOrAssignment(t *testing.T) {
	meet := func(id, start string, who ...string) document.Node {
		return page(id, map[string]any{"when": map[string]any{"start": start}, "attendees": who})
	}
	in := meet("in", "2026-12-15T10:00:00Z", alice)
	out := meet("out", "2027-01-15T10:00:00Z", alice)
	other := meet("other", "2026-12-15T10:00:00Z", bob)
	assigned := page("assigned", map[string]any{"when": map[string]any{"start": "2026-12-14T08:00:00Z"}, "assignee": alice})

	from, to := now.Add(-24*time.Hour), now.Add(7*24*time.Hour)
	got, err := document.Scheduled([]document.Node{in, out, other, assigned}, alice, from, to)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "assigned", got[0].Node.ID, "the earliest first")
	assert.Equal(t, []document.AgendaRole{document.AgendaAttendee}, got[1].Roles)

	_, err = document.Scheduled(nil, alice, to, from)
	assert.ErrorIs(t, err, document.ErrAgendaSpan)
}

func TestAgendaPage_CutsByTheTokenAndRefusesAForeignOne(t *testing.T) {
	entries := make([]document.AgendaEntry, 5)
	first, next, err := document.AgendaPage(entries, 2, "")
	require.NoError(t, err)
	assert.Len(t, first, 2)
	assert.Equal(t, "2", next)
	last, next, err := document.AgendaPage(entries, 2, "4")
	require.NoError(t, err)
	assert.Len(t, last, 1)
	assert.Empty(t, next)
	for _, bad := range []string{"x", "-1", "9"} {
		_, _, err := document.AgendaPage(entries, 2, bad)
		assert.ErrorIs(t, err, document.ErrAgendaToken, bad)
	}
}
