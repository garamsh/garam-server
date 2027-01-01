package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// pgCalls names the store apart from its method Calls, to embed it.
type pgCalls = connectionpg.Calls

// hookedCalls runs what a test sets before a row is written, once each.
type hookedCalls struct {
	*pgCalls
	beforeAdd, beforePress func()
}

func (h *hookedCalls) Add(ctx context.Context, c connection.Call, answerer grn.GRN) (connection.Call, bool, error) {
	if run := h.beforeAdd; run != nil {
		h.beforeAdd = nil
		run()
	}
	return h.pgCalls.Add(ctx, c, answerer)
}

func (h *hookedCalls) Press(ctx context.Context, c connection.Call, to connection.Pressing) (bool, error) {
	if run := h.beforePress; run != nil {
		h.beforePress = nil
		run()
	}
	return h.pgCalls.Press(ctx, c, to)
}

// hooked answers the world's calls over a store that runs the hooks.
func (w *callsWorld) hooked() (*hookedCalls, *connection.Calls) {
	store := &hookedCalls{pgCalls: w.store}
	return store, connection.NewCalls(connection.NewAsks(w.service, store, w.rules), w.marker)
}

func (w *callsWorld) value(t *testing.T, value connection.Value) {
	t.Helper()
	_, err := w.service.SetBotConnection(context.Background(), w.acme, "called", w.bot, value, w.ada)
	require.NoError(t, err)
}

// TestConnectionCall_ABotSwitchedOffCallsNothing holds ADR-0477 decision
// 9: neither a new call nor a press goes out.
func TestConnectionCall_ABotSwitchedOffCallsNothing(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)
	_, err := botrecordpg.New(w.pool).SetSwitch(ctx, w.acme, w.bot, true)
	require.NoError(t, err)

	got := w.press(t, ask, connection.PressAllow)
	assert.Equal(t, connection.CallCanceled, got.State)
	assert.Equal(t, connection.ReasonBotGone, got.Reason)
	for _, tool := range []string{"create", "search"} {
		_, err = w.calls.Make(ctx, w.request(tool, `{}`))
		assert.ErrorIs(t, err, connection.ErrBotOff)
	}
	assert.Empty(t, w.caller.sent)
}

// TestConnectionCall_IsJudgedAgainWhereTheBotWasSetOtherwise holds that
// the row written is judged by what stands at its commit.
func TestConnectionCall_IsJudgedAgainWhereTheBotWasSetOtherwise(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	store, calls := w.hooked()

	store.beforeAdd = func() { w.value(t, connection.ValueAsk) }
	asked, err := calls.Make(ctx, w.request("create", `{}`))
	require.NoError(t, err)
	assert.Equal(t, connection.CallWaiting, asked.State)
	assert.Empty(t, w.caller.sent, "set to ask before the commit, nothing goes out")

	store.beforeAdd = func() { w.value(t, connection.ValueAllow) }
	done, err := calls.Make(ctx, w.request("create", `{}`))
	require.NoError(t, err)
	assert.Equal(t, connection.CallDid, done.State)
	assert.Len(t, w.caller.sent, 1)

	w.value(t, connection.ValueAsk)
	store.beforeAdd = func() {
		_, err := w.service.NameAnswerer(ctx, w.acme, w.bot, w.cal)
		require.NoError(t, err)
	}
	moved, err := calls.Make(ctx, w.request("create", `{}`))
	require.NoError(t, err)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM inbox_rows WHERE of_id = $1 AND owner_grn = $2`,
		moved.ID, w.cal.String()))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM inbox_rows WHERE of_id = $1 AND owner_grn = $2`,
		moved.ID, w.bea.String()))
}

