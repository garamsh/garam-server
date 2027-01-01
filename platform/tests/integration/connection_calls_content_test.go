package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	connectionpg "github.com/garamsh/garam-server/platform/internal/connection/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// asksToBeNamed makes the world's provider one whose service is named
// wherever its content is.
func (w *callsWorld) asksToBeNamed() {
	w.cfg.Providers.List[0].Attribution = &connection.Attribution{
		Name: "Called", URL: "https://called.example", Mark: "called"}
	w.serveAgain()
}

// serveAgain serves the world's connections by its configuration as it
// is now: a service keeps the providers it was made with.
func (w *callsWorld) serveAgain() {
	w.service = connection.NewService(connectionpg.New(w.pool), w.cfg)
	w.calls = connection.NewCalls(connection.NewAsks(w.service, w.store, w.rules), w.marker)
}

// chatTurn is a turn of who's chat with the world's bot, with the run
// that works on it and the bot's reply.
type chatTurn struct {
	id, message, reply, run uuid.UUID
}

func (w *callsWorld) turnOf(t *testing.T, who grn.GRN) chatTurn {
	t.Helper()
	var out chatTurn
	say := func(from, to grn.GRN) (id uuid.UUID, seq int64) {
		require.NoError(t, w.pool.QueryRow(context.Background(), `
			INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
			VALUES ($1, $2, $3, false, 'words') RETURNING id, seq`,
			w.acme.String(), from.String(), to.String()).Scan(&id, &seq))
		return id, seq
	}
	message, seq := say(who, w.bot)
	out.message = message
	out.reply, _ = say(w.bot, who)
	require.NoError(t, w.pool.QueryRow(context.Background(), `
		INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq, reply_id)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		w.acme.String(), w.bot.String(), message, seq, out.reply).Scan(&out.id))
	out.run = w.beginRun(t)
	execSQL(t, w.pool, `UPDATE bot_runs SET turn_id = $2 WHERE id = $1`, out.run, out.id)
	return out
}

// readIn reads the service in the turn, and answers the call.
func (w *callsWorld) readIn(t *testing.T, at chatTurn) uuid.UUID {
	t.Helper()
	w.run = at.run
	return w.make(t, "search", `{}`).ID
}

// TestContentFrom_ReachesWhatCameAfterTheReadingInItsConversation holds
// which calls, runs, turns and messages hold a service's content.
func TestContentFrom_ReachesWhatCameAfterTheReadingInItsConversation(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	w.asksToBeNamed()
	earlier, read, later, another := w.turnOf(t, w.cal), w.turnOf(t, w.cal), w.turnOf(t, w.cal), w.turnOf(t, w.bea)
	call := w.readIn(t, read)
	// A run of no chat, and one that went on in its place.
	given := w.beginRun(t)
	w.run = given
	w.make(t, "search", `{}`)
	onward := w.beginRun(t)
	execSQL(t, w.pool, `UPDATE bot_runs SET after_id = $2 WHERE id = $1`, onward, given)

	// A run whose calls read nothing to name: one that did not answer, and
	// one of a provider that asks for no name.
	nothing := w.beginRun(t)
	for _, row := range [][2]string{{"failed", "called"}, {"done", "tracker"}} {
		execSQL(t, w.pool, `INSERT INTO audit_connection_calls
			(call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, provider)
			SELECT gen_random_uuid(), org_grn, bot_grn, $2, askers, connection, tool, reads, $3, $4
			FROM audit_connection_calls WHERE call_id = $1`, call, nothing, row[0], row[1])
	}

	// A turn whose call did not answer.
	execSQL(t, w.pool, `INSERT INTO audit_connection_calls
		(call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, provider, turn_id)
		SELECT gen_random_uuid(), org_grn, bot_grn, $2, askers, connection, tool, reads, 'failed', provider, $3
		FROM audit_connection_calls WHERE call_id = $1`, call, another.run, another.id)

	named := map[string]uuid.UUID{"the call": call, "its run": read.run, "its turn": read.id,
		"its message": read.message, "its reply": read.reply, "a later turn": later.id,
		"a later message": later.message, "a later reply": later.reply, "a later run": later.run,
		"a run of no chat": given, "the run that went on": onward}
	none := map[string]uuid.UUID{"an earlier turn": earlier.id, "an earlier reply": earlier.reply,
		"an earlier run": earlier.run, "another person's turn": another.id,
		"another person's reply": another.reply, "an unknown id": uuid.New(), "nothing to name": nothing}
	var ids []uuid.UUID
	for _, id := range named {
		ids = append(ids, id)
	}
	for _, id := range none {
		ids = append(ids, id)
	}

	got, err := w.service.ContentFrom(ctx, w.acme, ids...)

	require.NoError(t, err)
	want := []connection.ContentSource{{Connection: "called",
		Attribution: *w.cfg.Providers.List[0].Attribution}}
	for name, id := range named {
		assert.Equal(t, want, got[id], name)
	}
	for name, id := range none {
		assert.Empty(t, got[id], name)
	}

	other, err := w.service.ContentFrom(ctx, grn.Org("another"), ids...)
	require.NoError(t, err)
	assert.Empty(t, other)

	w.cfg.Providers.List[0].Attribution = nil
	w.serveAgain()
	silent, err := w.service.ContentFrom(ctx, w.acme, ids...)
	require.NoError(t, err)
	assert.Empty(t, silent, "a provider that asks for no name")
}

// TestContentFrom_IsAnsweredWhereTheContentIs holds the routes that
// answer what a run read.
func TestContentFrom_IsAnsweredWhereTheContentIs(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	w.asksToBeNamed()
	h := w.http(t)
	// Who asks in the chat answers for the bot, so that the card waits
	// for them.
	_, err := w.service.NameAnswerer(context.Background(), w.acme, w.bot, w.cal)
	require.NoError(t, err)
	turn := w.turnOf(t, w.cal)
	w.readIn(t, turn)
	asked := w.make(t, "create", `{"title":"t"}`)
	org := "/v1/orgs/" + w.acme.Identifier
	want := []any{map[string]any{"connection": "called", "attribution": map[string]any{
		"name": "Called", "url": "https://called.example", "mark": "called"}}}

	get := func(who, path string) map[string]any {
		t.Helper()
		status, _, body := h.do(who, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, status, "%s: %v", path, body)
		return body
	}
	list := func(body map[string]any, key string) []map[string]any {
		var out []map[string]any
		require.Contains(t, body, key)
		for _, v := range body[key].([]any) {
			out = append(out, v.(map[string]any))
		}
		return out
	}

	assert.Equal(t, want, get("cal", org+"/connection-calls/"+asked.ID.String())["contentFrom"], "a call")

	_, cards := h.cards("cal", w.chatCards())
	require.Len(t, cards, 1)
	assert.Equal(t, want, cards[0]["contentFrom"], "a chat's card")

	_, cards = h.cards("cal", myCards)
	require.Len(t, cards, 1)
	assert.Equal(t, want, cards[0]["contentFrom"], "a card that waits")

	_, rows := h.inbox("cal", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, want, rows[0]["contentFrom"], "an Inbox row")

	for _, m := range list(get("cal", org+"/chat/messages?with="+url.QueryEscape(w.bot.String())), "messages") {
		if m["id"] == turn.reply.String() {
			assert.Equal(t, want, m["contentFrom"], "a bot's message")
		} else {
			assert.NotContains(t, m, "contentFrom", "a person's message")
		}
	}
	chats := list(get("cal", org+"/chat"), "conversations")
	require.Len(t, chats, 1)
	assert.Equal(t, want, chats[0]["last"].(map[string]any)["contentFrom"], "the last message of a chat")
	mine := list(get("cal", "/v1/me/chats"), "conversations")
	require.Len(t, mine, 1)
	assert.Equal(t, want, mine[0]["last"].(map[string]any)["contentFrom"], "a chat among every organization's")

	shown, err := w.calls.Get(context.Background(), w.acme, w.cal, asked.ID)
	require.NoError(t, err)
	status, _, body := h.do("cal", http.MethodPost, org+"/connection-calls/"+asked.ID.String()+"/answer",
		map[string]any{"revision": shown.Revision, "digest": shown.Digest, "press": "allow"})
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, want, body["contentFrom"], "a call answered")

	for _, connected := range list(get("ada", org+"/connections"), "connections") {
		if connected["name"] == "called" {
			assert.Equal(t, want[0].(map[string]any)["attribution"], connected["attribution"])
		}
	}
	var asks int
	for _, p := range list(get("ada", org+"/connection-providers"), "providers") {
		if p["attribution"] != nil {
			asks++
			assert.Equal(t, want[0].(map[string]any)["attribution"], p["attribution"])
		}
	}
	assert.Equal(t, 1, asks)
}

// TestContentFrom_ACardAnsweredSaysWhatItWasAskedAfter holds the answer to
// a card of a chat, which an app draws in the card's place, and the refusal
// that answers a second press.
func TestContentFrom_ACardAnsweredSaysWhatItWasAskedAfter(t *testing.T) {
	w := newCardWorld(t, "cardsource", func(s *api.Server, p *pgxpool.Pool) {
		s.WithConnections(connection.NewService(connectionpg.New(p), connection.Config{Providers: connection.Providers{
			List: []connection.Provider{{ID: "called", Attribution: &connection.Attribution{
				Name: "Called", URL: "https://called.example", Mark: "called"}}}}}))
	})
	execSQL(t, w.pool, `INSERT INTO audit_connection_calls
		(call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, provider, turn_id)
		SELECT gen_random_uuid(), org_grn, bot_grn, gen_random_uuid(), '{}', 'called', 'search', true,
			'done', 'called', id FROM bot_chat_turns WHERE org_grn = $1`, w.org.String())
	status, _ := w.put(chooseDraft())
	require.Equal(t, http.StatusNoContent, status)
	c := w.waiting()

	answered := w.press(w.owner, c.Id, c.Revision, "accept", c.Choices[0].Const, "")
	again := w.press(w.owner, c.Id, c.Revision, "cancel", "", "")

	require.Equal(t, http.StatusOK, answered.StatusCode(), string(answered.Body))
	assert.Contains(t, string(answered.Body), `"contentFrom"`)
	require.Equal(t, http.StatusConflict, again.StatusCode(), string(again.Body))
	assert.Contains(t, string(again.Body), `"contentFrom"`)
}
