package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	botswitchpg "github.com/garamsh/garam-server/platform/internal/botswitch/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

// switchWorld is a cluster's bot with an owner, an administrator and a
// member, served with its switches.
type switchWorld struct {
	cardWorld
	switches *botswitchpg.Store
	api      *api.Server
}

func newSwitchWorld(t *testing.T, name string) switchWorld {
	t.Helper()
	var served *api.Server
	w := switchWorld{cardWorld: newCardWorld(t, name, func(s *api.Server, pool *pgxpool.Pool) {
		served = s
		bots := botpg.New(pool, keySpace(t, pool))
		apps := apppg.New(pool)
		s.WithApps(apps, apps, bots, bots, bots).WithBotRuns(botrunpg.New(pool)).
			WithBotSwitches(botswitchpg.New(pool))
	})}
	w.switches, w.api = botswitchpg.New(w.pool), served
	// A second administrator beside w.admin.
	execSQL(t, w.pool, `UPDATE org_members SET role = 'admin' WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.owner.String())
	w.declare("apiKey")
	return w
}

// declare writes the bot's declaration as a release before this one may
// have, signing in by auth.
func (w switchWorld) declare(auth string) {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE bot_declarations SET object = jsonb_build_object(
		'apiVersion', 'bot.garam.sh/v1alpha1', 'kind', 'Bot',
		'metadata', jsonb_build_object('name', id, 'namespace', namespace),
		'spec', jsonb_build_object('persona', jsonb_build_object('role', 'Reviewer'),
			'agent', jsonb_build_object('harness', 'claude-code', 'auth', $2::text))) WHERE id = $1`,
		w.bot.Identifier, auth)
}

// run is an open run of kind of the bot of.
func (w switchWorld) run(kind string, of grn.GRN) string {
	w.t.Helper()
	id := uuid.NewString()
	execSQL(w.t, w.pool, `INSERT INTO bot_runs (id, org_grn, bot_grn, kind) VALUES ($1, $2, $3, $4)`,
		id, w.org.String(), of.String(), kind)
	return id
}

// turnOf makes run the work of a turn of the bot's chat, and answers
// whether that turn was told to stop.
func (w switchWorld) turnOf(run string) (stopped func() bool) {
	w.t.Helper()
	var turn uuid.UUID
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `
		WITH m AS (INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
			VALUES ($1, $2, $3, false, 'hi') RETURNING org_grn, recipient_grn, id, seq)
		INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq)
		SELECT * FROM m RETURNING id`, w.org.String(), w.admin.String(), w.bot.String()).Scan(&turn))
	execSQL(w.t, w.pool, `UPDATE bot_runs SET turn_id = $2 WHERE id = $1`, run, turn)
	return func() (told bool) {
		w.t.Helper()
		require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT stopped_at IS NOT NULL FROM bot_chat_turns WHERE id = $1`, turn).Scan(&told))
		return told
	}
}

func (w switchWorld) told(run string) (told bool) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT stop_at IS NOT NULL FROM bot_runs WHERE id = $1`, run).Scan(&told))
	return told
}

func (w switchWorld) held() botswitch.Hold {
	w.t.Helper()
	held, err := w.ask()
	require.NoError(w.t, err)
	return held
}

// ask is held as a hand-out asks it, in a transaction with its keys.
func (w switchWorld) ask() (held botswitch.Hold, err error) {
	w.t.Helper()
	err = keySpace(w.t, w.pool).WithSpaceKeys(w.t.Context(), "ask the switches", func(tx pgx.Tx, keys seal.Keys) (err error) {
		held, err = w.switches.Held(w.t.Context(), tx, keys, w.org, w.bot)
		return err
	})
	return held, err
}

// rows counts the switches kept of the bot.
func (w switchWorld) rows() (n int) {
	w.t.Helper()
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(), `SELECT count(*) FROM bot_work_settings WHERE bot_grn = $1`,
		w.bot.String()).Scan(&n))
	return n
}

