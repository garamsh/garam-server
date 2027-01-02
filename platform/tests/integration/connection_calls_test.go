package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// testRules forbids the targets named in blocked, and keeps what it was
// asked.
type testRules struct {
	mu      sync.Mutex
	blocked []string
	asked   [][]string
	// probed says of each question of Each whether it was only to show.
	probed []bool
}

func (r *testRules) Allowed(_ context.Context, _, _ grn.GRN, targets []string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, targets)
	return !slices.ContainsFunc(targets, func(t string) bool { return slices.Contains(r.blocked, t) }), nil
}

func (r *testRules) Each(ctx context.Context, _, _ grn.GRN, targets []string) ([]bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.probed = append(r.probed, policydecision.IsProbe(ctx))
	r.asked = append(r.asked, targets)
	out := make([]bool, len(targets))
	for i, t := range targets {
		out[i] = !slices.Contains(r.blocked, t)
	}
	return out, nil
}

// testMarker keeps the runs it marked, and marks none while broken.
type testMarker struct {
	broken bool
	marked []string
}

func (m *testMarker) Mark(_ context.Context, id string) error {
	if m.broken {
		return errors.New("no mark")
	}
	m.marked = append(m.marked, id)
	return nil
}

type callsWorld struct {
	*calledStack
	bot, bea, cal grn.GRN
	run           uuid.UUID
	rules         *testRules
	marker        *testMarker
	calls         *connection.Calls
	store         *connectionpg.Calls
}

// newCallsWorld is a bot that was given the connection "called" with
// value, for which bea answers and at whose run cal asked.
func newCallsWorld(t *testing.T, value connection.Value) *callsWorld {
	t.Helper()
	ctx := context.Background()
	w := &callsWorld{calledStack: newCalledStack(t), rules: &testRules{}, marker: &testMarker{}}
	w.cfg.CallsPerMinute = 1000
	w.service = connection.NewService(connectionpg.New(w.pool), w.cfg)
	w.bot = seedBot(t, botpg.NewExecutionStore(w.pool), w.acme)
	member := func(name string) grn.GRN {
		who := grnOf("user", name)
		require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(who, "The name of "+name)))
		require.NoError(t, orgpg.New(w.pool).AddMember(ctx, org.NewMembership(w.acme, who, org.RoleMember)))
		return who
	}
	w.bea, w.cal = member("calls-bea"), member("calls-cal")
	w.connect(t, "called", "called")
	_, err := w.service.SetAllowList(ctx, w.acme, "called", connection.AllowList{All: true}, w.ada)
	require.NoError(t, err)
	_, err = w.service.SetBotConnection(ctx, w.acme, "called", w.bot, value, w.ada)
	require.NoError(t, err)
	_, err = w.service.NameAnswerer(ctx, w.acme, w.bot, w.bea)
	require.NoError(t, err)
	w.run = w.beginRun(t)
	docs := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.store = connectionpg.NewCalls(w.pool, docs)
	w.calls = connection.NewCalls(connection.NewAsks(w.service, w.store, w.rules), w.marker)
	return w
}

func (w *callsWorld) beginRun(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`INSERT INTO bot_runs (org_grn, bot_grn, kind) VALUES ($1, $2, 'chat') RETURNING id`,
		w.acme.String(), w.bot.String()).Scan(&id))
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, id, w.cal.String())
	return id
}

// runOfAChatTurn makes the world's run the work of a chat turn.
func (w *callsWorld) runOfAChatTurn(t *testing.T) {
	t.Helper()
	var turn uuid.UUID
	require.NoError(t, w.pool.QueryRow(context.Background(), `
		WITH m AS (INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
			VALUES ($1, $2, $3, false, 'hi') RETURNING org_grn, recipient_grn, id, seq)
		INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq)
		SELECT * FROM m RETURNING id`, w.acme.String(), w.cal.String(), w.bot.String()).Scan(&turn))
	execSQL(t, w.pool, `UPDATE bot_runs SET turn_id = $2 WHERE id = $1`, w.run, turn)
}

func (w *callsWorld) request(tool, arguments string) connection.Request {
	return connection.Request{Org: w.acme, Bot: w.bot, Run: w.run, Connection: "called", Tool: tool,
		Arguments: json.RawMessage(arguments), Why: "the-bots-why", ID: uuid.New()}
}