// TestConnectionCall_ARequestKeyIsTheBotsOwn holds ADR-0477 decision 7:
// one key for one call, whatever connection it names.
func TestConnectionCall_ARequestKeyIsTheBotsOwn(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	w.connect(t, "other", "called")
	_, err := w.service.SetAllowList(ctx, w.acme, "other", connection.AllowList{All: true}, w.ada)
	require.NoError(t, err)
	_, err = w.service.SetBotConnection(ctx, w.acme, "other", w.bot, connection.ValueAsk, w.ada)
	require.NoError(t, err)

	request := w.request("create", `{}`)
	_, err = w.calls.Make(ctx, request)
	require.NoError(t, err)
	request.Connection = "other"
	_, err = w.calls.Make(ctx, request)
	assert.ErrorIs(t, err, connection.ErrRequestReused)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM connection_calls`))
}

// TestConnectionCall_GoesOnWhereThePresserLeft holds that a request gone
// from the commit on changes nothing of what is done.
func TestConnectionCall_GoesOnWhereThePresserLeft(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	store, calls := w.hooked()
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)

	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	store.beforePress = leave
	got, err := calls.Press(ctx, w.acme, w.bea, ask.ID, ask.Revision, ask.Digest, connection.PressAllow)
	require.NoError(t, err)
	assert.Equal(t, connection.CallDid, got.State)
	assert.Len(t, w.caller.sent, 1)

	ctx, leave = context.WithCancel(context.Background())
	defer leave()
	store.beforeAdd = leave
	w.value(t, connection.ValueAllow)
	done, err := calls.Make(ctx, w.request("create", `{}`))
	require.NoError(t, err)
	assert.Equal(t, connection.CallDid, done.State)
	assert.Len(t, w.caller.sent, 2)
}

// TestConnectionCall_TwoPressesAtOnceSendOnce holds ADR-0477 decision 9.
func TestConnectionCall_TwoPressesAtOnceSendOnce(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	store, calls := w.hooked()
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)
	// The second press lands once the first has passed every check and
	// before it writes.
	store.beforePress = func() { w.press(t, ask, connection.PressAllow) }

	got, err := calls.Press(context.Background(), w.acme, w.bea, ask.ID, ask.Revision, ask.Digest,
		connection.PressAllow)

	require.NoError(t, err)
	assert.Equal(t, connection.CallDid, got.State)
	assert.Len(t, w.caller.sent, 1)
}

// TestConnectionCall_WhoAnswersNextHasTheOpenAsks holds that an ask
// follows who answers, in the same transaction.
func TestConnectionCall_WhoAnswersNextHasTheOpenAsks(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	open := w.make(t, "create", `{}`)
	over := w.make(t, "create", `{}`)
	w.press(t, w.shown(t, over.ID), connection.PressDeny)
	rows := func(who grn.GRN, id uuid.UUID, more string) int {
		return w.count(t, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1 AND of_id = $2`+more, who.String(), id)
	}

	_, err := w.service.NameAnswerer(ctx, w.acme, w.bot, w.cal)
	require.NoError(t, err)
	assert.Equal(t, 1, rows(w.cal, open.ID, ` AND done_at IS NULL`))
	assert.Zero(t, rows(w.cal, over.ID, ``))

	// A row cal put away before they answered no more comes back.
	execSQL(t, w.pool, `UPDATE inbox_rows SET done_at = now(), read_at = now() WHERE owner_grn = $1`, w.cal.String())
	_, err = w.service.NameAnswerer(ctx, w.acme, w.bot, w.bea)
	require.NoError(t, err)
	_, err = w.service.NameAnswerer(ctx, w.acme, w.bot, w.cal)
	require.NoError(t, err)
	assert.Equal(t, 1, rows(w.cal, open.ID, ` AND done_at IS NULL AND read_at IS NULL`))
}

