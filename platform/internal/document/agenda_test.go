package document_test

import (
	"strings"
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

func TestNodeDraftPrepare_GivesAScheduleAndATodoTheirOwnFields(t *testing.T) {
	d, err := document.NodeDraft{Name: "Weekly sync", Type: document.NodeSchedule}.Prepare(nil, alice, now)
	require.NoError(t, err)
	require.NotNil(t, d.Schedule)
	assert.Equal(t, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), d.Schedule.Start)
	assert.Empty(t, d.Schedule.Attendees)
	assert.Nil(t, d.Todo)

	d, err = document.NodeDraft{Name: "Copy", Type: document.NodeTodo}.Prepare(nil, alice, now)
	require.NoError(t, err)
	require.NotNil(t, d.Todo)
	assert.Equal(t, document.Todo{Accountable: alice, Status: document.TodoPlanned, Runs: []document.TodoRun{}}, *d.Todo)

	_, err = document.NodeDraft{Name: "p", Schedule: &document.Schedule{Start: now}}.Prepare(nil, alice, now)
	assert.ErrorIs(t, err, document.ErrSchedule)
	_, err = document.NodeDraft{Name: "p", Todo: &document.Todo{}}.Prepare(nil, alice, now)
	assert.ErrorIs(t, err, document.ErrTodo)
}

func TestScheduleValid_RefusesWhatNoScheduleHolds(t *testing.T) {
	end := now.Add(time.Hour)
	in := time.FixedZone("KST", 9*3600)
	s, err := document.Schedule{Start: now.In(in), End: &end, Attendees: []string{alice, loa}}.Valid()
	require.NoError(t, err)
	assert.Equal(t, time.UTC, s.Start.Location())
	assert.Equal(t, []string{alice, loa}, s.Attendees)

	early := now.Add(-time.Minute)
	many := make([]string, document.MaxAttendees+1)
	for i := range many {
		many[i] = grn.New(grn.RootOwner, "user", strings.Repeat("a", i+1)).String()
	}
	for name, bad := range map[string]document.Schedule{
		"no start":           {},
		"ends before":        {Start: now, End: &early},
		"twice":              {Start: now, Attendees: []string{alice, alice}},
		"not a participant":  {Start: now, Attendees: []string{"alice"}},
		"too many attendees": {Start: now, Attendees: many},
	} {
		_, err := bad.Valid()
		assert.ErrorIs(t, err, document.ErrSchedule, name)
	}
}

func TestTodoPrepare_TheAssigneeAnswersByDefault(t *testing.T) {
	td, err := document.Todo{Assignee: bob}.Prepare(alice, nil)
	require.NoError(t, err)
	assert.Equal(t, bob, td.Accountable, "a member assigned answers for it")

	td, err = document.Todo{Assignee: loa, Due: "2026-12-17"}.Prepare(alice, nil)
	require.NoError(t, err)
	assert.Equal(t, loa, td.Accountable, "a bot assigned answers for it")

	td, err = document.Todo{Due: "2026-12-17"}.Prepare(alice, nil)
	require.NoError(t, err)
	assert.Equal(t, alice, td.Accountable, "where it is assigned to no one its writer answers")

	td, err = document.Todo{Accountable: loa}.Prepare(alice, nil)
	require.NoError(t, err)
	assert.Equal(t, loa, td.Accountable, "the participant the editor names stays")

	_, err = document.Todo{Accountable: "alice"}.Prepare(alice, nil)
	assert.ErrorIs(t, err, document.ErrAccountable, "an accountable is a participant by GRN")

	for name, bad := range map[string]document.Todo{
		"status":   {Status: "later"},
		"due":      {Due: "Thursday"},
		"assignee": {Assignee: "bob"},
	} {
		_, err := bad.Prepare(alice, nil)
		assert.ErrorIs(t, err, document.ErrTodo, name)
	}
}

func TestApplyNode_ChangesAScheduleOrATodoAndKeepsTheRuns(t *testing.T) {
	runs := []document.TodoRun{{Bot: loa, At: now, Outcome: document.RunDone}}
	cur := document.Node{
		Path: "t", Name: "t", Type: document.NodeTodo, Version: 1, Properties: document.Properties{},
		Todo: &document.Todo{Assignee: loa, Accountable: alice, Status: document.TodoPlanned, Runs: runs},
	}
	next, err := document.ApplyNode(cur, nil, bob, document.NodeChange{Todo: &document.Todo{Assignee: loa, Accountable: alice, Status: document.TodoDone}}, noOld)
	require.NoError(t, err)
	assert.Equal(t, document.TodoDone, next.Todo.Status)
	assert.Equal(t, runs, next.Todo.Runs)
	assert.Equal(t, 2, next.Version)

	_, err = document.ApplyNode(cur, nil, bob, document.NodeChange{Todo: &document.Todo{Assignee: loa, Accountable: alice}}, noOld)
	assert.ErrorIs(t, err, document.ErrNoChange)
	_, err = document.ApplyNode(cur, nil, bob, document.NodeChange{Schedule: &document.Schedule{Start: now}}, noOld)
	assert.ErrorIs(t, err, document.ErrSchedule)

	meeting := document.Node{Path: "m", Name: "m", Type: document.NodeSchedule, Version: 1, Properties: document.Properties{}}
	next, err = document.ApplyNode(meeting, nil, bob, document.NodeChange{Schedule: &document.Schedule{Start: now, Attendees: []string{bob}}}, noOld)
	require.NoError(t, err)
	assert.Equal(t, []string{bob}, next.Schedule.Attendees)
}

func TestApplyRun_TakesTheAssigneeBotsRunsOnly(t *testing.T) {
	cur := document.Node{
		Path: "t", Name: "t", Type: document.NodeTodo, Version: 3,
		Todo: &document.Todo{Assignee: loa, Accountable: alice, Status: document.TodoDoing, Runs: []document.TodoRun{}},
	}
	next, err := document.ApplyRun(cur, loa, document.TodoRun{At: now, Outcome: document.RunFailed, Note: "registry refused"})
	require.NoError(t, err)
	assert.Equal(t, 4, next.Version)
	assert.Equal(t, loa, next.Editor)
	assert.Equal(t, []document.TodoRun{{Bot: loa, At: now, Outcome: document.RunFailed, Note: "registry refused"}}, next.Todo.Runs)

	_, err = document.ApplyRun(cur, grn.New("acme", "bot", "other").String(), document.TodoRun{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrNotAssignee)
	_, err = document.ApplyRun(cur, loa, document.TodoRun{Outcome: "maybe"})
	assert.ErrorIs(t, err, document.ErrRun)
	trashed := cur
	trashed.Path = ".trash/t"
	_, err = document.ApplyRun(trashed, loa, document.TodoRun{Outcome: document.RunDone})
	assert.ErrorIs(t, err, document.ErrReserved)

	full := cur
	full.Todo = &document.Todo{Assignee: loa, Accountable: alice, Status: document.TodoDoing}
	for i := range document.MaxRuns + 1 {
		full, err = document.ApplyRun(full, loa, document.TodoRun{At: now.Add(time.Duration(i) * time.Minute), Outcome: document.RunDone})
		require.NoError(t, err)
	}
	assert.Len(t, full.Todo.Runs, document.MaxRuns)
	assert.Equal(t, now.Add(time.Minute), full.Todo.Runs[0].At, "the oldest run is dropped")
}
