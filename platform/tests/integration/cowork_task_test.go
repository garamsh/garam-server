package integration_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// taskWorld is an organization whose owner Ada gives tasks to its member
// Bob and to a bot of his.
type taskWorld struct {
	liveWorld
	t        *testing.T
	ada, bob string
}

func newTaskWorld(t *testing.T, name string) taskWorld {
	l := newLiveWorld(t, name)
	return taskWorld{liveWorld: l, t: t, ada: l.w.owner.String(), bob: l.w.sender.String()}
}

func (w taskWorld) give(by, to string, ask *cowork.Question) string {
	w.t.Helper()
	n, err := w.store.MakeTask(context.Background(), w.w.org, by, document.TaskDraft{
		Page: document.NodeDraft{
			Title: "Ship", Parent: w.page.ID, Body: text("one\n"), Given: document.Given{Reach: w.reach(w.page.ID)},
		},
		Assignee: to, RequestedBy: by, Ask: ask,
	})
	require.NoError(w.t, err)
	return n.ID
}

func (w taskWorld) reach(id string) string {
	w.t.Helper()
	reach, err := w.store.Reach(context.Background(), w.w.org, id)
	require.NoError(w.t, err)
	return reach
}

func (w taskWorld) task(id string) document.TaskPage {
	w.t.Helper()
	out, err := w.store.Tasks(context.Background(), w.w.org, w.bob, []string{id})
	require.NoError(w.t, err)
	require.Len(w.t, out, 1)
	return out[0]
}

func (w taskWorld) step(by, id string, s document.TaskStep) error {
	s.Over = w.task(id).Last.ID
	return w.store.MoveTask(context.Background(), w.w.org, by, id, s)
}

// said answers what happened to a task, the first first, as the move
// and who made it.
func (w taskWorld) said(id string) []string {
	w.t.Helper()
	moves, err := w.store.Moves(context.Background(), w.w.org, id, "", 100)
	require.NoError(w.t, err)
	names := map[string]string{w.ada: "ada", w.bob: "bob"}
	out := []string{}
	for i := len(moves) - 1; i >= 0; i-- {
		out = append(out, names[moves[i].By]+" "+string(moves[i].Kind))
	}
	return out
}

func (w taskWorld) asked(id string) []document.Asked {
	w.t.Helper()
	out, err := w.store.Questions(context.Background(), w.w.org, id)
	require.NoError(w.t, err)
	return out
}

func (w taskWorld) named(who string, done bool) []string {
	w.t.Helper()
	rows, err := w.store.Named(context.Background(), document.TaskQuery{Who: parsed(w.t, who), Done: done, Max: 10})
	require.NoError(w.t, err)
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Page)
	}
	return out
}

func parsed(t *testing.T, id string) grn.GRN {
	t.Helper()
	g, err := grn.Parse(id)
	require.NoError(t, err)
	return g
}

var which = &cowork.Question{Text: "Which?", Buttons: []cowork.Button{{Label: "A", Kind: cowork.ButtonPrimary}, {Label: "B", Kind: cowork.ButtonDefault}}}

// TestCoworkTasks_AMoveIsKeptWithItsQuestionItsLineAndTheIndex follows a
// task from its giving to its end (garam ADR-0377).
func TestCoworkTasks_AMoveIsKeptWithItsQuestionItsLineAndTheIndex(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "tasks")
	id := w.give(w.ada, w.bob, which)

	p := w.task(id)
	assert.Equal(t, cowork.Task{Status: cowork.StatusPlanned, Assignee: w.bob, RequestedBy: w.ada}, p.Task)
	require.Len(t, p.Questions, 1)
	q := p.Questions[0]
	assert.Equal(t, *which, q.Question)
	assert.Equal(t, "one\n\n[](question:"+q.ID+")\n", p.Node.Body, "the question's line is at the end of the body")
	assert.Equal(t, 1, p.Node.Version)
	assert.Equal(t, q.ID, p.Last.Question)
	assert.True(t, p.Asks(w.bob))
	assert.Equal(t, []string{id}, w.named(w.ada, false))
	assert.Equal(t, []string{id}, w.named(w.bob, false))

	err := w.store.MoveTask(ctx, w.w.org, w.bob, id, document.TaskStep{Move: cowork.MoveTake, Over: id})
	require.ErrorIs(t, err, document.ErrTaskMoved)
	require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveTake}))
	require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveProgress, Note: "half way"}))
	assert.Equal(t, 2, w.read(t, id).Version, "saying how it goes makes no version of the page")
	assert.Equal(t, "half way", w.task(id).Last.Note)

	_, err = w.store.AnswerQuestion(ctx, w.w.org, w.ada, id, q.ID, new(int), "")
	require.ErrorIs(t, err, cowork.ErrTaskParty, "nobody answers their own question")
	_, err = w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, q.ID, nil, "")
	require.ErrorIs(t, err, cowork.ErrAnswer)
	_, err = w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, q.ID, new(int), "")
	require.NoError(t, err)
	p = w.task(id)
	assert.Equal(t, cowork.StatusReview, p.Task.Status)
	assert.Equal(t, w.ada, p.Task.Next, "an answer hands it back to whoever asked for the task")
	assert.Equal(t, 0, *p.LastAnswered().Answer.Button)

	require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveFinish}))
	assert.NotNil(t, w.task(id).DoneAt)
	assert.Empty(t, w.named(w.bob, false))
	assert.Equal(t, []string{id}, w.named(w.bob, true))
	require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveReopen}))
	assert.Nil(t, w.task(id).DoneAt)
	assert.Equal(t, []string{"ada assign", "bob take", "bob progress", "bob answer", "ada finish", "ada reopen"}, w.said(id))

	moves, err := w.store.Moves(ctx, w.w.org, id, "", 2)
	require.NoError(t, err)
	older, err := w.store.Moves(ctx, w.w.org, id, moves[1].ID, 100)
	require.NoError(t, err)
	assert.Len(t, older, 4, "a page of the moves goes on after the one before")
}

