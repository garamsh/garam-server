package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// askWorld is a desk world whose bot asks its owner before it uses the
// connection "called".
type askWorld struct {
	deskWorld
	calls *connection.Calls
	store *connectionpg.Calls
	stack *calledStack
	log   *bytes.Buffer
}

func newAskWorld(t *testing.T, name string, limits botrun.Limits) askWorld {
	t.Helper()
	ctx := context.Background()
	w := askWorld{deskWorld: newDeskWorld(t, name, limits)}
	stack := calledStackOver(t, connectionStackOver(t, w.pool, w.org, grnOf("org", name+"-other")))
	stack.cfg.CallsPerMinute = 1000
	stack.service = connection.NewService(connectionpg.New(w.pool), stack.cfg)
	stack.connect(t, "called", "called")
	_, err := stack.service.SetAllowList(ctx, w.org, "called", connection.AllowList{All: true}, stack.ada)
	require.NoError(t, err)
	_, err = stack.service.SetBotConnection(ctx, w.org, "called", w.bot, connection.ValueAsk, stack.ada)
	require.NoError(t, err)
	w.log = &bytes.Buffer{}
	w.store = connectionpg.NewCalls(w.pool, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))).
		WithLogger(slog.New(slog.NewTextHandler(w.log, nil)))
	w.asks = connection.NewAsks(stack.service, w.store, &testRules{})
	w.stack = stack
	w.calls = connection.NewCalls(w.asks, w.runs)
	w.serve(w.givers, limits)
	return w
}

// ownRun is a run of a turn of the bot's owner.
func (w askWorld) ownRun() apigen.BotRunHeld {
	w.t.Helper()
	status, _, held, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "owner": true})
	require.Equal(w.t, http.StatusOK, status, body)
	return held
}

func (w askWorld) ask(run apigen.BotRunHeld) connection.Request {
	w.t.Helper()
	r := connection.Request{Org: w.org, Bot: w.bot, Run: run.Run, Connection: "called", Tool: "create",
		Arguments: json.RawMessage(`{"title":"the-secret-argument"}`), Why: "the-bots-why", ID: uuid.New()}
	c, err := w.calls.Make(context.Background(), r)
	require.NoError(w.t, err)
	require.Equal(w.t, connection.CallWaiting, c.State)
	return r
}

func (w askWorld) press(r connection.Request, press connection.Press) uuid.UUID {
	w.t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	require.NoError(w.t, w.pool.QueryRow(ctx, `SELECT id FROM connection_calls WHERE request_id = $1`, r.ID).Scan(&id))
	shown, err := w.calls.Get(ctx, w.org, w.owner, id)
	require.NoError(w.t, err)
	_, err = w.calls.Press(ctx, w.org, w.owner, id, shown.Revision, shown.Digest, press)
	require.NoError(w.t, err)
	return id
}

// answered is a run that asked once and was denied, with the row that
// tells of it.
func (w askWorld) answered(run apigen.BotRunHeld) string {
	w.t.Helper()
	before := w.rows()
	w.press(w.ask(run), connection.PressDeny)
	for _, row := range w.rows() {
		if !assert.ObjectsAreEqual(true, contains(before, row)) {
			return row
		}
	}
	require.FailNow(w.t, "no row tells of the answer")
	return ""
}

func contains(all []string, one string) bool {
	for _, a := range all {
		if a == one {
			return true
		}
	}
	return false
}