func (w *callsWorld) make(t *testing.T, tool, arguments string) connection.Call {
	t.Helper()
	c, err := w.calls.Make(context.Background(), w.request(tool, arguments))
	require.NoError(t, err)
	return c
}

func (w *callsWorld) press(t *testing.T, c connection.Shown, press connection.Press) connection.Shown {
	t.Helper()
	got, err := w.calls.Press(context.Background(), w.acme, w.bea, c.ID, c.Revision, c.Digest, press)
	require.NoError(t, err)
	return got
}

func (w *callsWorld) shown(t *testing.T, id uuid.UUID) connection.Shown {
	t.Helper()
	got, err := w.calls.Get(context.Background(), w.acme, w.bea, id)
	require.NoError(t, err)
	return got
}

func (w *callsWorld) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, w.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

// TestConnectionCall_AnAskIsReadAndPressedByWhoAnswers holds ADR-0477
// decisions 8 and 9: the row, the Inbox's request, who reads what, and
// one call for however often it is pressed.
func TestConnectionCall_AnAskIsReadAndPressedByWhoAnswers(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)

	made := w.make(t, "create", `{"title":"the-secret-argument","n":12345678901234567890}`)
	assert.Equal(t, connection.CallWaiting, made.State)
	assert.Empty(t, w.caller.sent, "nothing is handed over before a press")
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM inbox_rows
		WHERE owner_grn = $1 AND kind = 'request' AND of_id = $2`, w.bea.String(), made.ID))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM connection_calls
		WHERE position('the-secret-argument' IN encode(asked, 'escape')) > 0`), "the arguments are sealed")

	ask := w.shown(t, made.ID)
	require.NotNil(t, ask.Contents)
	assert.Equal(t, `{"title":"the-secret-argument","n":12345678901234567890}`, ask.Contents.Arguments)
	assert.Equal(t, "ada@tracker.example", ask.Contents.Account)
	assert.Equal(t, []connection.Press{connection.PressAllow, connection.PressDeny}, ask.Presses)

	asker, err := w.calls.Get(ctx, w.acme, w.cal, made.ID)
	require.NoError(t, err)
	assert.Nil(t, asker.Contents, "who asked reads that it waits, and no argument")
	assert.Empty(t, asker.Presses)
	assert.Equal(t, w.bea, asker.WaitsFor)

	for _, other := range []grn.GRN{w.ada, w.bot} {
		_, err = w.calls.Get(ctx, w.acme, other, made.ID)
		assert.ErrorIs(t, err, connection.ErrNoCall)
	}
	for _, other := range []grn.GRN{w.cal, w.bot} {
		_, err = w.calls.Press(ctx, w.acme, other, made.ID, ask.Revision, ask.Digest, connection.PressAllow)
		assert.ErrorIs(t, err, connection.ErrNoCall, "only who answers presses, and never the bot")
	}
	_, err = w.calls.Press(ctx, w.acme, w.bea, made.ID, ask.Revision, "another", connection.PressAllow)
	assert.ErrorIs(t, err, connection.ErrCallChanged)
	stale, err := w.calls.Press(ctx, w.acme, w.bea, made.ID, ask.Revision+1, ask.Digest, connection.PressAllow)
	require.NoError(t, err)
	assert.Equal(t, connection.CallWaiting, stale.State)
	assert.Empty(t, w.caller.sent)

	// The run ends as its turn does, and "allow" still makes the call.
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = 'done' WHERE id = $1`, w.run)
	done := w.press(t, ask, connection.PressAllow)
	assert.Equal(t, connection.CallDid, done.State)
	assert.Equal(t, w.bea, done.AnsweredBy)
	assert.Empty(t, done.Result.Answer, "what the service answered is the bot's")
	again := w.press(t, ask, connection.PressAllow)
	assert.Equal(t, connection.CallDid, again.State)
	assert.Len(t, w.caller.sent, 1)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM audit_connection_calls
		WHERE call_id = $1 AND outcome = 'done' AND allowed_by = $2 AND askers = ARRAY[$3]`,
		made.ID, w.bea.String(), w.cal.String()))
	assert.NotContains(t, w.logs.String(), "the-secret-argument")
}