// TestCoworkTasks_OfTwoAnswersAtOnceOneStands holds that a question has
// one answer, and that who came second is told what it says.
func TestCoworkTasks_OfTwoAnswersAtOnceOneStands(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskanswers")
	id := w.give(w.ada, w.bob, which)
	q := w.asked(id)[0]
	var wg sync.WaitGroup
	errs, stands := make([]error, 2), make([]*document.Asked, 2)
	for i := range 2 {
		wg.Go(func() { stands[i], errs[i] = w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, q.ID, &i, "") })
	}
	wg.Wait()
	first := 0
	if errs[0] != nil {
		first = 1
	}
	require.NoError(t, errs[first])
	require.ErrorIs(t, errs[1-first], document.ErrAnswered)
	require.NotNil(t, stands[1-first].Answer)
	assert.Equal(t, first, *stands[1-first].Answer.Button, "the second is told the answer that stands")
	assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_answers`))
	assert.Equal(t, q.Question, w.asked(id)[0].Question, "and the question is as it was sent")
}

// TestCoworkTasks_AWithdrawnQuestionTakesNoAnswer holds who takes a
// question back, and what it leaves.
func TestCoworkTasks_AWithdrawnQuestionTakesNoAnswer(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskwithdraw")
	id := w.give(w.ada, w.bob, which)
	q := w.asked(id)[0]
	_, err := w.store.WithdrawQuestion(ctx, w.w.org, w.bob, id, q.ID)
	require.ErrorIs(t, err, cowork.ErrTaskParty)
	_, err = w.store.WithdrawQuestion(ctx, w.w.org, w.ada, id, q.ID)
	require.NoError(t, err)
	_, err = w.store.WithdrawQuestion(ctx, w.w.org, w.ada, id, q.ID)
	require.NoError(t, err, "taken back once more it stands as it is")
	stands, err := w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, q.ID, new(int), "")
	require.ErrorIs(t, err, document.ErrQuestionWithdrawn)
	assert.NotNil(t, stands.WithdrawnAt)
	assert.Contains(t, w.read(t, id).Body, document.QuestionLine(q.ID), "its line stays")
	_, err = w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, id, new(int), "")
	require.ErrorIs(t, err, document.ErrUnknownQuestion)
	assert.Equal(t, []string{"ada assign", "ada withdraw"}, w.said(id))

	// The assignee who no longer asks goes on with it.
	require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveAsk, Ask: which}))
	_, err = w.store.WithdrawQuestion(ctx, w.w.org, w.bob, id, w.asked(id)[1].ID)
	require.NoError(t, err)
	assert.Equal(t, cowork.StatusDoing, w.task(id).Task.Status)
}

// TestCoworkTasks_WhateverChangesTheAssigneeTakesEveryOpenQuestionBack
// holds garam ADR-0380 in every write that changes one: a bot that takes
// over a task cannot answer what its owner was asked.
func TestCoworkTasks_WhateverChangesTheAssigneeTakesEveryOpenQuestionBack(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "tasktakeover")
	bot := w.bot(t).String()
	open := func(id string) int {
		n := 0
		for _, q := range w.asked(id) {
			if q.Open() {
				n++
			}
		}
		return n
	}
	patch := func(id string, to any) {
		raw, err := json.Marshal(to)
		require.NoError(t, err)
		_, err = w.store.SetProperties(ctx, w.w.org, w.bob, id, 0, map[string]json.RawMessage{"assignee": raw})
		require.NoError(t, err)
	}
	for name, change := range map[string]func(id string){
		"an assign": func(id string) {
			require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveAssign, To: bot}))
		},
		"a property":       func(id string) { patch(id, bot) },
		"an assignee gone": func(id string) { patch(id, nil) },
		"a revert": func(id string) {
			_, err := w.revert(t, w.bob, id, document.Revert{Version: 1})
			require.NoError(t, err)
			require.Equal(t, bot, w.task(id).Task.Assignee)
		},
		"a take-back": func(id string) {
			_, _, err := w.takeBack(t, w.bob, id, document.TakeBack{Principal: w.ada, Since: 1})
			require.NoError(t, err)
			require.Equal(t, bot, w.task(id).Task.Assignee)
		},
	} {
		// The first version is the bot's, so taking the page back there
		// gives it the task.
		id := w.give(w.ada, bot, nil)
		require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveAssign, To: w.bob, Ask: which}))
		require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveAsk, Ask: which}))
		require.Equal(t, 2, open(id), name)
		_, err := w.store.SetProperties(ctx, w.w.org, w.ada, id, 0, map[string]json.RawMessage{
			"assignee": json.RawMessage(`"` + w.bob + `"`), "due": json.RawMessage(`{"start":"2026-12-24"}`),
		})
		require.NoError(t, err)
		require.Equal(t, 2, open(id), "the same assignee leaves them")
		q := w.asked(id)[0]
		change(id)
		assert.Zero(t, open(id), name)
		_, err = w.store.AnswerQuestion(ctx, w.w.org, bot, id, q.ID, new(int), "")
		assert.ErrorIs(t, err, document.ErrQuestionWithdrawn, name)
	}
}

// TestCoworkTasks_ARevertLeavesWhatMovesAloneWrite holds ADR-0377
// decision 7 where a page goes back to before a value was so.
func TestCoworkTasks_ARevertLeavesWhatMovesAloneWrite(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskrevert")
	n, err := w.store.MakeTask(ctx, w.w.org, w.ada, document.TaskDraft{
		Page: document.NodeDraft{Title: "Ship"}, Assignee: w.bob, RequestedBy: w.ada, Origin: "chat:c-1",
	})
	require.NoError(t, err)
	values := func() map[string]string {
		out := map[string]string{}
		for _, id := range []string{"next", "requested_by", "origin"} {
			raw := w.read(t, n.ID).Properties[id]
			out[id] = string(raw)
		}
		return out
	}
	require.NoError(t, w.step(w.bob, n.ID, document.TaskStep{Move: cowork.MoveAsk, Ask: which}))
	asked := values()
	assert.Equal(t, map[string]string{"next": `"` + w.ada + `"`, "requested_by": `"` + w.ada + `"`, "origin": `"chat:c-1"`}, asked)
	title := "Shipped"
	_, err = w.store.ChangeNode(ctx, w.w.org, w.ada, n.ID, document.NodeChange{Title: &title, Version: w.read(t, n.ID).Version})
	require.NoError(t, err)
	title = "Again"
	_, err = w.store.ChangeNode(ctx, w.w.org, w.ada, n.ID, document.NodeChange{Title: &title, Version: w.read(t, n.ID).Version})
	require.NoError(t, err)
	_, err = w.revert(t, w.ada, n.ID, document.Revert{Version: 2})
	require.NoError(t, err)
	assert.Equal(t, asked, values(), "back to the ask they are as they were")

	// Version 1 had no one it waits on, and the task was not in review:
	// the status it goes back to is a change, whose rule takes next off.
	_, err = w.revert(t, w.ada, n.ID, document.Revert{Version: 1})
	require.NoError(t, err)
	assert.Equal(t, cowork.StatusPlanned, w.task(n.ID).Task.Status)
	assert.Equal(t, map[string]string{"next": "", "requested_by": `"` + w.ada + `"`, "origin": `"chat:c-1"`}, values())
	said := w.said(n.ID)
	assert.Equal(t, "ada change", said[len(said)-1], "and it is a move")

	// A page given to someone since goes back to before it was a task:
	// where it came from stays.
	plain := w.make(t, "Plain", "", "x\n")
	require.NoError(t, w.step2(w.ada, plain.ID, w.bob))
	_, err = w.revert(t, w.ada, plain.ID, document.Revert{Version: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{"ada assign", "ada unassign"}, w.said(plain.ID))
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_tasks WHERE node_id = '`+plain.ID+`'`))
}