// send asks the route at path under the organization as who, and reads
// a 200 into out.
func (w switchWorld) send(who grn.GRN, method, path string, body, out any) (int, string) {
	w.t.Helper()
	sent, err := json.Marshal(body)
	require.NoError(w.t, err)
	r, err := http.NewRequestWithContext(w.t.Context(), method, w.server.URL+"/v1/orgs/"+w.org.Identifier+path, bytes.NewReader(sent))
	require.NoError(w.t, err)
	r.Header.Set("Authorization", "Bearer "+w.sessions[who])
	r.Header.Set("Content-Type", "application/json")
	got, err := w.server.Client().Do(r)
	require.NoError(w.t, err)
	defer func() { _ = got.Body.Close() }()
	answered, err := io.ReadAll(got.Body)
	require.NoError(w.t, err)
	if got.StatusCode == http.StatusOK && out != nil {
		require.NoError(w.t, json.Unmarshal(answered, out))
	}
	return got.StatusCode, string(answered)
}

func (w switchWorld) of() string { return "/bots/" + w.bot.Identifier + "/work" }

func (w switchWorld) read(who grn.GRN) apigen.BotWork {
	w.t.Helper()
	var out apigen.BotWork
	status, body := w.send(who, http.MethodGet, w.of(), nil, &out)
	require.Equal(w.t, http.StatusOK, status, body)
	return out
}

func (w switchWorld) turn(who grn.GRN, change apigen.BotWorkChange) (int, string) {
	w.t.Helper()
	return w.send(who, http.MethodPatch, w.of(), change, nil)
}

func on(value bool) apigen.BotWorkChange { return apigen.BotWorkChange{StartsItself: &value} }

func TestBotSwitch_NoRowIsOnAndTheFirstSwitchThatHoldsIsAnswered(t *testing.T) {
	w := newSwitchWorld(t, "switchheld")
	ctx := t.Context()
	assert.Equal(t, botswitch.HeldNone, w.held())
	require.NoError(t, w.switches.SetBot(ctx, w.org, w.bot, false, w.admin))
	assert.Equal(t, botswitch.HeldByBot, w.held())
	require.NoError(t, w.switches.SetOrg(ctx, w.org, false, w.admin))
	assert.Equal(t, botswitch.HeldByOrg, w.held())
	require.NoError(t, w.switches.SetBot(ctx, w.org, w.bot, true, w.admin))
	assert.Equal(t, botswitch.HeldByOrg, w.held())
	require.NoError(t, w.switches.SetOrg(ctx, w.org, true, w.admin))
	assert.Equal(t, botswitch.HeldNone, w.held())
}

func TestBotSwitch_OffTellsTheRunsNobodysTurnBeganToStop(t *testing.T) {
	w := newSwitchWorld(t, "switchstops")
	ctx := t.Context()
	other := declareClusterBot(t, w.registrationWorld, w.instance, "decl-switchstops-other")
	given, automation, chatting := w.run("given", w.bot), w.run("automation", w.bot), w.run("chat", w.bot)
	owned, others := w.run("owner", w.bot), w.run("wait", other)
	givenTurn, chatTurn := w.turnOf(given), w.turnOf(chatting)

	n, err := w.switches.Running(ctx, w.org, w.bot)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = w.switches.Running(ctx, w.org, grn.GRN{})
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	require.NoError(t, w.switches.SetBot(ctx, w.org, w.bot, false, w.admin))
	assert.True(t, w.told(given))
	assert.True(t, w.told(automation))
	assert.True(t, givenTurn(), "the process hears of it on the turn")
	assert.False(t, chatTurn())
	for name, run := range map[string]string{"a chat": chatting, "the owner's": owned, "another bot's": others} {
		assert.False(t, w.told(run), name)
	}

	require.NoError(t, w.switches.SetOrg(ctx, w.org, false, w.admin))
	assert.True(t, w.told(others))
	assert.False(t, w.told(chatting))
}