// The computer's order after an ask (ADR-0477 decision 10): a row for
// each call once the last is answered, one run for them, which reads
// what they came to.
func TestBotRunCalls_ARunFollowsTheAnswers(t *testing.T) {
	ctx := context.Background()
	w := newAskWorld(t, "deskasks", botrun.Limits{Org: 2, Bot: 2, Asker: 2})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	one, two := w.ask(first), w.ask(first)

	done := w.press(one, connection.PressAllow)
	assert.Empty(t, w.rows(), "one ask still waits")
	denied := w.press(two, connection.PressDeny)
	found := w.list("?started=false").Rows
	require.Len(t, found, 2)
	var rows, of []string
	for _, r := range found {
		rows, of = append(rows, r.Id), append(of, r.Of.Id)
		assert.Equal(t, apigen.InboxEvent, r.Kind)
		assert.Equal(t, apigen.InboxOfCall, r.Of.Type)
		assert.Equal(t, apigen.LinkPreviewHidden, r.Preview)
		assert.Nil(t, r.Title)
		assert.Nil(t, r.Line)
		assert.Nil(t, r.Ask)
		assert.Equal(t, apigen.OutsideWords(false), *r.Outside)
	}
	assert.ElementsMatch(t, []string{done.String(), denied.String()}, of)
	assert.Len(t, w.list("?started=false&link="+w.bot.String()).Rows, 2)
	assert.Empty(t, w.list("?started=true&link="+w.bot.String()).Rows)
	w.end(first, "done")

	id := uuid.NewString()
	status, _, run, body := w.beginWith(w.token, map[string]any{"id": id, "rows": rows})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotRunGiven, run.Kind)
	assert.Equal(t, askedOfRun(first), askedOfRun(run))
	require.NotNil(t, run.Follows)
	assert.Equal(t, first.Run, *run.Follows)
	assert.Equal(t, *first.Conversation, *run.Conversation)
	assert.ElementsMatch(t, rows, *run.Rows)
	assert.Empty(t, w.rows())
	assert.Len(t, w.list("?started=true&link="+w.bot.String()).Rows, 2)
	_, _, again, _ := w.beginWith(w.token, map[string]any{"id": id, "rows": rows})
	assert.Equal(t, run.Run, again.Run)
	assert.Equal(t, run.Follows, again.Follows)
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, "bot.started", reason)

	read, err := w.calls.Read(ctx, w.org, w.bot, run.Run, done)
	require.NoError(t, err)
	assert.Equal(t, connection.CallState("done"), read.State)
	_, held := w.renew(run)
	assert.True(t, held.Outside, "the run that read the service's words bears the mark")
	provider := []string{"called"}
	before, err := connectionpg.New(w.pool).ContentRead(ctx, w.org, []uuid.UUID{first.Run}, provider)
	require.NoError(t, err)
	require.NotEmpty(t, before[first.Run])
	after, err := connectionpg.New(w.pool).ContentRead(ctx, w.org, []uuid.UUID{run.Run}, provider)
	require.NoError(t, err)
	assert.Equal(t, before[first.Run], after[run.Run], "what the run that asked read is named in the one that follows")
	sent, err := w.calls.Make(ctx, connection.Request{Org: w.org, Bot: w.bot, Run: run.Run, Connection: "called",
		Tool: "create", Arguments: one.Arguments, Why: one.Why, ID: one.ID})
	require.NoError(t, err)
	assert.Equal(t, done, sent.ID, "the same request makes no other call")

	// The run that follows counts in none of the limits of two: the next
	// given work is the second of each.
	w.give(w.bob)
	w.begin(w.rows()...)
	other := w.ownRun()
	_, err = w.calls.Read(ctx, w.org, w.bot, other.Run, done)
	require.ErrorIs(t, err, connection.ErrNoCall)
	one.Run = other.Run
	_, err = w.calls.Make(ctx, one)
	require.ErrorIs(t, err, connection.ErrRequestReused)
}

