package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
)

// askWorld is a desk world whose bot asks its owner before it uses the
// connection "called".
type askWorld struct {
	deskWorld
	calls *connection.Calls
	store *connectionpg.Calls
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
	w.store = connectionpg.NewCalls(w.pool, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)))
	w.asks = connection.NewAsks(stack.service, w.store, &testRules{})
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
	w := newAskWorld(t, "deskasks", botrun.Limits{Bot: 2})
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
	sent, err := w.calls.Make(ctx, connection.Request{Org: w.org, Bot: w.bot, Run: run.Run, Connection: "called",
		Tool: "create", Arguments: one.Arguments, Why: one.Why, ID: one.ID})
	require.NoError(t, err)
	assert.Equal(t, done, sent.ID, "the same request makes no other call")

	// Neither starts counted: the one given work is the other of two.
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

	status, _ := w.refusedRows(one, two)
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
	status, reason := w.refusedRows(one)
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, "bot.no_asker", reason)
	w.givers.refuse(w.sender, false)

	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, first.Run)
	status, reason = w.refusedRows(one)
	assert.Equal(t, http.StatusConflict, status, "the run that asked was told to stop")
	assert.Equal(t, "bot.started", reason)
}

// It takes the mark of the conversation, and goes on in it only where
// who asked then asked in every run of it.
func TestBotRunCalls_TheMarkAndTheConversation(t *testing.T) {
	w := newAskWorld(t, "deskasksmark", botrun.Limits{})
	w.give(w.bob)
	first := w.begin(w.rows()...)
	row := w.answered(first)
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
	first := w.ownRun()
	row := w.answered(first)

	run := w.begin(row)
	assert.Equal(t, apigen.BotRunOwner, run.Kind)
	require.NotNil(t, run.Follows)
	assert.Equal(t, first.Run, *run.Follows)
	w.end(run, "not_begun")
	assert.Equal(t, []string{row}, w.rows())

	run = w.begin(row)
	w.quiet(run)
	w.sweep()
	status, _, next, body := w.beginWith(w.token, map[string]any{"id": uuid.NewString(), "after": run.Run.String()})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, apigen.BotRunOwner, next.Kind)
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