// TestConnectionCall_ARowPutAwayWhileHandedOverComesBack holds that a
// call that waits for a press again is in the Inbox again.
func TestConnectionCall_ARowPutAwayWhileHandedOverComesBack(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	w.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown}
	w.caller.during = func() {
		execSQL(t, w.pool, `UPDATE inbox_rows SET done_at = now() WHERE of_id = $1`, made.ID)
	}

	got := w.press(t, w.shown(t, made.ID), connection.PressAllow)

	assert.Equal(t, connection.CallUnclear, got.State)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM inbox_rows WHERE of_id = $1 AND done_at IS NOT NULL`, made.ID))
}

// TestConnectionCall_WhatFailedEndsWithItsWork holds ADR-0477 decision
// 11: a failed or unclear ask is ended with its work, keeping what was
// not known of it, and a press to end keeps that too.
func TestConnectionCall_WhatFailedEndsWithItsWork(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		ends func(t *testing.T, w *callsWorld, call connection.Shown)
	}{
		"stopped": {ends: func(t *testing.T, w *callsWorld, _ connection.Shown) {
			execSQL(t, w.pool, `UPDATE bot_runs SET stop_at = now() WHERE id = $1`, w.run)
		}},
		"its chat deleted": {ends: func(t *testing.T, w *callsWorld, _ connection.Shown) {
			execSQL(t, w.pool, `DELETE FROM bot_chat_turns WHERE org_grn = $1`, w.acme.String())
		}},
		"taken from the bot": {ends: func(t *testing.T, w *callsWorld, _ connection.Shown) {
			require.NoError(t, w.service.RemoveBotConnection(ctx, w.acme, "called", w.bot))
		}},
		"ended by a press": {ends: func(t *testing.T, w *callsWorld, call connection.Shown) {
			w.press(t, call, connection.PressEnd)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newCallsWorld(t, connection.ValueAsk)
			w.runOfAChatTurn(t)
			made := w.make(t, "create", `{}`)
			w.caller.answer = &connection.Answer{Outcome: connection.CallNotKnown}
			unclear := w.press(t, w.shown(t, made.ID), connection.PressAllow)
			require.Equal(t, connection.CallUnclear, unclear.State)

			c.ends(t, w, unclear)

			got := w.shown(t, made.ID)
			assert.Equal(t, connection.CallEnded, got.State)
			assert.Equal(t, connection.ReasonNoAnswer, got.Reason)
			assert.Empty(t, got.Presses)
		})
	}
}

// TestConnectionCall_ASweepStepThatFailsStopsNoOther holds that each
// step of the sweep runs for itself.
func TestConnectionCall_ASweepStepThatFailsStopsNoOther(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	lapsing := w.make(t, "create", `{}`)
	handed := w.make(t, "create", `{}`)
	execSQL(t, w.pool, `UPDATE connection_calls SET asked_at = now() - interval '8 days' WHERE id = $1`, lapsing.ID)
	execSQL(t, w.pool, `UPDATE connection_calls SET state = 'handing', handed_at = now() - interval '4 minutes'
		WHERE id = $1`, handed.ID)
	// The first step cannot write its row.
	execSQL(t, w.pool, `CREATE OR REPLACE FUNCTION connection_calls_test_refuse() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by the test'; END $$`)
	execSQL(t, w.pool, `CREATE TRIGGER connection_calls_test_refuse BEFORE UPDATE ON connection_calls
		FOR EACH ROW WHEN (OLD.id = '`+handed.ID.String()+`') EXECUTE FUNCTION connection_calls_test_refuse()`)
	t.Cleanup(func() {
		execSQL(t, w.pool, `DROP TRIGGER connection_calls_test_refuse ON connection_calls`)
	})

	assert.Error(t, w.store.Sweep(ctx))
	assert.Equal(t, connection.CallLapsed, w.shown(t, lapsing.ID).State)
}

// TestConnectionCall_ABotThatIsGoneKeepsNoConnection holds that no gift
// outlives a bot of a cluster.
func TestConnectionCall_ABotThatIsGoneKeepsNoConnection(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	execSQL(t, w.pool, `DELETE FROM bots WHERE grn = $1`, w.bot.String())

	assert.Zero(t, w.count(t, `SELECT count(*) FROM connection_bots WHERE bot_grn = $1`, w.bot.String()))
	got := w.shown(t, made.ID)
	assert.Equal(t, connection.CallCanceled, got.State)
	assert.Equal(t, connection.ReasonBotGone, got.Reason)
}