// Rows of calls are all of one run, of the bot that asked, and of
// somebody who may still start it.
func TestBotRunCalls_WhatIsRefused(t *testing.T) {
	w := newAskWorld(t, "deskasksno", botrun.Limits{})
	w.give(w.bob)
	task := w.rows()
	first := w.begin(task...)
	one := w.answered(first)
	own := w.ownRun()
	two := w.answered(own)
	status, reason := w.refusedRows(one)
	assert.Equal(t, http.StatusConflict, status, "the run that asked is open")
	assert.Equal(t, "bot.started", reason)
	w.end(first, "done")
	w.end(own, "done")

	status, _ = w.refusedRows(one, two)
	assert.Equal(t, http.StatusBadRequest, status, "of two runs")
	status, _ = w.refusedRows(one, task[0])
	assert.Equal(t, http.StatusBadRequest, status, "with a row of a task")
	status, _ = w.refusedRows(one, uuid.NewString())
	assert.Equal(t, http.StatusNotFound, status)

	var others string
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT id FROM inbox_rows WHERE owner_grn = $1 AND of_type = 'call' LIMIT 1`, w.owner.String()).Scan(&others))
	status, _ = w.refusedRows(one, others)
	assert.Equal(t, http.StatusNotFound, status, "the owner's own row is none of the bot's")

	theirs := activeRegistration(t, w.registrationWorld, w.owner)
	otherBot := w.deskWorld
	otherBot.bot, otherBot.name = theirs.GRN, theirs.GRN.Identifier
	status, _ = otherBot.refusedRows(one)
	assert.Equal(t, http.StatusNotFound, status, "another bot")

	w.givers.refuse(w.sender, true)
	status, reason = w.refusedRows(one)
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, "bot.no_asker", reason)
	w.givers.refuse(w.sender, false)

	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, first.Run)
	status, reason = w.refusedRows(one)
	assert.Equal(t, http.StatusConflict, status, "the run that asked was told to stop")
	assert.Equal(t, "bot.started", reason)
	assert.Equal(t, []string{two}, w.rows(), "a row nothing can follow is closed")

	execSQL(t, w.pool, `UPDATE inbox_rows SET done_at = now() WHERE id = $1`, two)
	status, reason = w.refusedRows(two)
	assert.Equal(t, [2]any{http.StatusConflict, "bot.started"}, [2]any{status, reason}, "put away")
}

// It takes the mark of the conversation, and goes on in it only where
// who asked then asked in every run of it.
func TestBotRunCalls_TheMarkAndTheConversation(t *testing.T) {
	w := newAskWorld(t, "deskasksmark", botrun.Limits{})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	row := w.answered(first)
	w.end(first, "done")
	// Somebody added to the run on its way asked in it from then on.
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES ($1, $2, true)`,
		first.Run, w.cara.ID)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true, depth = 2 WHERE id = $1`, first.Run)

	run := w.begin(row)
	assert.True(t, run.Outside)
	assert.Nil(t, run.Follows)
	assert.NotEqual(t, *first.Conversation, *run.Conversation)
	assert.Len(t, askedOfRun(run), 2)
	var depth int
	require.NoError(t, w.pool.QueryRow(context.Background(), `SELECT depth FROM bot_runs WHERE id = $1`, run.Run).Scan(&depth))
	assert.Equal(t, 2, depth)
}

// A run that follows an ask of the owner's own turn is the owner's, and
// is started again like any: its rows wait where it did not begin, and
// it is gone on with where it was cut off.
func TestBotRunCalls_WhatDidNotBeginOrWasCutOff(t *testing.T) {
	w := newAskWorld(t, "deskasksagain", botrun.Limits{})
	other := w.ownRun()
	said := w.answered(other)
	w.end(other, "done")
	status, _, marked, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "rows": []string{said}, "outside": true})
	require.Equal(t, http.StatusOK, status, body)
	assert.True(t, marked.Outside, "what the computer says is kept")
	w.end(marked, "done")

	first := w.ownRun()
	row := w.answered(first)
	w.end(first, "done")

	run := w.begin(row)
	assert.Equal(t, apigen.BotRunOwner, run.Kind)
	require.NotNil(t, run.Follows)
	assert.Equal(t, first.Run, *run.Follows)
	w.end(run, "not_begun")
	assert.Equal(t, []string{row}, w.rows())

	run = w.begin(row)
	assert.False(t, run.Outside)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run.String()})
	assert.Equal(t, http.StatusConflict, status, "the run is still at work: "+body)
	w.quiet(run)
	w.sweep()
	w.givers.refuse(w.owner, true)
	status, _, _, body = w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run.String()})
	assert.Equal(t, http.StatusForbidden, status, "who asked is asked again: "+body)
	w.givers.refuse(w.owner, false)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, run.Run)
	status, _, next, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run.String()})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotRunOwner, next.Kind)
	assert.True(t, next.Outside)
	assert.Nil(t, next.Follows)
	assert.Equal(t, []string{row}, *next.Rows)
	assert.Equal(t, askedOfRun(run), askedOfRun(next))
	var askers int
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM bot_run_askers WHERE run_id = $1`, next.Run).Scan(&askers))
	assert.Equal(t, 1, askers)
}

