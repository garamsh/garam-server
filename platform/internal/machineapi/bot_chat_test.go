package machineapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// chatTurns is a bot's chat turns: the turns ready, oldest first, those
// handed out, the calls made of them as "<method> <bot> <argument>",
// and the answers kept by turn.
type chatTurns struct {
	mu      sync.Mutex
	ready   []chat.Turn
	handed  map[string]bool
	claimed map[string]chat.Turn
	calls   []string
	replies map[string]string
	// failures is what each answered turn failed for, where the bot said.
	failures map[string]chat.Failure
	// forgets are the names yet to be forgotten, and next the token a
	// page of them answers.
	forgets []string
	next    *string
	// suggests is the conversation a kept answer's suggestion is shown
	// in, nil where the person turned them off.
	suggests *chat.Dialogue
}

// toldSuggestions is what the server told the other processes.
type toldSuggestions struct {
	mu   sync.Mutex
	said []chat.Suggestion
}

func (a *toldSuggestions) Announce(_ context.Context, s chat.Suggestion) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.said = append(a.said, s)
	return nil
}

func (c *chatTurns) Arrivals(grn.GRN) (<-chan struct{}, func()) { return nil, func() {} }

func (c *chatTurns) Forgets(_ context.Context, b grn.GRN, _ listfilter.Page) ([]string, *string, error) {
	c.record("forgets " + b.String())
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.forgets, c.next, nil
}

func (c *chatTurns) Forgot(_ context.Context, b grn.GRN, conversation string) error {
	c.record("forgot " + b.String() + " " + conversation)
	return nil
}

func (c *chatTurns) record(call string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
}

func (c *chatTurns) CompleteTurn(_ context.Context, b grn.GRN, cursor string) error {
	c.record("complete " + b.String() + " " + cursor)
	return nil
}

func (c *chatTurns) EndSpentTurns(_ context.Context, b grn.GRN) error {
	c.record("end-spent " + b.String())
	return nil
}

func (c *chatTurns) RefuseTurn(_ context.Context, b grn.GRN, turn string) error {
	c.record("refuse " + b.String() + " " + turn)
	return nil
}

func (c *chatTurns) ReleaseTurns(_ context.Context, b grn.GRN, holder string) error {
	c.record("release " + b.String() + " " + holder)
	return nil
}

func (c *chatTurns) ClaimTurn(_ context.Context, b grn.GRN, holder string) (chat.Turn, error) {
	c.record("claim " + b.String() + " " + holder)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.ready) == 0 {
		return chat.Turn{}, chat.ErrNoTurn
	}
	t := c.ready[0]
	c.ready = c.ready[1:]
	c.handed[t.ID] = true
	c.claimed[t.Cursor] = t
	return t, nil
}

func (c *chatTurns) UnclaimTurn(_ context.Context, b grn.GRN, cursor string) error {
	c.record("unclaim " + b.String() + " " + cursor)
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.claimed[cursor]; ok {
		delete(c.claimed, cursor)
		delete(c.handed, t.ID)
		c.ready = append([]chat.Turn{t}, c.ready...)
	}
	return nil
}

func (c *chatTurns) ReplyTurn(_ context.Context, b grn.GRN, turn, _ string, answer chat.Answer) (chat.Reply, bool, error) {
	c.record("reply " + b.String() + " " + turn)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.handed[turn] {
		return chat.Reply{}, false, chat.ErrNoTurn
	}
	_, before := c.replies[turn]
	if !before {
		c.replies[turn] = answer.Body
		if answer.Failure != nil {
			c.failures[turn] = *answer.Failure
		}
	}
	reply := chat.Reply{ID: "reply-of-" + turn, SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)}
	if !before {
		reply.Suggests = c.suggests
	}
	return reply, !before, nil
}

// chatServed is the bot's chat served with botValue live for one bot,
// bound to key.
type chatServed struct {
	base   string
	client *http.Client
	bots   *connectionClusters
	turns  *chatTurns
	told   *toldSuggestions
	key    *dpoptest.Key
}