// A hand-out holds the switches until its run is written, so that a
// stop pressed meanwhile waits and then reaches the run.
func TestBotSwitch_AStopWaitsForAHandOutAndThenReachesItsRun(t *testing.T) {
	for name, stop := range map[string]func(context.Context, switchWorld) error{
		"the organization's": func(ctx context.Context, w switchWorld) error {
			return w.switches.SetOrg(ctx, w.org, false, w.admin)
		},
		"the bot's": func(ctx context.Context, w switchWorld) error {
			return w.switches.SetBot(ctx, w.org, w.bot, false, w.admin)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSwitchWorld(t, "switchwaits"+name[:3])
			ctx := t.Context()
			tx, err := w.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			held, err := w.switches.Held(ctx, tx, nil, w.org, w.bot)
			require.NoError(t, err)
			require.Equal(t, botswitch.HeldNone, held)

			stopped := make(chan error, 1)
			go func() { stopped <- stop(ctx, w) }()
			select {
			case err := <-stopped:
				t.Fatalf("the stop did not wait for the hand-out: %v", err)
			case <-time.After(500 * time.Millisecond):
			}
			run := uuid.NewString()
			_, err = tx.Exec(ctx, `INSERT INTO bot_runs (id, org_grn, bot_grn, kind) VALUES ($1, $2, $3, 'given')`,
				run, w.org.String(), w.bot.String())
			require.NoError(t, err)
			require.NoError(t, tx.Commit(ctx))
			require.NoError(t, <-stopped)
			assert.True(t, w.told(run))
		})
	}
}

func TestBotSwitch_ABotIsSwitchedByWhoMayConfigureIt(t *testing.T) {
	w := newSwitchWorld(t, "switchapi")

	read := w.read(w.sender)
	assert.True(t, read.StartsItself)
	assert.False(t, read.MayTurn)
	assert.True(t, read.MayGive)
	assert.Nil(t, read.ChangedBy)
	assert.Nil(t, read.OrgStopped)
	assert.Nil(t, read.Subscription)

	status, body := w.turn(w.sender, on(false))
	assert.Equal(t, http.StatusForbidden, status, string(body))
	assert.Equal(t, botswitch.HeldNone, w.held())
	status, body = w.turn(w.admin, on(true))
	require.Equal(t, http.StatusOK, status, string(body))
	assert.Zero(t, w.rows(), "it was on as it stood")
	assert.Nil(t, w.read(w.admin).ChangedBy)

	w.run("given", w.bot)
	assert.Equal(t, 1, w.read(w.admin).Running)
	status, body = w.turn(w.admin, on(false))
	require.Equal(t, http.StatusOK, status, string(body))
	read = w.read(w.admin)
	assert.False(t, read.StartsItself)
	assert.True(t, read.MayTurn)
	assert.Zero(t, read.Running)
	require.NotNil(t, read.ChangedBy)
	assert.Equal(t, w.admin.String(), read.ChangedBy.Id)
	assert.Equal(t, "Ann", read.ChangedBy.Name)
	assert.Equal(t, botswitch.HeldByBot, w.held())

	// Saying what already holds changes nothing.
	status, _ = w.turn(w.owner, on(false))
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, read.ChangedAt, w.read(w.admin).ChangedAt)
	assert.Equal(t, w.admin.String(), w.read(w.admin).ChangedBy.Id)

	status, _ = w.turn(w.admin, on(true))
	require.Equal(t, http.StatusOK, status)
	assert.True(t, w.read(w.admin).StartsItself)

	status, body = w.turn(w.admin, apigen.BotWorkChange{})
	assert.Equal(t, http.StatusBadRequest, status, body)
}

func TestBotSwitch_ABotOnASubscriptionIsOffAndTurnedOnByNobody(t *testing.T) {
	w := newSwitchWorld(t, "switchsub")
	w.declare("subscription")

	read := w.read(w.admin)
	assert.False(t, read.StartsItself)
	assert.False(t, read.MayTurn)
	require.NotNil(t, read.Subscription)
	assert.Nil(t, read.Subscription.Person)
	assert.Equal(t, botswitch.HeldByBot, w.held(), "nobody switched it")

	status, body := w.turn(w.admin, on(true))
	assert.Equal(t, http.StatusForbidden, status)
	assert.Contains(t, body, "bot.subscription")
	status, body = w.turn(w.admin, on(false))
	assert.Equal(t, http.StatusOK, status, body, "it is turned off by who may configure it")
}