// step2 gives a page that is no task to someone.
func (w taskWorld) step2(by, id, to string) error {
	return w.store.MoveTask(context.Background(), w.w.org, by, id, document.TaskStep{Move: cowork.MoveAssign, To: to})
}

// TestCoworkTasks_OnePutOffComesBackWithAMoveOfAnothers holds "later".
func TestCoworkTasks_OnePutOffComesBackWithAMoveOfAnothers(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "tasklater")
	id := w.give(w.ada, w.bob, nil)
	until := time.Now().Add(time.Hour)
	later := func(at time.Time) error { return w.store.DeferTask(ctx, w.w.org, w.bob, id, at) }
	require.ErrorIs(t, later(time.Now().Add(-time.Minute)), document.ErrTaskLater)
	require.ErrorIs(t, later(time.Now().Add(400*24*time.Hour)), document.ErrTaskLater)
	require.NoError(t, later(until))
	require.WithinDuration(t, until, *w.task(id).Later, time.Millisecond)
	require.NoError(t, w.step(w.bob, id, document.TaskStep{Move: cowork.MoveTake}))
	require.NotNil(t, w.task(id).Later, "one's own move leaves it")
	require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveFinish}))
	require.Nil(t, w.task(id).Later)
	require.NoError(t, later(until))
	require.NoError(t, later(time.Time{}))
	assert.Nil(t, w.task(id).Later)
	require.ErrorIs(t, w.store.DeferTask(ctx, w.w.org, w.bob, w.page.ID, until), cowork.ErrTask)
}