func serveChat(t *testing.T, g grn.GRN, decisions *decider, with ...func(*machineapi.Server)) chatServed {
	t.Helper()
	key := dpoptest.NewKey(t)
	bots := &connectionClusters{held: map[string]bot.HeldBotToken{
		botValue: {Bot: g, Place: connectedGRN, KeyThumbprint: key.Thumbprint(t), ExpiresAt: time.Now().Add(time.Hour)},
	}}
	turns := &chatTurns{handed: map[string]bool{}, claimed: map[string]chat.Turn{}, replies: map[string]string{}, failures: map[string]chat.Failure{}}
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	told := &toldSuggestions{}
	server := machineapi.NewServer(&botService{}, nil, &messageService{}, unwatched(t),
		nil, nil, nil, nil, nil, stubKeyring{}).
		WithInstances(nil, bots, proofs, operator.TokenEndpoint{}, mailboxOrigin).
		WithChatTurns(turns).WithSuggestions(told).WithSendPolicy(decisions, nil, nil)
	for _, w := range with {
		w(server)
	}
	base, client := serveTLS(t, server, connectedGRN)
	return chatServed{base: base, client: client, bots: bots, turns: turns, told: told, key: key}
}

// chatOf is the path of g's chat, and route below it.
func chatOf(g grn.GRN, route string) string {
	return "/bots/" + url.PathEscape(g.String()) + "/chat" + route
}

// call posts body to path with query, with the bot's token and a proof
// for path, and answers the status and the body.
func (c chatServed) call(t *testing.T, path, query, body string) (int, []byte) {
	t.Helper()
	return c.send(t, http.MethodPost, path, query, body)
}

// send is call with a method of its own.
func (c chatServed) send(t *testing.T, method, path, query, body string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path+query, reader)
	require.NoError(t, err)
	req.Header.Set("Authorization", "DPoP "+botValue)
	req.Header.Set(dpop.Header, c.key.Proof(t, method, mailboxOrigin+path, "", botValue))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, got
}

