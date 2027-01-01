package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/connection"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/grn"
)

// http serves the world's organization to its members, its tasks moved.
func (w *callsWorld) http(t *testing.T) *coworkHTTP {
	t.Helper()
	h := w.httpServing(t, w.service, connection.NewAsks(w.service, w.store, w.rules))
	h.moveTasks(true)
	return h
}

// httpServing serves the world with the connections and the asks given.
func (w *callsWorld) httpServing(t *testing.T, service *connection.Service, asks *connection.Asks) *coworkHTTP {
	t.Helper()
	p := w.pool
	sessions := authnpg.NewSessionStore(p)
	// The connection stack's ada has no record of their own.
	require.NoError(t, userpg.New(p).Create(context.Background(), user.New(w.ada, "ada")))
	require.NoError(t, orgpg.New(p).AddMember(context.Background(), org.NewMembership(w.acme, w.ada, org.RoleOwner)))
	h := &coworkHTTP{t: t, acme: w.acme, tokens: map[string]string{}, db: p}
	for name, who := range map[string]grn.GRN{"ada": w.ada, "bea": w.bea, "cal": w.cal} {
		token, err := authn.NewToken()
		require.NoError(t, err)
		require.NoError(t, sessions.Create(context.Background(), token, authn.NewSession(who, time.Hour)))
		h.tokens[name] = token
	}
	orgs := orgpg.New(p)
	server := api.NewServer(userpg.New(p), orgs, botpg.NewExecutionStore(p), operatorpg.New(p), nil,
		sessions, nil, nil, nil, nil, newCurrentDecisions(p),
		cli.NewAuthorityService(p, newCurrentDecisions(p)),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithPolicyRelay(&listedPolicies{}).
		WithChat(chatpg.New(p, documentpg.New(p, yjsEngine(t), spaceKeys(t)))).
		WithChatCards(chatpg.NewCards(documentpg.New(p, yjsEngine(t), spaceKeys(t)))).
		WithCowork(documentpg.New(p, yjsEngine(t), spaceKeys(t))).
		WithTasks(taskpg.New(keySpace(t, p).Scoped(seal.Tasks))).
		WithConnectionAsks(asks).
		WithConnections(service)
	h.server = httptest.NewServer(apigen.HandlerWithOptions(server, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
	}))
	t.Cleanup(h.server.Close)
	return h
}

func inboxCallLink(w *callsWorld, id uuid.UUID) string {
	return w.bot.String() + "#call=" + id.String()
}

