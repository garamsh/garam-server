package integration_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam-server/platform/internal/operator"
)

// personOnly makes the provider of "called" work for a person alone.
func (w *callsWorld) personOnly() {
	w.cfg.Providers.List[0].PersonOnly = true
	w.service = connection.NewService(connectionpg.New(w.pool), w.cfg)
	w.calls = connection.NewCalls(connection.NewAsks(w.service, w.store, w.rules), w.marker)
}

// askedByABot makes the world's run one a bot asked for.
func (w *callsWorld) askedByABot(t *testing.T) {
	t.Helper()
	execSQL(t, w.pool, `UPDATE bot_run_askers SET who_grn = $2 WHERE run_id = $1`, w.run, w.bot.String())
}

func (w *callsWorld) listed(t *testing.T, run uuid.UUID) []string {
	t.Helper()
	tools, err := w.calls.Tools(context.Background(), w.acme, w.bot, run)
	require.NoError(t, err)
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

// TestConnectionCall_APersonOnlyConnectionServesAPersonsWorkAlone holds
// the list and the call to who asked for the run.
func TestConnectionCall_APersonOnlyConnectionServesAPersonsWorkAlone(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	w.personOnly()

	assert.NotEmpty(t, w.listed(t, w.run))
	assert.Equal(t, connection.CallDid, w.make(t, "create", `{}`).State)
	sent := len(w.caller.sent)

	w.askedByABot(t)
	assert.Empty(t, w.listed(t, w.run))
	_, err := w.calls.Make(ctx, w.request("create", `{}`))
	assert.ErrorIs(t, err, connection.ErrPersonOnly)

	// The owner's message is a person's only where a person sent it.
	execSQL(t, w.pool, `UPDATE bot_runs SET kind = 'owner', by_person = false WHERE id = $1`, w.run)
	assert.Empty(t, w.listed(t, w.run))
	_, err = w.calls.Make(ctx, w.request("create", `{}`))
	assert.ErrorIs(t, err, connection.ErrPersonOnly)
	assert.Len(t, w.caller.sent, sent)

	execSQL(t, w.pool, `UPDATE bot_runs SET by_person = true WHERE id = $1`, w.run)
	assert.NotEmpty(t, w.listed(t, w.run))
	assert.Equal(t, connection.CallDid, w.make(t, "create", `{}`).State)
}

// TestConnectionCall_APressSendsNothingOfPersonOnlyForABot holds a press
// to the same question as the call that asked.
func TestConnectionCall_APressSendsNothingOfPersonOnlyForABot(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	w.personOnly()
	made := w.make(t, "create", `{}`)
	ask := w.shown(t, made.ID)

	w.askedByABot(t)
	got := w.press(t, ask, connection.PressAllow)

	assert.Equal(t, connection.ReasonBlocked, got.Reason)
	assert.Empty(t, w.caller.sent)
}

// TestConnectionCall_BlockedNamesWhatEveryCallIsRefusedOf holds that a
// screen is told a connection is blocked exactly where a call of it is.
func TestConnectionCall_BlockedNamesWhatEveryCallIsRefusedOf(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)

	w.rules.blocked = []string{"called__create"}
	blocked, err := w.calls.Blocked(ctx, w.acme, w.bot, []string{"called"})
	require.NoError(t, err)
	assert.False(t, blocked["called"], "one tool forbidden leaves the connection")

	w.rules.blocked = []string{"called"}
	blocked, err = w.calls.Blocked(ctx, w.acme, w.bot, []string{"called"})
	require.NoError(t, err)
	assert.True(t, blocked["called"])
	_, err = w.calls.Make(ctx, w.request("create", `{}`))
	assert.ErrorIs(t, err, connection.ErrBlocked)
}

// TestConnectionCall_ARefusalForARuleOrForNoPersonIsRecorded holds the
// record of the two refusals that have one.
func TestConnectionCall_ARefusalForARuleOrForNoPersonIsRecorded(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	w.personOnly()
	rows := func(reason string, reads bool) int {
		return w.count(t, `SELECT count(*) FROM audit_connection_calls
			WHERE outcome = 'denied' AND reason = $1 AND reads = $2 AND cardinality(askers) = 1`, reason, reads)
	}
	all := func() int { return w.count(t, `SELECT count(*) FROM audit_connection_calls`) }

	// A read is held so that the list of tools is.
	w.listed(t, w.run)
	w.make(t, "search", `{}`)
	w.rules.blocked = []string{"called"}
	blocked := w.request("search", `{}`)
	for range 2 {
		_, err := w.calls.Make(ctx, blocked)
		assert.ErrorIs(t, err, connection.ErrBlocked)
	}
	assert.Equal(t, 1, rows("blocked", true), "the same request again is one line")

	w.rules.blocked = nil
	w.askedByABot(t)
	_, err := w.calls.Make(ctx, w.request("create", `{}`))
	assert.ErrorIs(t, err, connection.ErrPersonOnly)
	assert.Equal(t, 1, rows("person_only", false))

	before := all()
	r := w.request("create", `{}`)
	r.Connection = "made-up"
	_, err = w.calls.Make(ctx, r)
	assert.ErrorIs(t, err, connection.ErrNotGiven)
	assert.Equal(t, before, all(), "a name the bot was not given is not recorded")
}

// TestConnectionCall_RefusalsCountAmongTheCallsAMinute holds that the
// record cannot be filled past the bot's calls a minute.
func TestConnectionCall_RefusalsCountAmongTheCallsAMinute(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	w.cfg.CallsPerMinute = 2
	w.service = connection.NewService(connectionpg.New(w.pool), w.cfg)
	w.calls = connection.NewCalls(connection.NewAsks(w.service, w.store, w.rules), w.marker)
	w.rules.blocked = []string{"called"}

	for range 2 {
		_, err := w.calls.Make(ctx, w.request("create", `{}`))
		assert.ErrorIs(t, err, connection.ErrBlocked)
	}
	_, err := w.calls.Make(ctx, w.request("create", `{}`))
	var exceeded *operator.Exceeded
	assert.ErrorAs(t, err, &exceeded)
	assert.Equal(t, 2, w.count(t, `SELECT count(*) FROM audit_connection_calls`))
}