// TestConnectionCall_ADeclaredBotThatIsGoneKeepsNoConnection is the same
// for a bot a declaration alone holds, deleted or left a tombstone.
func TestConnectionCall_ADeclaredBotThatIsGoneKeepsNoConnection(t *testing.T) {
	for name, gone := range map[string]string{
		"tombstoned": `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`,
		"deleted":    `DELETE FROM bot_declarations WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			w := newCallsWorld(t, connection.ValueAsk)
			record, _ := tokenRecords(t, w.pool, w.acme.Identifier)
			bot := declaredBot(t, w.acme.Identifier)
			placeBot(t, w.pool, record, bot, false)
			_, err := w.service.SetBotConnection(ctx, w.acme, "called", bot, connection.ValueAsk, w.ada)
			require.NoError(t, err)
			given := func() int {
				return w.count(t, `SELECT count(*) FROM connection_bots WHERE bot_grn = $1`, bot.String())
			}
			require.Equal(t, 1, given())

			execSQL(t, w.pool, gone, bot.Identifier)

			assert.Zero(t, given())
		})
	}
}

// TestConnectionCall_AnAnswererSuspendedReadsAndPressesNothing holds
// that who answers is an active member.
func TestConnectionCall_AnAnswererSuspendedReadsAndPressesNothing(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)
	_, err := orgpg.New(w.pool).SuspendMember(ctx, w.acme, w.bea, org.RoleMember)
	require.NoError(t, err)

	_, err = w.calls.Get(ctx, w.acme, w.bea, made.ID)
	assert.ErrorIs(t, err, connection.ErrNoCall)
	_, err = w.calls.Press(ctx, w.acme, w.bea, made.ID, ask.Revision, ask.Digest, connection.PressAllow)
	assert.ErrorIs(t, err, connection.ErrNoCall)
	assert.Empty(t, w.caller.sent)
}

// TestConnectionCall_AnOrganizationWithAWaitingAskIsDeleted holds that
// no row of a call stands in the way.
func TestConnectionCall_AnOrganizationWithAWaitingAskIsDeleted(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	w.make(t, "create", `{}`)

	require.NoError(t, deleteOrg(ctx, orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)), w.acme))

	for _, table := range []string{"connection_calls", "connection_bots", "inbox_rows"} {
		assert.Zero(t, w.count(t, `SELECT count(*) FROM `+table+` WHERE org_grn = $1`, w.acme.String()), table)
	}
}

// TestConnectionCall_ACLIsSessionReadsPressesAndSetsNothing: a browser's
// session and an app's, which is bound to a key, do what a CLI's may not.
func TestConnectionCall_ACLIsSessionReadsPressesAndSetsNothing(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	sessions := authnpg.NewSessionStore(w.pool)
	for _, name := range []string{"app", "cli"} {
		tokens, err := authn.NewDeviceTokens(time.Now())
		require.NoError(t, err)
		require.NoError(t, sessions.CreateDevice(ctx, w.bea, authn.DeviceOpening{
			Client: "garam", Key: strings.Repeat(name[:1], 43), Tokens: tokens}))
		h.tokens[name] = tokens.Access
	}
	// A CLI's session is the same without the key.
	execSQL(t, w.pool, `UPDATE sessions SET cnf_jkt = NULL, device_name = NULL, last_used_at = NULL
		WHERE cnf_jkt = $1`, strings.Repeat("c", 43))
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)
	org := "/v1/orgs/" + w.acme.Identifier
	call := org + "/connection-calls/" + made.ID.String()
	bot := org + "/bots/" + w.bot.Identifier
	routes := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, call, nil},
		{http.MethodPost, call + "/answer", map[string]any{"press": "deny", "revision": ask.Revision, "digest": ask.Digest}},
		{http.MethodPut, bot + "/connections/called", map[string]any{"value": "allow"}},
		{http.MethodPut, bot + "/answerer", map[string]any{"answerer": w.bea.String()}},
		{http.MethodDelete, bot + "/connections/called", nil},
	}

	for _, r := range routes {
		status, _, body := h.do("cli", r.method, r.path, r.body)
		assert.Equal(t, http.StatusForbidden, status, "%s %s: %v", r.method, r.path, body)
	}
	assert.Equal(t, connection.CallWaiting, w.shown(t, made.ID).State)
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM connection_bots WHERE value = 'ask' AND bot_grn = $1`,
		w.bot.String()))
	for _, who := range []string{"app", "bea"} {
		for _, r := range routes[:2] {
			status, _, body := h.do(who, r.method, r.path, r.body)
			assert.Equal(t, http.StatusOK, status, "%s %s %s: %v", who, r.method, r.path, body)
		}
	}
}