// TestConnectionCallInbox_ARequestIsReadAndMarked holds ADR-0477
// decision 8 in the Inbox: who answers reads the ask there, and it is
// not put away while it waits.
func TestConnectionCallInbox_ARequestIsReadAndMarked(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	made := w.make(t, "create", `{"title":"the-argument"}`)

	body, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 1, body)
	row := rows[0]
	assert.Equal(t, "request", row["kind"])
	assert.Equal(t, "call", row["of"].(map[string]any)["type"])
	assert.Equal(t, made.ID.String(), row["of"].(map[string]any)["id"])
	assert.Equal(t, inboxCallLink(w, made.ID), row["link"])
	assert.Equal(t, "yours", row["turn"])
	assert.Equal(t, "none", row["reply"])
	assert.Equal(t, "read", row["preview"])
	assert.Equal(t, "called__create", row["line"])
	assert.Equal(t, "in_org", row["from"].(map[string]any)["standing"])
	assert.Equal(t, true, row["from"].(map[string]any)["bot"])
	ask := row["ask"].(map[string]any)
	assert.Empty(t, ask["buttons"])
	call := ask["call"].(map[string]any)
	assert.Equal(t, made.ID.String(), call["id"])
	assert.Equal(t, []any{"allow", "deny"}, call["presses"])
	assert.Contains(t, call["asked"].(map[string]any), "digest")
	assert.Equal(t, float64(1), body["yours"])
	assert.Equal(t, float64(1), body["unread"])

	for _, other := range []string{"ada", "cal"} {
		_, none := h.inbox(other, myInbox)
		assert.Empty(t, none, other)
	}

	_, one := h.inbox("bea", myInbox+"?link="+url.QueryEscape(inboxCallLink(w, made.ID)))
	assert.Len(t, one, 1)
	other := grn.New(w.acme.Identifier, "bot", uuid.NewString()).String()
	_, none := h.inbox("bea", myInbox+"?link="+url.QueryEscape(other))
	assert.Empty(t, none)

	status, refused := h.markRows("bea", myInbox, map[string]any{"done": true, "read": true}, row)
	assert.Equal(t, http.StatusConflict, status, refused)
	assert.Equal(t, "inbox.your_turn", refused["reason"], refused)
	_, rows = h.inbox("bea", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, false, rows[0]["read"], "nothing is marked")

	status, refused = h.markRows("bea", myInbox, map[string]any{"read": true, "later": timeIn(48)}, row)
	require.Equal(t, http.StatusNoContent, status, refused)
	body, rows = h.inbox("bea", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, true, rows[0]["read"])
	assert.Equal(t, float64(0), body["yours"], "put off, it is not counted")
	assert.Equal(t, float64(0), body["unread"])
	_, none = h.inbox("bea", myInbox+"?unread=true")
	assert.Empty(t, none)

	w.press(t, w.shown(t, made.ID), connection.PressDeny)
	_, rows = h.inbox("bea", myInbox)
	require.Len(t, rows, 1)
	assert.NotContains(t, rows[0], "ask")
	assert.Equal(t, "none", rows[0]["turn"])
	outcome := rows[0]["outcome"].(map[string]any)
	assert.Equal(t, false, outcome["takenBack"])
	assert.Equal(t, "in_org", outcome["by"].(map[string]any)["standing"])

	status, refused = h.markRows("bea", myInbox, map[string]any{"done": true}, rows[0])
	require.Equal(t, http.StatusNoContent, status, refused)
	_, none = h.inbox("bea", myInbox)
	assert.Empty(t, none)
	_, away := h.inbox("bea", myInbox+"?done=true")
	assert.Len(t, away, 1)
}

// TestConnectionCallInbox_ARowSaysNothingToWhoAnswersNoMore holds
// ADR-0477 decision 8: the ask is read by who answers now.
func TestConnectionCallInbox_ARowSaysNothingToWhoAnswersNoMore(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	w.make(t, "create", `{"title":"the-argument"}`)
	_, err := w.service.NameAnswerer(context.Background(), w.acme, w.bot, w.ada)
	require.NoError(t, err)

	body, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 2, "the notice that somebody else answers, and the ask")
	assert.Equal(t, "event", rows[0]["kind"])
	rows = rows[1:]
	assert.Equal(t, "hidden", rows[0]["preview"])
	assert.Equal(t, "none", rows[0]["turn"])
	assert.NotContains(t, rows[0], "ask")
	assert.NotContains(t, rows[0], "title")
	assert.Equal(t, float64(0), body["yours"])
	status, refused := h.markRows("bea", myInbox, map[string]any{"done": true}, rows[0])
	assert.Equal(t, http.StatusNoContent, status, refused)
}