// TestConnectionCall_NothingOfTheServiceGoesOutUnmarked holds ADR-0477
// decision 6: the run is marked before an answer goes out, and without
// the mark nothing of the service's does.
func TestConnectionCall_NothingOfTheServiceGoesOutUnmarked(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)

	marked := w.make(t, "create", `{}`)
	assert.Equal(t, `{"content":[]}`, marked.Result.Answer)
	assert.Equal(t, []string{w.run.String()}, w.marker.marked)
	assert.Nil(t, marked.Contents)

	w.marker.broken = true
	request := w.request("create", `{}`)
	unmarked, err := w.calls.Make(ctx, request)
	require.NoError(t, err, "no error once handed over")
	assert.Equal(t, connection.CallDid, unmarked.State)
	assert.Equal(t, connection.Result{}, unmarked.Result)
	sentAgain, err := w.calls.Make(ctx, request)
	require.NoError(t, err)
	assert.Equal(t, connection.Result{}, sentAgain.Result)
	read, err := w.calls.Make(ctx, w.request("search", `{}`))
	require.NoError(t, err)
	assert.Equal(t, connection.Result{}, read.Result)
	_, err = w.calls.Read(ctx, w.acme, w.bot, w.run, unmarked.ID)
	assert.Error(t, err)

	w.marker.broken = false
	got, err := w.calls.Read(ctx, w.acme, w.bot, w.run, unmarked.ID)
	require.NoError(t, err)
	assert.Equal(t, `{"content":[]}`, got.Result.Answer)
	_, err = w.calls.Read(ctx, w.acme, w.bot, w.beginRun(t), unmarked.ID)
	assert.ErrorIs(t, err, connection.ErrNoCall, "another run reads nothing of it")
}

// TestConnectionCall_IsDecidedInItsOrder holds ADR-0477 decision 6 and
// the bot's own key of decision 7.
func TestConnectionCall_IsDecidedInItsOrder(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	refused := func(want error, r connection.Request) {
		t.Helper()
		_, err := w.calls.Make(ctx, r)
		assert.ErrorIs(t, err, want)
	}

	read := w.make(t, "search", `{"q":"x"}`)
	assert.Equal(t, connection.CallDid, read.State, "a tool that only reads is done whatever the value")
	assert.True(t, read.Reads)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM connection_calls`), "a read has no row")
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM audit_connection_calls WHERE reads AND call_id = $1`, read.ID))
	assert.Equal(t, []string{"called", "called__search"}, w.rules.asked[0])

	for _, blocked := range []string{"called", "called__create"} {
		w.rules.blocked = []string{blocked}
		refused(connection.ErrBlocked, w.request("create", `{}`))
	}
	w.rules.blocked = nil
	refused(connection.ErrArgumentsTooLarge, w.request("create", `{"a":"`+strings.Repeat("x", 64<<10)+`"}`))
	refused(connection.ErrArguments, w.request("create", `[]`))
	refused(connection.ErrNoTool, w.request("remove", `{}`))

	request := w.request("create", `{"a":1}`)
	first, err := w.calls.Make(ctx, request)
	require.NoError(t, err)
	second, err := w.calls.Make(ctx, request)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	other := request
	other.Arguments = json.RawMessage(`{"a":2}`)
	refused(connection.ErrRequestReused, other)
	other = request
	other.Run = w.beginRun(t)
	refused(connection.ErrRequestReused, other)

	for range connection.MaxOpenAsks - 1 {
		w.make(t, "create", `{}`)
	}
	refused(connection.ErrTooManyAsks, w.request("create", `{}`))

	execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, w.run)
	refused(botrun.ErrOver, w.request("create", `{}`))
	assert.Equal(t, connection.MaxOpenAsks, w.count(t,
		`SELECT count(*) FROM connection_calls WHERE state = 'canceled' AND reason = 'stopped'`))

	w.run = w.beginRun(t)
	execSQL(t, w.pool, `DELETE FROM bot_answerers WHERE org_grn = $1`, w.acme.String())
	refused(connection.ErrNobody, w.request("create", `{}`))
	require.NoError(t, w.service.RemoveBotConnection(ctx, w.acme, "called", w.bot))
	refused(connection.ErrNotGiven, w.request("search", `{}`))
}