// TestCoworkTasks_AShareIsMadeOnlyForWhoWasAskedAbout holds that a task
// is given with a share of its page alone, in the move's transaction,
// and only while who reaches the page is who it was.
func TestCoworkTasks_AShareIsMadeOnlyForWhoWasAskedAbout(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskshare")
	id := w.give(w.ada, w.ada, nil)
	step := document.TaskStep{Move: cowork.MoveAssign, To: w.bob, Given: document.Given{
		Shares: []document.ShareDraft{{Recipient: w.bob, Role: document.RoleEdit}}, Reach: w.reach(id),
	}}
	_, err := w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{{Recipient: w.bob, Role: document.RoleView}}, nil)
	require.NoError(t, err)
	require.ErrorIs(t, w.step(w.ada, id, step), document.ErrGrant)
	shares := func() int {
		return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE node_id = '`+id+`' AND page_only AND role = 'edit'`)
	}
	assert.Zero(t, shares(), "a move refused shares nothing")
	assert.Equal(t, w.ada, w.task(id).Task.Assignee)
	step.Given.Reach = w.reach(id)
	require.NoError(t, w.step(w.ada, id, step))
	assert.Equal(t, 1, shares())
	step.Given.Reach = w.reach(id)
	step.Given.Shares[0].Role = document.RoleView
	require.NoError(t, w.step(w.ada, id, step))
	assert.Equal(t, 1, shares(), "a lesser role given later leaves the one held")

	made, err := w.store.MakeTask(ctx, w.w.org, w.ada, document.TaskDraft{
		Page: document.NodeDraft{Title: "Top"}, Assignee: w.bob, RequestedBy: w.ada,
		Listed: []document.ShareDraft{{Recipient: w.ada, Role: document.RoleManage}, {Recipient: w.bob, Role: document.RoleEdit}},
	})
	require.NoError(t, err)
	listed, err := w.store.ListedAbove(ctx, w.w.org, made.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{made.ID}, listed, "one made at the top is shared only to those listed")
}

// TestCoworkShares_OneOfThePageAloneStaysApart holds garam ADR-0377's
// share of a page alone in the list of a page: beside one of what is
// under it, never manage, no part of who manages a restricted page or of
// the list what is under it is held to, and not widened by a client that
// does not know of it.
func TestCoworkShares_OneOfThePageAloneStaysApart(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "sharealone")
	id := w.make(t, "Secret", "", "x\n").ID
	share := func(on string, listed *bool, drafts ...document.ShareDraft) ([]string, error) {
		t.Helper()
		out, err := w.store.SetShares(ctx, w.w.org, w.ada, on, drafts, listed)
		names := map[string]string{w.ada: "ada", w.bob: "bob"}
		held := []string{}
		for _, s := range out.Shares {
			line := names[s.Recipient] + " " + string(s.Role)
			if s.PageOnly {
				line += " alone"
			}
			held = append(held, line)
		}
		return held, err
	}
	bob := func(role document.ShareRole, alone, unsaid bool) document.ShareDraft {
		return document.ShareDraft{Recipient: w.bob, Role: role, PageOnly: alone, Unsaid: unsaid}
	}
	_, err := share(id, nil, bob(document.RoleManage, true, false))
	require.ErrorIs(t, err, document.ErrRole)
	held, err := share(id, nil, bob(document.RoleEdit, true, false))
	require.NoError(t, err)
	assert.Equal(t, []string{"bob edit alone"}, held)
	for _, role := range []document.ShareRole{document.RoleEdit, document.RoleView} {
		held, err = share(id, nil, bob(role, false, true))
		require.NoError(t, err)
		assert.Equal(t, []string{"bob " + string(role) + " alone"}, held, "a client that does not say leaves it so")
	}
	_, err = share(id, nil, bob(document.RoleManage, false, true))
	require.ErrorIs(t, err, document.ErrRole, "nor may it manage what is under the page")
	assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE page_only AND role = 'view'`), "what was held stands")
	held, err = share(id, nil, bob(document.RoleView, false, false), bob(document.RoleEdit, true, false))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bob view", "bob edit alone"}, held)
	held, err = share(id, nil, bob(document.RoleView, false, true), bob(document.RoleEdit, false, true))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"bob view", "bob edit alone"}, held, "nor widens one of two it sends back")
	held, err = share(id, nil, bob(document.RoleEdit, false, false))
	require.NoError(t, err)
	assert.Equal(t, []string{"bob edit"}, held, "one that says so does")
	_, err = share(id, nil, bob(document.RoleEdit, false, false), bob(document.RoleView, false, false))
	require.ErrorIs(t, err, document.ErrRecipient)

	listed := true
	child := w.make(t, "Under", id, "x\n").ID
	held, err = share(id, &listed, bob(document.RoleEdit, true, false))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"ada manage", "bob edit alone"}, held)
	_, err = share(child, nil, bob(document.RoleView, false, false))
	code, _, _ := errorx.CodeOf(err)
	assert.Equal(t, "cowork.outside_list", code, "the list above does not hold who has that page alone")
	page, err := w.store.SharedWith(ctx, w.bob)
	require.NoError(t, err)
	require.Len(t, page, 1)
	assert.Equal(t, "Secret", page[0].Name)
}