// TestConnectionCallInbox_IsPagedAmongTheTasks: the calls of a bot are
// one link, paged among the tasks by its newest row, each row once.
func TestConnectionCallInbox_IsPagedAmongTheTasks(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	task := func(title string) string {
		id := uuid.NewString()
		status, _, said := h.do("ada", http.MethodPost, "/v1/orgs/"+w.acme.Identifier+"/tasks",
			map[string]any{"id": id, "title": title, "assignee": w.bea.String()})
		require.Equal(t, http.StatusCreated, status, said)
		return grn.New(w.acme.Identifier, "task", id).String()
	}
	older := task("Older")
	first := w.make(t, "create", `{}`)
	between := task("Between")
	second := w.make(t, "create", `{}`)
	// The bot's link stands where its newest row does.
	calls := []string{inboxCallLink(w, second.ID), inboxCallLink(w, first.ID)}
	want := append(slices.Clone(calls), between, older)

	walk := func(query string) (got []string, yours any) {
		path := myInbox + "?" + query
		for range 8 {
			body, rows := h.inbox("bea", path)
			if yours == nil {
				yours = body["yours"]
			}
			for _, r := range rows {
				link, _, _ := strings.Cut(r["link"].(string), "#question=")
				got = append(got, link)
			}
			next, _ := body["nextPageToken"].(string)
			if next == "" {
				break
			}
			path = myInbox + "?" + query + "&pageToken=" + url.QueryEscape(next)
		}
		return got, yours
	}
	for _, size := range []string{"1", "2", "3"} {
		got, yours := walk("pageSize=" + size)
		assert.Equal(t, want, got, size)
		assert.Equal(t, float64(4), yours, "one for a link, and one for each further open call")
		got, _ = walk("pageSize=" + size + "&link=" + url.QueryEscape(w.bot.String()))
		assert.Equal(t, calls, got, size)
	}

	// A link holds its latest 20 rows, and says that it has more.
	for range 19 {
		w.make(t, "create", `{}`)
		w.press(t, w.shown(t, w.latestCall(t)), connection.PressDeny)
	}
	body, rows := h.inbox("bea", myInbox+"?pageSize=1")
	assert.Len(t, rows, 20)
	assert.Equal(t, []any{w.bot.String()}, body["more"])
}

// TestConnectionCallInbox_ACallANoticeAndAnEventAreEachListedOnce holds
// that a notice of a connection, whose kind is event too, is not listed
// as an event of a service as well, and that pages hold each row once.
func TestConnectionCallInbox_ACallANoticeAndAnEventAreEachListedOnce(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	w.make(t, "create", `{}`)
	_, err := w.service.NameAnswerer(context.Background(), w.acme, w.bot, w.ada)
	require.NoError(t, err)
	page := grn.New(w.acme.Identifier, "document", uuid.NewString()).String()
	execSQL(t, w.pool, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, service, event, event_kind, locator)
		VALUES ($1, $2, 'event', $3, 'event', 'cowork', 1, 'shared', '')`, w.bea.String(), w.acme.String(), page)

	_, all := h.inbox("bea", myInbox)
	require.Len(t, all, 3)
	var want, got []string
	for _, r := range all {
		want = append(want, r["id"].(string))
	}
	assert.ElementsMatch(t, slices.Compact(slices.Sorted(slices.Values(want))), want)
	path := myInbox + "?pageSize=1"
	for range 5 {
		body, rows := h.inbox("bea", path)
		for _, r := range rows {
			got = append(got, r["id"].(string))
		}
		next, _ := body["nextPageToken"].(string)
		if next == "" {
			break
		}
		path = myInbox + "?pageSize=1&pageToken=" + url.QueryEscape(next)
	}
	assert.Equal(t, want, got)
}

func (w *callsWorld) latestCall(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT id FROM connection_calls ORDER BY asked_at DESC LIMIT 1`).Scan(&id))
	return id
}

// cards answers who's cards at path.
func (h *coworkHTTP) cards(who, path string) (map[string]any, []map[string]any) {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodGet, path, nil)
	require.Equal(h.t, http.StatusOK, status, body)
	var out []map[string]any
	for _, c := range body["cards"].([]any) {
		out = append(out, c.(map[string]any))
	}
	return body, out
}

func (w *callsWorld) chatCards() string {
	return "/v1/orgs/" + w.acme.Identifier + "/chat/cards?with=" + url.QueryEscape(w.bot.String())
}

const myCards = "/v1/me/chat-cards"