// TestConnectionCall_ThatAsksNobodyMakesNoAsk holds that a call a person
// would be asked about, sent as one that asks nobody, is refused with
// nothing made of it, whether or not somebody could be asked.
func TestConnectionCall_ThatAsksNobodyMakesNoAsk(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	refused := func() {
		t.Helper()
		r := w.request("create", `{}`)
		r.RefuseAsked = true
		_, err := w.calls.Make(ctx, r)
		assert.ErrorIs(t, err, connection.ErrWouldAsk)
	}

	refused()
	assert.Zero(t, w.count(t, `SELECT count(*) FROM connection_calls`))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM inbox_rows WHERE kind = 'request'`))
	assert.Empty(t, w.caller.sent)

	read := w.request("search", `{}`)
	read.RefuseAsked = true
	got, err := w.calls.Make(ctx, read)
	require.NoError(t, err, "a call nobody is asked about is made")
	assert.Equal(t, connection.CallDid, got.State)

	execSQL(t, w.pool, `DELETE FROM bot_answerers WHERE org_grn = $1`, w.acme.String())
	refused()
}

// TestConnectionCall_AnAskIsCanceledWithItsWork holds ADR-0477 decisions
// 9 and 11.
func TestConnectionCall_AnAskIsCanceledWithItsWork(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		ends   func(t *testing.T, w *callsWorld)
		reason connection.Reason
		// press is set where the ask stands until it is pressed.
		press bool
	}{
		"taken from the bot": {reason: connection.ReasonConnectionGone, ends: func(t *testing.T, w *callsWorld) {
			require.NoError(t, w.service.RemoveBotConnection(ctx, w.acme, "called", w.bot))
		}},
		"disconnected": {reason: connection.ReasonConnectionGone, ends: func(t *testing.T, w *callsWorld) {
			require.NoError(t, w.service.Disconnect(ctx, w.acme, "called", w.ada))
		}},
		"connected again": {reason: connection.ReasonConnectionGone, press: true, ends: func(t *testing.T, w *callsWorld) {
			w.connect(t, "called", "called")
		}},
		"blocked": {reason: connection.ReasonBlocked, press: true, ends: func(_ *testing.T, w *callsWorld) {
			w.rules.blocked = []string{"called"}
		}},
		"its chat deleted": {reason: connection.ReasonChatDeleted, ends: func(t *testing.T, w *callsWorld) {
			execSQL(t, w.pool, `DELETE FROM bot_chat_turns WHERE org_grn = $1`, w.acme.String())
		}},
		"the bot gone": {reason: connection.ReasonBotGone, press: true, ends: func(t *testing.T, w *callsWorld) {
			// The row alone goes, as where nothing took the gift with it.
			ctx := context.Background()
			tx, err := w.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(ctx) }()
			for _, q := range []string{`SET LOCAL session_replication_role = replica`,
				`DELETE FROM bots WHERE grn = '` + w.bot.String() + `'`} {
				_, err = tx.Exec(ctx, q)
				require.NoError(t, err)
			}
			require.NoError(t, tx.Commit(ctx))
		}},
		"an asker gone": {reason: connection.ReasonAskerGone, press: true, ends: func(t *testing.T, w *callsWorld) {
			require.NoError(t, orgpg.New(w.pool).RemoveMember(ctx, w.acme, w.cal, org.RoleMember))
		}},
		"an asker the pass refuses": {reason: connection.ReasonAskerGone, ends: func(t *testing.T, w *callsWorld) {
			require.NoError(t, botrun.Recheck(ctx, botrunpg.New(w.pool),
				func(context.Context, grn.GRN, grn.GRN) (bool, error) { return false, nil }))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCallsWorld(t, connection.ValueAsk)
			w.runOfAChatTurn(t)
			made := w.make(t, "create", `{}`)
			ask := w.shown(t, made.ID)
			c.ends(t, w)
			if c.press {
				w.press(t, ask, connection.PressAllow)
			}
			got := w.shown(t, made.ID)
			assert.Equal(t, connection.CallCanceled, got.State)
			assert.Equal(t, c.reason, got.Reason)
			assert.Empty(t, got.Presses)
			assert.Empty(t, w.caller.sent)
		})
	}
}

// TestConnectionCall_OnlyAPressHandsOverAgain holds ADR-0477 decisions 7,
// 11 and 13: what is unclear, the late answer and the sweep.
func TestConnectionCall_OnlyAPressHandsOverAgain(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	sweep := func() { require.NoError(t, w.store.Sweep(ctx)) }

	made := w.make(t, "create", `{}`)
	w.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown, Words: "the-service-words"}
	unclear := w.press(t, w.shown(t, made.ID), connection.PressAllow)
	assert.Equal(t, connection.CallUnclear, unclear.State)
	assert.Equal(t, connection.ReasonServiceFailed, unclear.Reason)
	assert.Equal(t, "the-service-words", unclear.Result.Words)
	assert.Equal(t, []connection.Press{connection.PressSendAgain, connection.PressEnd}, unclear.Presses)
	sweep()
	assert.Len(t, w.caller.sent, 1, "no sweep sends it again")

	w.caller.answer = &connection.Answer{Outcome: connection.CallNeverRun, Words: "no"}
	failed := w.press(t, unclear, connection.PressSendAgain)
	assert.Equal(t, connection.CallFailed, failed.State)
	assert.Len(t, w.caller.sent, 2)
	w.press(t, unclear, connection.PressSendAgain)
	assert.Len(t, w.caller.sent, 2, "a press of another revision sends nothing")
	assert.Equal(t, connection.CallEnded, w.press(t, failed, connection.PressEnd).State)

	// A call away for three minutes is unclear, and its answer that
	// comes late settles it.
	w.caller.answer = nil
	late := w.make(t, "create", `{}`)
	var during connection.CallState
	w.caller.during = func() {
		sweep()
		early := w.shown(t, late.ID).State
		execSQL(t, w.pool, `UPDATE connection_calls SET handed_at = now() - interval '4 minutes' WHERE id = $1`, late.ID)
		sweep()
		during = w.shown(t, late.ID).State
		assert.Equal(t, connection.CallHanding, early)
	}
	assert.Equal(t, connection.CallDid, w.press(t, w.shown(t, late.ID), connection.PressAllow).State)
	assert.Equal(t, connection.CallUnclear, during)

	lapsing := w.make(t, "create", `{}`)
	execSQL(t, w.pool, `UPDATE connection_calls SET asked_at = now() - interval '8 days' WHERE id = $1`, lapsing.ID)
	sweep()
	assert.Equal(t, connection.CallLapsed, w.shown(t, lapsing.ID).State)

	execSQL(t, w.pool, `UPDATE connection_calls SET ended_at = now() - interval '31 days' WHERE id = $1`, lapsing.ID)
	sweep()
	gone := w.shown(t, lapsing.ID)
	assert.Nil(t, gone.Contents)
	assert.NotNil(t, w.shown(t, late.ID).Contents, "what ended lately is kept")
}

// TestConnectionCall_AKeptAnswerTakesTheOrganizationsStorage holds
// ADR-0477 decision 13: what is kept of an answer is counted until the
// sweep deletes it.
func TestConnectionCall_AKeptAnswerTakesTheOrganizationsStorage(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	kept := func(org grn.GRN) int64 {
		n, err := w.store.Bytes(ctx, org)
		require.NoError(t, err)
		return n
	}
	made := w.make(t, "create", `{}`)
	assert.Zero(t, kept(w.acme), "arguments alone are no answer")

	answer := `{"content":"` + strings.Repeat("x", 1000) + `"}`
	w.caller.answer = &connection.Answer{Outcome: connection.CallDone, Result: json.RawMessage(answer)}
	w.press(t, w.shown(t, made.ID), connection.PressAllow)
	assert.Greater(t, kept(w.acme), int64(len(answer)), "the sealed answer")
	assert.Zero(t, kept(grnOf("org", "another")))

	execSQL(t, w.pool, `UPDATE connection_calls SET ended_at = now() - interval '31 days' WHERE id = $1`, made.ID)
	require.NoError(t, w.store.Sweep(ctx))
	assert.Zero(t, kept(w.acme))
}

// TestConnectionCall_TheRecordKeepsTheTimeItWasFirstWritten holds a line
// of the log to its place while its call goes on.
func TestConnectionCall_TheRecordKeepsTheTimeItWasFirstWritten(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	execSQL(t, w.pool, `UPDATE audit_connection_calls SET at = at - interval '1 hour',
		changed_at = changed_at - interval '1 hour' WHERE call_id = $1`, made.ID)
	w.press(t, w.shown(t, made.ID), connection.PressDeny)

	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM audit_connection_calls
		WHERE call_id = $1 AND outcome = 'denied' AND changed_at > at + interval '59 minutes'`, made.ID))
}