// TestCoworkShares_ABotTheOrganizationRunsIsListedAndGoesWithItsShares
// holds that a bot declared on a cluster is shared a page as any bot is,
// never to manage it, and that once it is gone nothing is shared with it,
// nor with the next bot of its name.
func TestCoworkShares_ABotTheOrganizationRunsIsListedAndGoesWithItsShares(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "sharedeclared")
	bot := placeClusterBot(t, w.w, "decl-sharedeclared").String()
	id, listed := w.make(t, "Secret", "", "x\n").ID, true
	share := func(role document.ShareRole) (document.Sharing, error) {
		return w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{
			{Recipient: w.ada, Role: document.RoleManage}, {Recipient: bot, Role: role}}, &listed)
	}
	_, err := share(document.RoleManage)
	require.ErrorIs(t, err, document.ErrRole)
	out, err := share(document.RoleEdit)
	require.NoError(t, err)
	require.Len(t, out.Shares, 2)
	assert.True(t, out.Shares[0].Bot || out.Shares[1].Bot)
	assert.Contains(t, out.Recipients, document.Recipient{ID: bot, Name: "decl-sharedeclared", Bot: true, Org: w.w.org.Identifier})
	shared := func() int {
		pages, err := w.store.SharedWith(ctx, bot)
		require.NoError(t, err)
		return len(pages)
	}
	assert.Equal(t, 1, shared())

	execSQL(t, w.w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = 'decl-sharedeclared'`)
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE recipient_grn = '`+bot+`'`))
	_, err = share(document.RoleEdit)
	require.ErrorIs(t, err, document.ErrRecipient)
	execSQL(t, w.w.pool, `UPDATE bot_declarations SET tombstoned = false, object = '{}'::jsonb WHERE id = 'decl-sharedeclared'`)
	assert.Zero(t, shared(), "one declared again starts with nothing")

	registered := w.bot(t).String()
	_, err = w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{{Recipient: registered, Role: document.RoleView}}, new(bool))
	require.NoError(t, err)
	execSQL(t, w.w.pool, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, registered)
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE recipient_grn = '`+registered+`'`))
}