// An ask that ends by itself is told of by the sweep, and a run told to
// stop is told nothing.
func TestBotRunCalls_TheSweepTellsAndAStoppedRunIsToldNothing(t *testing.T) {
	ctx := context.Background()
	w := newAskWorld(t, "deskaskssweep", botrun.Limits{})
	run := w.ownRun()
	w.ask(run)
	execSQL(t, w.pool, `UPDATE connection_calls SET asked_at = now() - interval '8 days' WHERE run_id = $1`, run.Run)
	require.NoError(t, w.store.Sweep(ctx))
	require.Len(t, w.rows(), 1)

	stopped := w.ownRun()
	w.ask(stopped)
	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, stopped.Run)
	require.NoError(t, w.store.Sweep(ctx))
	assert.Len(t, w.rows(), 1)
}

// The mark and the depth are those of every run the server knows to go
// with the one that asked: those that went on in its place, and those
// begun for its calls.
func TestBotRunCalls_TheMarkOfEveryRunThatGoesWithIt(t *testing.T) {
	w := newAskWorld(t, "deskasksall", botrun.Limits{})
	depthOf := func(run apigen.BotRunHeld) (depth int) {
		require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT depth FROM bot_runs WHERE id = $1`, run.Run).Scan(&depth))
		return depth
	}
	// The run that asked was cut off, and the one that went on in its
	// place read words from outside before the answer came.
	first := w.ownRun()
	one := w.ask(first)
	w.quiet(first)
	w.sweep()
	status, _, onward, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": first.Run.String()})
	require.Equal(t, http.StatusOK, status, body)
	w.end(onward, "done")
	before := w.rows()
	w.press(one, connection.PressDeny)
	require.Len(t, w.rows(), len(before)+1)
	row := w.rows()[len(before)]

	second := w.begin(row)
	assert.False(t, second.Outside)
	two := w.ask(second)
	// Marked only now: it goes with the next ask through the rows that
	// the second run was begun for.
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true, depth = 3 WHERE id = $1`, onward.Run)
	w.end(second, "done")
	w.press(two, connection.PressDeny)
	rows := w.rows()
	require.Len(t, rows, 1)
	third := w.begin(rows...)
	assert.True(t, third.Outside)
	assert.Equal(t, 3, depthOf(third))

	// And through the run that went on in the place of the one that asked.
	again := w.ownRun()
	three := w.ask(again)
	w.quiet(again)
	w.sweep()
	status, _, after, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": again.Run.String()})
	require.Equal(t, http.StatusOK, status, body)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, after.Run)
	w.end(after, "done")
	w.press(three, connection.PressDeny)
	rows = w.rows()
	require.Len(t, rows, 1)
	last := w.begin(rows...)
	assert.True(t, last.Outside)
	w.end(last, "done")

	// A run already begun for a call that is sent again goes with it.
	resent := w.ownRun()
	four := w.ask(resent)
	w.stack.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown}
	w.press(four, connection.PressAllow)
	w.end(resent, "done")
	rows = w.rows()
	require.Len(t, rows, 1)
	begun := w.begin(rows...)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = true WHERE id = $1`, begun.Run)
	w.end(begun, "done")
	w.stack.caller.answer = nil
	w.press(four, connection.PressSendAgain)
	require.Equal(t, rows, w.rows())
	assert.True(t, w.begin(rows...).Outside)
}

// A run goes on in place of one that followed only once that one may be
// gone on with, whatever was weighed before.
func TestBotRunCalls_ARunStillAtWorkIsNotGoneOnWith(t *testing.T) {
	w := newAskWorld(t, "deskasksatwork", botrun.Limits{})
	first := w.ownRun()
	row := w.answered(first)
	w.end(first, "done")
	follow := w.begin(row)
	b := w.after(follow)
	err := w.runs.GoOnFollowing(t.Context(), b,
		botrun.Before{Kind: botrun.KindOwner, Askers: []string{w.owner.String()}})
	require.ErrorIs(t, err, botrun.ErrState)
}

// A cluster's bot is told of no ask in its Inbox: no computer starts it.
func TestBotRunCalls_AClustersBotHasNoRow(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	w.press(t, w.shown(t, made.ID), connection.PressDeny)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM inbox_rows WHERE of_id = $1 AND kind = 'event'`, made.ID))
}

