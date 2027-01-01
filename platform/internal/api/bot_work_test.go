package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

const workBot = "parcels"

// newRunWork is newRunTasks with a bot of the organization's.
func newRunWork(t *testing.T) (runReading, *runTasks) {
	t.Helper()
	d, tasks := newRunTasks(t)
	d.declared(t, workBot)
	return d, tasks
}

// declared puts a bot of the organization's under slug.
func (d runReading) declared(t *testing.T, slug string) grn.GRN {
	t.Helper()
	of := orgGRNOf(d.f.slug)
	g := grn.New(of.Identifier, bot.ServiceType, slug)
	require.NoError(t, d.f.bots.Create(t.Context(), &bot.Bot{GRN: g, Organization: of}))
	return g
}

// TestRun_WorkLeavesOutWhatBearsTheMark: a task by its own mark, one that
// waits with a question by the question's too, and never a row that names
// no task.
func TestRun_WorkLeavesOutWhatBearsTheMark(t *testing.T) {
	d, tasks := newRunWork(t)
	ours, theirs, asked := taskOf(4, false), taskOf(4, true), taskOf(4, false)
	ours.Head.Title, ours.Last.Note = "Our title", "Counted"
	asked.Head.Title = "Asked"
	asked.Head.Status, asked.Head.Assignee = rules.StatusReview, userGRNOf(workBot).String()
	asked.Questions = []task.Asked{{By: asked.Head.Assignee, Question: rules.Question{Text: "Their question"}, Outside: true}}
	for _, one := range []*task.State{&ours, &theirs, &asked, nil} {
		tasks.work = append(tasks.work, task.Worked{Bot: userGRNOf(workBot).String(), At: time.Now(), Task: one})
	}
	for _, path := range []string{"/work/waiting", "/bots/" + workBot + "/finished-tasks"} {
		rec := d.as(t, byItself, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
		rows := decodeBody[apigen.WorkTaskList](t, rec).Tasks
		require.Len(t, rows, 2, path)
		assert.Equal(t, "Our title", rows[0].Task.Title)
		assert.Equal(t, "Counted", *rows[0].Said)
		assert.Nil(t, rows[1].Task)
		assert.Nil(t, rows[1].Said)
		assert.Equal(t, "2", rec.Header().Get(leftOut), path)
		assert.Empty(t, d.held.marked, path)

		rec = d.as(t, byPerson, http.MethodGet, path, "")
		rows = decodeBody[apigen.WorkTaskList](t, rec).Tasks
		require.Len(t, rows, 4, path)
		assert.Equal(t, "Their question", *rows[2].Said)
		assert.Len(t, d.held.marked, 1, path)
	}
}

// heldTurns answers who wrote the turns a bot holds.
type heldTurns struct {
	chat.Cards
	askers []string
}

func (h heldTurns) Askers(context.Context, grn.GRN, grn.GRN) ([]string, error) { return h.askers, nil }

// TestWork_ABotIsToldOfATaskEveryoneWhoAskedItIsIn: and of none where it
// is not known who all of them are.
func TestWork_ABotIsToldOfATaskEveryoneWhoAskedItIsIn(t *testing.T) {
	d, tasks := newRunWork(t)
	ada, bob := userGRNOf("ada").String(), userGRNOf("bob").String()
	owner, itself := userGRNOf("member-sub").String(), d.bot.String()

	d.held.askers = []string{ada, bob}
	require.Equal(t, http.StatusOK, d.as(t, byPerson, http.MethodGet, "/work/waiting", "").Code)
	assert.ElementsMatch(t, []string{ada, bob, owner, itself}, tasks.asked.Named, "in a run, everyone who asked in it")
	assert.Equal(t, itself, tasks.asked.Who)
	d.held.askers = nil
	require.Equal(t, http.StatusOK, d.as(t, byPerson, http.MethodGet, "/work/waiting", "").Code)
	assert.Empty(t, tasks.asked.Named, "a run nobody is known to have asked")

	for _, c := range []struct{ askers, want []string }{
		{nil, []string{owner, itself}},
		{[]string{ada}, []string{ada, owner, itself}},
		{[]string{ada, bob}, nil},
	} {
		d.f.server.WithChatCards(heldTurns{askers: c.askers})
		rec := d.send(t, http.MethodGet, d.f.path("/work/waiting"), "", d.issueFor(t, d.bot, org.ActionBotRead, org.ActionTaskRead), d.proving)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.ElementsMatch(t, c.want, tasks.asked.Named, "asked by %v", c.askers)
	}

	rec := d.send(t, http.MethodGet, d.f.path("/work/waiting"), "", d.issueFor(t, d.bot, org.ActionBotRead), d.proving)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, tasks.asked.Named, "its token is not for reading tasks")
}

// TestWork_IsOfTheBotsTheReaderSees, and who may read no task is told of
// none.
func TestWork_IsOfTheBotsTheReaderSees(t *testing.T) {
	d, tasks := newRunWork(t)
	seen, hidden := grn.New(orgGRNOf(d.f.slug).Identifier, bot.ServiceType, workBot), d.declared(t, "hidden")
	d.f.probe = func(q policydecision.Question) bool { return q.Resource != hidden }

	require.Equal(t, http.StatusOK, d.as(t, byPerson, http.MethodGet, "/work/waiting", "").Code)
	assert.Equal(t, []string{seen.String()}, tasks.asked.Bots)
	assert.True(t, tasks.asked.DoneSince.IsZero())
	assert.Equal(t, http.StatusNotFound, d.as(t, byPerson, http.MethodGet, "/bots/hidden/finished-tasks", "").Code)
	assert.Equal(t, http.StatusNotFound, d.as(t, byPerson, http.MethodGet, "/bots/nobody/finished-tasks", "").Code)
	require.Equal(t, http.StatusOK, d.as(t, byPerson, http.MethodGet, "/bots/"+workBot+"/finished-tasks", "").Code)
	assert.Equal(t, []string{seen.String()}, tasks.asked.Bots)
	assert.WithinDuration(t, time.Now().AddDate(0, 0, -30), tasks.asked.DoneSince, 2*time.Hour)

	d.f.probe = func(q policydecision.Question) bool { return q.Action != org.ActionTaskRead }
	require.Equal(t, http.StatusOK, d.as(t, byPerson, http.MethodGet, "/work/waiting", "").Code)
	assert.Empty(t, tasks.asked.Named)
}
