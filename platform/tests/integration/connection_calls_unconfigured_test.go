package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
)

// unconfigured is what `serve api` makes of a server with no connector
// settings: no service, and the asks and calls built over none.
func (w *callsWorld) unconfigured(t *testing.T) (*coworkHTTP, *connection.Asks, *connection.Calls) {
	t.Helper()
	var none *connection.Service
	asks := connection.NewAsks(none, w.store, w.rules)
	h := w.httpServing(t, none, asks)
	h.moveTasks(true)
	return h, asks, connection.NewCalls(asks, w.marker)
}

// TestConnectionCallUnconfigured_ListsAnswer: a server with no connector
// settings fails no list, with nothing ever asked.
func TestConnectionCallUnconfigured_ListsAnswer(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	w.runOfAChatTurn(t)
	h, _, _ := w.unconfigured(t)

	body, rows := h.inbox("bea", myInbox)
	assert.Empty(t, rows)
	assert.Equal(t, float64(0), body["yours"])
	_, cards := h.cards("bea", myCards)
	assert.Empty(t, cards)
	_, cards = h.cards("cal", w.chatCards())
	assert.Empty(t, cards)
}

// TestConnectionCallUnconfigured_LeftoverAsks: the connectors turned off
// after a call was asked. The lists answer without what was asked,
// nothing waits for a press, and what would need a connector is refused.
func TestConnectionCallUnconfigured_LeftoverAsks(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	w.runOfAChatTurn(t)
	made := w.make(t, "create", `{"title":"the-argument"}`)
	shown := w.shown(t, made.ID)
	h, asks, calls := w.unconfigured(t)

	body, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 1, body)
	assert.Equal(t, "hidden", rows[0]["preview"])
	assert.Equal(t, "none", rows[0]["turn"])
	assert.NotContains(t, rows[0], "ask")
	assert.NotContains(t, rows[0], "title")
	assert.Equal(t, float64(0), body["yours"])
	_, cards := h.cards("bea", myCards)
	assert.Empty(t, cards)
	_, cards = h.cards("cal", w.chatCards())
	assert.Empty(t, cards)

	path := "/v1/orgs/" + w.acme.Identifier + "/connection-calls/" + made.ID.String()
	status, _, said := h.do("bea", http.MethodGet, path, nil)
	assert.Equal(t, http.StatusServiceUnavailable, status, said)
	assert.Equal(t, "unavailable", said["kind"], said)
	_, err := asks.Get(ctx, w.acme, w.bea, made.ID)
	assert.ErrorIs(t, err, connection.ErrNotConfigured)
	_, err = asks.Press(ctx, w.acme, w.bea, made.ID, shown.Revision, shown.Digest, connection.PressAllow)
	assert.ErrorIs(t, err, connection.ErrNotConfigured)

	tools, err := calls.Tools(ctx, w.acme, w.bot, w.run)
	require.NoError(t, err)
	assert.Empty(t, tools)
	_, err = calls.Make(ctx, w.request("create", `{}`))
	assert.ErrorIs(t, err, connection.ErrNotConfigured)
	_, err = calls.Read(ctx, w.acme, w.bot, w.run, made.ID)
	assert.ErrorIs(t, err, connection.ErrNotConfigured)
	_, err = calls.Shown(ctx, made)
	assert.ErrorIs(t, err, connection.ErrNotConfigured)

	// What stood too long is still ended, and stopping waits for none.
	execSQL(t, w.pool, `UPDATE connection_calls SET asked_at = now() - interval '30 days' WHERE id = $1`, made.ID)
	require.NoError(t, w.store.Sweep(ctx))
	require.NoError(t, asks.Drain(ctx))
	var state string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT state FROM connection_calls WHERE id = $1`,
		made.ID).Scan(&state))
	assert.NotEqual(t, string(connection.CallWaiting), state)

	status, refused := h.markRows("bea", myInbox, map[string]any{"done": true}, rows[0])
	assert.Equal(t, http.StatusNoContent, status, refused)
}