// A run that follows an ask on a task starts only while the task is still
// the bot's work, and closes the rows where it is not.
func TestBotRunCalls_WorkNoLongerTheBotsStartsNothing(t *testing.T) {
	w := newAskWorld(t, "deskaskswork", botrun.Limits{})
	step := func(on task.State, s task.Step) {
		t.Helper()
		now, err := w.tasks.Read(t.Context(), w.org, w.bob.ID, on.ID)
		require.NoError(t, err)
		s.Over = now.Last.ID
		_, err = w.tasks.Move(outside.WithWriter(t.Context()), w.org, w.bob, on.ID, s)
		require.NoError(t, err)
	}
	ends := []task.Step{{Move: rules.MoveFinish}, {Move: rules.MoveAssign, To: w.cara.ID}}
	for _, end := range ends {
		made := w.give(w.bob)
		first := w.begin(w.rows()...)
		row := w.answered(first)
		w.end(first, "done")
		step(made, end)
		status, reason := w.refusedRows(row)
		assert.Equal(t, [2]any{http.StatusConflict, "bot.started"}, [2]any{status, reason}, end.Move)
		assert.NotContains(t, w.rows(), row, end.Move)

		// Nor does another go on in place of one that followed.
		made = w.give(w.bob)
		first = w.begin(w.rows()[len(w.rows())-1])
		row = w.answered(first)
		w.end(first, "done")
		follow := w.begin(row)
		step(made, end)
		w.quiet(follow)
		status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": follow.Run.String()})
		assert.Equal(t, [2]any{http.StatusConflict, "bot.run_state"}, [2]any{status, problemReason(t, body)}, end.Move)
	}

	// What a comment that mentions the bot started it on stands, though
	// the task is another's since.
	made := w.give(w.bob)
	before := w.rows()
	w.end(w.begin(before[len(before)-1]), "done")
	by, err := grn.Parse(w.bob.ID)
	require.NoError(t, err)
	ctx := outside.WithWriter(t.Context())
	outside.ByPerson(ctx, by)
	_, err = w.tasks.Comment(ctx, w.org, w.bob, made.ID, uuid.NewString(), "[@bot](person:"+w.bot.String()+") look")
	require.NoError(t, err)
	rows := w.rows()
	first := w.begin(rows[len(rows)-1])
	row := w.answered(first)
	w.end(first, "done")
	step(made, task.Step{Move: rules.MoveAssign, To: w.cara.ID})
	follow := w.begin(row)
	assert.Equal(t, first.Run, *follow.Follows)
}

// The hour of given work holds for the runs that follow its asks too.
func TestBotRunCalls_GivenWorkThatFollowsLastsTheHour(t *testing.T) {
	w := newAskWorld(t, "deskaskshour", botrun.Limits{})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	row := w.answered(first)
	w.end(first, "done")
	follow := w.begin(row)
	execSQL(t, w.pool, `UPDATE bot_runs SET begun_at = now() - interval '61 minutes' WHERE id = $1`, follow.Run)
	w.quiet(follow)
	status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": follow.Run.String()})
	assert.Equal(t, [2]any{http.StatusConflict, "bot.run_state"}, [2]any{status, problemReason(t, body)})
}