// TestConnectionCallCard_ThoseInTheChatReadWhatTheyMay holds ADR-0477
// decision 8: a call asked in a chat has its card there, whole for who
// answers and with no argument for anybody else.
func TestConnectionCallCard_ThoseInTheChatReadWhatTheyMay(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAsk)
	w.runOfAChatTurn(t)
	h := w.http(t)
	made := w.make(t, "create", `{"title":"the-argument"}`)

	_, cards := h.cards("cal", w.chatCards())
	require.Len(t, cards, 1)
	c := cards[0]
	assert.Equal(t, "call", c["kind"])
	assert.Equal(t, made.ID.String(), c["id"])
	assert.Equal(t, "open", c["state"])
	assert.Empty(t, c["message"])
	assert.Empty(t, c["choices"])
	call := c["call"].(map[string]any)
	assert.Equal(t, "waiting", call["state"])
	assert.Equal(t, w.bea.String(), call["waitsFor"].(map[string]any)["id"])
	assert.NotContains(t, call, "asked")
	assert.NotContains(t, call, "presses")
	var message string
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT message_id::text FROM bot_chat_turns WHERE org_grn = $1`, w.acme.String()).Scan(&message))
	assert.Equal(t, message, c["turn"])
	_, mine := h.cards("cal", myCards)
	assert.Empty(t, mine, "it waits for somebody else")

	_, err := w.service.NameAnswerer(context.Background(), w.acme, w.bot, w.cal)
	require.NoError(t, err)
	_, cards = h.cards("cal", w.chatCards())
	require.Len(t, cards, 1)
	assert.NotEmpty(t, cards[0]["message"])
	assert.Contains(t, cards[0]["call"].(map[string]any), "asked")
	_, mine = h.cards("cal", myCards)
	require.Len(t, mine, 1)
	assert.Equal(t, made.ID.String(), mine[0]["id"])
	assert.Contains(t, mine[0], "orgName")

	shown, err := w.calls.Get(context.Background(), w.acme, w.cal, made.ID)
	require.NoError(t, err)
	_, err = w.calls.Press(context.Background(), w.acme, w.cal, made.ID, shown.Revision, shown.Digest,
		connection.PressDeny)
	require.NoError(t, err)
	_, cards = h.cards("cal", w.chatCards())
	require.Len(t, cards, 1)
	assert.Equal(t, "answered", cards[0]["state"])
	_, mine = h.cards("cal", myCards)
	assert.Empty(t, mine)
}

// TestConnectionCallCard_IsPagedAmongTheCards: calls' cards and the
// others of a chat are one list, the latest first.
func TestConnectionCallCard_IsPagedAmongTheCards(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	w.runOfAChatTurn(t)
	h := w.http(t)
	first := w.make(t, "create", `{}`)
	// A card of the turn the bot has in hand.
	execSQL(t, w.pool, `INSERT INTO bot_chat_contexts (org_grn, bot_grn, person_grn) VALUES ($1, $2, $3)`,
		w.acme.String(), w.bot.String(), w.cal.String())
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET claim_id = gen_random_uuid() WHERE org_grn = $1`, w.acme.String())
	cards := chatpg.NewCards(documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)))
	turn, err := cards.Turn(ctx, w.bot)
	require.NoError(t, err)
	between := uuid.NewString()
	require.NoError(t, cards.Ask(ctx, turn, chat.Card{
		Card: card.Card{ID: between, Kind: card.Kind("choose"), Message: "Which?", Revision: "r",
			Choices: []card.Choice{{Const: "0", Title: "A"}}, State: card.StateOpen},
		Org: w.acme, Bot: w.bot.String(), Person: w.cal.String(), Turn: turn.Message,
	}))
	second := w.make(t, "create", `{}`)
	want := []string{second.ID.String(), between, first.ID.String()}
	_, err = w.service.NameAnswerer(ctx, w.acme, w.bot, w.cal)
	require.NoError(t, err)

	for _, path := range []string{w.chatCards() + "&pageSize=", myCards + "?pageSize="} {
		for _, size := range []string{"1", "2", "3"} {
			var got []string
			next := path + size
			for range len(want) + 1 {
				body, page := h.cards("cal", next)
				for _, c := range page {
					got = append(got, c["id"].(string))
				}
				token, _ := body["nextPageToken"].(string)
				if token == "" {
					break
				}
				next = path + size + "&pageToken=" + url.QueryEscape(token)
			}
			assert.Equal(t, want, got, path+size)
		}
	}
}