// A row that says on, written while the bot signed in by a key, turns no
// subscription on, and a row that says off stays as the bot changes back.
func TestBotSwitch_ARowTurnsNoSubscriptionOnAndOutlivesTheChange(t *testing.T) {
	w := newSwitchWorld(t, "switchrow")
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.admin))
	w.declare("subscription")
	w.declare("apiKey")
	assert.Equal(t, botswitch.HeldByBot, w.held(), "nothing turned it on meanwhile")
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.admin))
	assert.Equal(t, botswitch.HeldNone, w.held())

	w.declare("subscription")
	assert.Equal(t, botswitch.HeldByBot, w.held())
	read := w.read(w.admin)
	assert.False(t, read.StartsItself)
	assert.False(t, read.MayTurn)
}

func TestBotSwitch_ADeclarationThatIsGoneOrDoesNotReadLetsNothingStart(t *testing.T) {
	w := newSwitchWorld(t, "switchgone")
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, false, w.admin))
	require.NoError(t, w.switches.SetBot(t.Context(), w.org, w.bot, true, w.admin))
	require.Equal(t, botswitch.HeldNone, w.held())

	execSQL(t, w.pool, `UPDATE bot_declarations SET object = jsonb_set(object, '{spec,agent,auth}', '7') WHERE id = $1`,
		w.bot.Identifier)
	held, err := w.ask()
	require.Error(t, err)
	assert.Equal(t, botswitch.HeldUnknown, held)

	w.declare("apiKey")
	require.Equal(t, 1, w.rows())
	execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	assert.Zero(t, w.rows(), "the switch goes with the declaration")
	held, err = w.ask()
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound)
	assert.Equal(t, botswitch.HeldUnknown, held)
}