// Every row of the run that asked is named, its askers are those that
// were weighed, and they are from one to twenty.
func TestBotRunCalls_TheRowsAndTheAskersAreWhole(t *testing.T) {
	w := newAskWorld(t, "deskaskswhole", botrun.Limits{})
	first := w.ownRun()
	one, two := w.ask(first), w.ask(first)
	w.press(one, connection.PressDeny)
	w.press(two, connection.PressDeny)
	w.end(first, "done")
	rows := w.rows()
	require.Len(t, rows, 2)
	status, _ := w.refusedRows(rows[0])
	assert.Equal(t, http.StatusBadRequest, status, "one of two")

	b := botrun.Beginning{Org: w.org, Bot: w.bot, Owner: w.owner, Session: w.session, Request: uuid.NewString(), Rows: rows}
	err := w.runs.Follow(t.Context(), b, botrun.Answered{Run: first.Run.String(), Askers: []string{w.cara.ID}})
	require.ErrorIs(t, err, botrun.ErrState, "other askers than those weighed")

	for range botrun.MaxOpen {
		status, _, _, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "owner": true})
		require.Equal(t, http.StatusOK, status, body)
	}
	status, _ = w.refusedRows(rows...)
	assert.Equal(t, http.StatusTooManyRequests, status)

	for range botrun.MaxAskers {
		execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES ($1, $2, true)`,
			first.Run, grnOf("user", uuid.NewString()).String())
	}
	_, err = w.runs.Answered(t.Context(), b)
	require.ErrorIs(t, err, botrun.ErrNoAsker, "more than twenty")
	execSQL(t, w.pool, `DELETE FROM bot_run_askers WHERE run_id = $1`, first.Run)
	_, err = w.runs.Answered(t.Context(), b)
	require.ErrorIs(t, err, botrun.ErrNoAsker, "nobody")
}

// A call a person sent again comes to something new, and its row waits
// again, to be started once what runs on it has ended.
func TestBotRunCalls_ACallSentAgainIsToldAgain(t *testing.T) {
	w := newAskWorld(t, "deskasksresent", botrun.Limits{})
	first := w.ownRun()
	one := w.ask(first)
	w.stack.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown}
	w.press(one, connection.PressAllow)
	w.end(first, "done")
	rows := w.rows()
	require.Len(t, rows, 1)
	follow := w.begin(rows...)
	require.NoError(t, w.store.Sweep(t.Context()))
	assert.Empty(t, w.rows(), "the sweep tells nothing twice")

	w.stack.caller.answer = nil
	w.press(one, connection.PressSendAgain)
	assert.Equal(t, rows, w.rows())
	status, reason := w.refusedRows(rows...)
	assert.Equal(t, [2]any{http.StatusConflict, "bot.started"}, [2]any{status, reason}, "a run on the row is open")
	w.end(follow, "done")
	next := w.begin(rows...)

	// The same request made again marks the run that makes it, which has
	// read nothing else.
	assert.False(t, follow.Run == next.Run)
	execSQL(t, w.pool, `UPDATE bot_runs SET outside = false WHERE id = $1`, next.Run)
	one.Run = next.Run
	_, err := w.calls.Make(t.Context(), one)
	require.NoError(t, err)
	_, held := w.renew(next)
	assert.True(t, held.Outside)
}

// Nothing is told of a call nobody was asked about, nor while another of
// the run is with its service, and what could not be told is recorded.
func TestBotRunCalls_WhatIsNotTold(t *testing.T) {
	w := newAskWorld(t, "deskasksquiet", botrun.Limits{})
	first := w.ownRun()
	one, two := w.ask(first), w.ask(first)
	execSQL(t, w.pool, `UPDATE connection_calls SET state = 'handing', handed_at = now() WHERE request_id = $1`, two.ID)
	w.press(one, connection.PressDeny)
	assert.Empty(t, w.rows(), "one is with its service")

	_, err := w.stack.service.SetBotConnection(t.Context(), w.org, "called", w.bot, connection.ValueAllow, w.stack.ada)
	require.NoError(t, err)
	second := w.ownRun()
	made, err := w.calls.Make(t.Context(), connection.Request{Org: w.org, Bot: w.bot, Run: second.Run,
		Connection: "called", Tool: "create", Arguments: one.Arguments, Why: one.Why, ID: uuid.New()})
	require.NoError(t, err)
	require.Equal(t, connection.CallState("done"), made.State)
	require.NoError(t, w.store.Sweep(t.Context()))
	assert.Empty(t, w.rows(), "nobody was asked")

	_, err = w.stack.service.SetBotConnection(t.Context(), w.org, "called", w.bot, connection.ValueAsk, w.stack.ada)
	require.NoError(t, err)
	execSQL(t, w.pool, `CREATE FUNCTION call_rows_test_refuse() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`)
	execSQL(t, w.pool, `CREATE TRIGGER call_rows_test_refuse BEFORE INSERT ON inbox_rows
		FOR EACH ROW WHEN (NEW.of_type = 'call' AND NEW.kind = 'event' AND NEW.org_grn = '`+w.org.String()+`') EXECUTE FUNCTION call_rows_test_refuse()`)
	t.Cleanup(func() {
		execSQL(t, w.pool, `DROP TRIGGER call_rows_test_refuse ON inbox_rows`)
		execSQL(t, w.pool, `DROP FUNCTION call_rows_test_refuse`)
	})
	w.press(w.ask(w.ownRun()), connection.PressDeny)
	assert.Contains(t, w.log.String(), "a bot was not told what its asks came to")
}