// TestPollBotChat_HandsTheTokensBotItsTurnAfterAcknowledgingTheCursor
// holds ADR-0360's poll: the cursor's turn is acknowledged, what the
// token's key holds is handed on, and the turn claimed under that key
// is answered with who gave it and what they wrote. A poll of another
// bot's chat is refused and asks the turns nothing.
func TestPollBotChat_HandsTheTokensBotItsTurnAfterAcknowledgingTheCursor(t *testing.T) {
	g, other := bot.BotGRN("acme", "decl-a"), bot.BotGRN("acme", "decl-b")
	ada := grn.New("acme", "user", "ada")
	c := serveChat(t, g, allowing([2]grn.GRN{ada, g}))
	c.turns.ready = []chat.Turn{{
		ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Sender: ada.String(), Message: "message-1",
		Body: "ping", SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		Context: "context-of-ada-and-a", Continued: true, Run: "0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a10",
	}}

	status, _ := c.call(t, chatOf(other, ""), "", "")
	assert.Equal(t, http.StatusForbidden, status, "a token of another bot")
	assert.Empty(t, c.turns.calls, "a refused poll reached the turns")

	status, body := c.call(t, chatOf(g, ""), "?cursor=cursor-0", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	named, continued, message := "context-of-ada-and-a", true, "message-1"
	from, run := "grn:acme/iam/user/ada", uuid.MustParse("0192d1f0-7c3e-7a51-9d6c-1b1c2b0f7a10")
	claim := "cursor-1"
	assert.Equal(t, machinegen.BotChatDelivery{Cursor: "cursor-1", ClaimId: &claim, Attempt: 1, Turn: machinegen.BotChatTurn{
		Id: "turn-1", Conversation: &from, Sender: &from, Message: &message, Run: &run,
		Body: "ping", SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		ContextId: &named, Continued: &continued,
	}}, delivery)
	holder := c.key.Thumbprint(t)
	assert.Equal(t, []string{
		"complete " + g.String() + " cursor-0", "end-spent " + g.String(), "release " + g.String() + " " + holder,
		"claim " + g.String() + " " + holder,
	}, c.turns.calls)
}

// TestPollBotChat_RefusesATurnWhoseSenderMayNoLongerChatWithTheBot
// holds the recheck at delivery: a turn whose sender `iam:bot.chat` no
// longer allows on the bot is refused rather than handed out, and the
// poll goes on to the next turn, which the bot is given.
func TestPollBotChat_RefusesATurnWhoseSenderMayNoLongerChatWithTheBot(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada, left := grn.New("acme", "user", "ada"), grn.New("acme", "user", "left")
	decisions := allowing([2]grn.GRN{ada, g})
	c := serveChat(t, g, decisions)
	c.turns.ready = []chat.Turn{
		{ID: "turn-left", Cursor: "cursor-1", Attempt: 1, Sender: left.String(), Body: "do it"},
		{ID: "turn-ada", Cursor: "cursor-2", Attempt: 1, Sender: ada.String(), Body: "ping"},
	}

	status, body := c.call(t, chatOf(g, ""), "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	assert.Equal(t, "turn-ada", delivery.Turn.Id, "the turn of a sender still allowed is the one handed out")
	assert.Contains(t, c.turns.calls, "refuse "+g.String()+" turn-left")
	require.Len(t, decisions.asked, 2)
	assert.Equal(t, org.ActionBotChat, decisions.asked[0].Action)
	assert.Equal(t, g, decisions.asked[0].Resource)
}

// TestPollBotChat_GivesBackATurnWhoseSenderCouldNotBeCheckedWithItsAttempt
// holds that a policy decision that fails is no failure of the turn's:
// the poll fails, the turn is neither refused nor kept claimed, and the
// next poll, its decision had, hands the same turn out.
func TestPollBotChat_GivesBackATurnWhoseSenderCouldNotBeCheckedWithItsAttempt(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	decisions := allowing([2]grn.GRN{ada, g})
	decisions.err = errors.New("policy service unreachable")
	c := serveChat(t, g, decisions)
	c.turns.ready = []chat.Turn{{ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Sender: ada.String(), Body: "ping"}}

	status, _ := c.call(t, chatOf(g, ""), "", "")
	assert.GreaterOrEqual(t, status, http.StatusInternalServerError, "a poll whose decision failed")
	assert.Contains(t, c.turns.calls, "unclaim "+g.String()+" cursor-1")
	assert.NotContains(t, c.turns.calls, "refuse "+g.String()+" turn-1")

	decisions.err = nil
	status, body := c.call(t, chatOf(g, ""), "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	assert.Equal(t, "turn-1", delivery.Turn.Id, "the turn given back is handed out once its sender is decided")
}

// TestPollBotChat_AnswersAPollPastTheBotsBound429 holds that a poll the
// bot domain does not hold is answered 429 and asks the turns nothing.
func TestPollBotChat_AnswersAPollPastTheBotsBound429(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	c := serveChat(t, g, allowing())
	c.bots.holdErr = &operator.Exceeded{RetryAfter: 30 * time.Second}

	status, _ := c.call(t, chatOf(g, ""), "", "")
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Empty(t, c.turns.calls)
}

// TestReplyBotChat_KeepsOneAnswerPerTurnAndRefusesAnyOther holds
// ADR-0360's reply: the first answer is posted 201, a second is
// answered with the first 200, a body the chat would not keep is 400
// and a turn the bot was not handed 404.
func TestReplyBotChat_KeepsOneAnswerPerTurnAndRefusesAnyOther(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	c := serveChat(t, g, allowing([2]grn.GRN{ada, g}))
	c.turns.ready = []chat.Turn{{ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Sender: ada.String()}}
	status, _ := c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":"pong"}`)
	assert.Equal(t, http.StatusNotFound, status, "a turn not yet handed out")
	status, _ = c.call(t, chatOf(g, ""), "", "")
	require.Equal(t, http.StatusOK, status)

	status, body := c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":"pong"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
	other := bot.BotGRN("acme", "decl-b")
	status, _ = c.call(t, chatOf(other, "/turns/turn-1/reply"), "", `{"body":"pong"}`)
	assert.Equal(t, http.StatusForbidden, status, "another bot's chat")
	var reply machinegen.BotChatReply
	require.NoError(t, json.Unmarshal(body, &reply))
	assert.Equal(t, "reply-of-turn-1", reply.Id)

	status, _ = c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":"pong again"}`)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, map[string]string{"turn-1": "pong"}, c.turns.replies, "a turn keeps its first answer")

	status, _ = c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":"  "}`)
	assert.Equal(t, http.StatusBadRequest, status, "an empty answer")
	status, _ = c.call(t, chatOf(g, "/turns/turn-9/reply"), "", `{"body":"pong"}`)
	assert.Equal(t, http.StatusNotFound, status, "a turn the bot was not handed")
}

// givenTurns answers turn-given as the one turn of given work.
type givenTurns struct{ givenwork.Turns }

func (givenTurns) CompleteTurn(_ context.Context, _ grn.GRN, turn, _ string) error {
	if turn == "turn-given" {
		return nil
	}
	return botrun.ErrNotFound
}

// A turn nobody typed is answered with no words, which a person's turn
// may not be.
func TestReplyBotChat_TakesNoWordsForATurnNobodyTyped(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	c := serveChat(t, g, allowing([2]grn.GRN{ada, g}), func(s *machineapi.Server) {
		s.WithGivenWork(givenwork.New(givenTurns{}, nil, botrun.Limits{}))
	})

	status, body := c.call(t, chatOf(g, "/turns/turn-given/reply"), "", `{"body":""}`)
	assert.Equal(t, http.StatusCreated, status, string(body))
	status, _ = c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":""}`)
	assert.Equal(t, http.StatusBadRequest, status)
}

func TestReplyBotChat_PassesOnAShowableSuggestionOfAnAnswerWhosePersonSeesThem(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	c := serveChat(t, g, allowing([2]grn.GRN{ada, g}))
	mine := chat.Dialogue{Org: "acme", Person: ada.String(), Bot: g.String()}
	turn := func(id string, suggests *chat.Dialogue, body string) {
		c.turns.suggests = suggests
		c.turns.ready = []chat.Turn{{ID: id, Cursor: "cursor-" + id, Attempt: 1, Sender: ada.String(), Suggest: suggests != nil}}
		status, delivery := c.call(t, chatOf(g, ""), "", "")
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, suggests != nil, strings.Contains(string(delivery), `"suggest":true`), "what the turn asks")
		status, answer := c.call(t, chatOf(g, "/turns/"+id+"/reply"), "", body)
		require.Equal(t, http.StatusCreated, status, string(answer))
	}

	turn("turn-1", &mine, `{"body":"pong","suggestion":"and the logs?"}`)
	turn("turn-2", nil, `{"body":"pong","suggestion":"off for this person"}`)
	turn("turn-3", &mine, `{"body":"pong","suggestion":"two\nlines"}`)

	assert.Equal(t, []chat.Suggestion{{Dialogue: mine, After: "reply-of-turn-1", Text: "and the logs?"}}, c.told.said)
}

func TestReplyBotChat_KeepsWhatTheTaskFailedForAndRefusesNoAnswerForIt(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	c := serveChat(t, g, allowing([2]grn.GRN{ada, g}))
	for id, body := range map[string]string{
		"turn-1": `{"body":"I could not do this.","failure":{"reason":"balanceEmpty","alone":true}}`,
		"turn-2": `{"body":"I looked.","failure":{"reason":"laterReason","alone":false}}`,
		"turn-3": `{"body":"I looked.","failure":{"reason":"Credit balance is too low","alone":true}}`,
		"turn-4": `{"body":"done"}`,
	} {
		c.turns.ready = []chat.Turn{{ID: id, Cursor: "cursor-" + id, Attempt: 1, Sender: ada.String()}}
		status, _ := c.call(t, chatOf(g, ""), "", "")
		require.Equal(t, http.StatusOK, status)
		status, answer := c.call(t, chatOf(g, "/turns/"+id+"/reply"), "", body)
		require.Equal(t, http.StatusCreated, status, string(answer))
	}

	assert.Equal(t, map[string]chat.Failure{
		"turn-1": {Reason: "balanceEmpty", Alone: true},
		"turn-2": {Reason: "laterReason"},
	}, c.turns.failures, "a reason that is no name is kept nowhere")
	assert.Len(t, c.turns.replies, 4)
}

// TestBotChatForgets_NamesTheTokensBotsOwnAndTakesAnAcknowledgedOneOff
// holds the two routes of ADR-0413.
func TestBotChatForgets_NamesTheTokensBotsOwnAndTakesAnAcknowledgedOneOff(t *testing.T) {
	g := botGRN("acme", "0a1b2c3d4e5f6071")
	served := serveChat(t, g, &decider{})
	next := "page-2"
	served.turns.forgets = []string{"00000000-0000-0000-0000-000000000001"}
	served.turns.next = &next

	status, body := served.send(t, http.MethodGet, chatOf(g, "/forgets"), "", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var list machinegen.BotChatForgetList
	require.NoError(t, json.Unmarshal(body, &list))
	assert.Equal(t, machinegen.BotChatForgetList{Conversations: served.turns.forgets, NextPageToken: &next}, list)

	status, body = served.send(t, http.MethodDelete, chatOf(g, "/forgets/00000000-0000-0000-0000-000000000001"), "", "")
	assert.Equal(t, http.StatusNoContent, status, string(body))
	status, _ = served.send(t, http.MethodDelete, chatOf(g, "/forgets/short"), "", "")
	assert.Equal(t, http.StatusBadRequest, status)
	other := botGRN("acme", "0a1b2c3d4e5f6072")
	status, _ = served.send(t, http.MethodGet, chatOf(other, "/forgets"), "", "")
	assert.Equal(t, http.StatusForbidden, status, "another bot's")

	assert.Equal(t, []string{
		"forgets " + g.String(),
		"forgot " + g.String() + " 00000000-0000-0000-0000-000000000001",
	}, served.turns.calls)
}