// A declaration written before the API refused a subscription may be
// kept sealed, and still keeps its bot from starting by itself.
func TestBotSwitch_ASealedSubscriptionDeclarationIsReadAtAHandOut(t *testing.T) {
	w := newSwitchWorld(t, "switchsealed")
	written, err := bot.ParseDeclaredObject([]byte(`{"apiVersion":"bot.garam.sh/v1alpha1","kind":"Bot",
		"metadata":{"namespace":"team-a","name":"signed-in"},
		"spec":{"persona":{"role":"Reviewer"},"agent":{"harness":"claude-code","auth":"subscription"}}}`))
	require.NoError(t, err)
	_, _, err = botpg.New(w.pool, keySpace(t, w.pool)).Declare(t.Context(), w.instance, "decl-switchsealed-in", written)
	require.NoError(t, err)
	var sealed bool
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT object_sealed IS NOT NULL FROM bot_declarations
		WHERE instance_grn = $1 AND id = 'decl-switchsealed-in'`, w.instance.String()).Scan(&sealed))
	require.True(t, sealed, "the world keeps declarations sealed")

	w.bot = bot.BotGRN(w.org.Identifier, "decl-switchsealed-in")
	assert.Equal(t, botswitch.HeldByBot, w.held())
}

func TestBotSwitch_ABotNoClusterRunsIsNotFound(t *testing.T) {
	w := newSwitchWorld(t, "switchpc")
	registered := activeRegistration(t, w.registrationWorld, w.owner).GRN
	status, body := w.send(w.admin, http.MethodGet, "/bots/"+registered.Identifier+"/work", nil, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.True(t, w.read(w.admin).StartsItself, "a cluster's bot is found")
}

func TestBotSwitch_TheOrganizationsIsChangedByWhoMayChangeIt(t *testing.T) {
	w := newSwitchWorld(t, "switchorg")
	given := w.run("given", w.bot)

	var of apigen.OrgBotWork
	status, body := w.send(w.sender, http.MethodGet, "/bot-work", nil, &of)
	require.Equal(t, http.StatusOK, status, body)
	assert.False(t, of.Stopped)
	assert.False(t, of.MayChange)
	assert.Equal(t, 1, of.Running)
	assert.Nil(t, of.ChangedBy)

	stop := apigen.OrgBotWorkChange{Stopped: true}
	status, body = w.send(w.sender, http.MethodPut, "/bot-work", stop, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.False(t, w.told(given))

	var changed apigen.OrgBotWork
	status, body = w.send(w.admin, http.MethodPut, "/bot-work", stop, &changed)
	require.Equal(t, http.StatusOK, status, body)
	assert.True(t, changed.Stopped)
	assert.True(t, changed.MayChange)
	assert.Zero(t, changed.Running)
	require.NotNil(t, changed.ChangedBy)
	assert.Equal(t, w.admin.String(), changed.ChangedBy.Id)
	assert.True(t, w.told(given))
	stopped := w.read(w.admin)
	require.NotNil(t, stopped.OrgStopped)
	assert.True(t, *stopped.OrgStopped)
	assert.True(t, stopped.StartsItself, "the bot's own switch stands as it was")

	// A body that does not say which lifts no stop.
	for _, said := range []any{map[string]any{}, nil, map[string]any{"stoped": true}, map[string]any{"stopped": nil}} {
		status, body = w.send(w.admin, http.MethodPut, "/bot-work", said, nil)
		assert.Equal(t, http.StatusBadRequest, status, "%v: %s", said, body)
	}
	assert.True(t, *w.read(w.admin).OrgStopped)

	var again apigen.OrgBotWork
	status, body = w.send(w.owner, http.MethodPut, "/bot-work", stop, &again)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, changed.ChangedAt, again.ChangedAt)
	assert.Equal(t, w.admin.String(), again.ChangedBy.Id)
}

// A session that a program holds with no key of its own is not a person
// by hand, and moves neither switch.
func TestBotSwitch_IsMovedByHandAlone(t *testing.T) {
	w := newSwitchWorld(t, "switchhand")
	execSQL(t, w.pool, `UPDATE sessions SET kind = 'cli' WHERE user_grn = $1`, w.admin.String())

	status, body := w.turn(w.admin, on(false))
	assert.Equal(t, http.StatusForbidden, status, body)
	status, body = w.send(w.admin, http.MethodPut, "/bot-work", apigen.OrgBotWorkChange{Stopped: true}, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, botswitch.HeldNone, w.held())

	// The same session as a browser's moves it.
	execSQL(t, w.pool, `UPDATE sessions SET kind = 'browser' WHERE user_grn = $1`, w.admin.String())
	status, body = w.turn(w.admin, on(false))
	assert.Equal(t, http.StatusOK, status, body)
}

// Each switch is a line of the access log that names who pressed it.
func TestBotSwitch_APressIsALineOfTheAccessLog(t *testing.T) {
	w := newSwitchWorld(t, "switchlog")
	// The pool the served program has tells the database who acts.
	acting := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) { cfg.PrepareConn = orgchange.Prepare })
	w.api.WithBotSwitches(botswitchpg.New(acting))
	w.server.Config.Handler = apigen.HandlerWithOptions(w.api, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      []apigen.MiddlewareFunc{api.RecordChanges},
	})

	status, body := w.turn(w.admin, on(false))
	require.Equal(t, http.StatusOK, status, body)
	status, body = w.send(w.admin, http.MethodPut, "/bot-work", apigen.OrgBotWorkChange{Stopped: true}, nil)
	require.Equal(t, http.StatusOK, status, body)

	lines := func(kind, item string) (actor, after string) {
		require.NoError(t, w.pool.QueryRow(t.Context(),
			`SELECT coalesce(actor_grn, ''), coalesce(after::text, '') FROM org_changes WHERE kind = $1 AND item = $2
			ORDER BY at DESC LIMIT 1`, kind, item).Scan(&actor, &after))
		return actor, after
	}
	actor, after := lines("bots", w.bot.String())
	assert.Equal(t, w.admin.String(), actor)
	assert.JSONEq(t, `{"on": false}`, after)
	actor, after = lines("organization", w.org.String())
	assert.Equal(t, w.admin.String(), actor)
	assert.JSONEq(t, `{"botWorkStopped": true}`, after)
}
