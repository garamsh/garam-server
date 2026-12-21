package machineapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/grn"
)

// chatTurns is a bot's chat turns: the turn ready, the calls made of
// them as "<method> <bot> <argument>", and the answers kept by turn.
type chatTurns struct {
	mu      sync.Mutex
	ready   *chat.Turn
	calls   []string
	replies map[string]string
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

func (c *chatTurns) ReleaseTurns(_ context.Context, b grn.GRN, holder string) error {
	c.record("release " + b.String() + " " + holder)
	return nil
}

func (c *chatTurns) ClaimTurn(_ context.Context, b grn.GRN, holder string) (chat.Turn, error) {
	c.record("claim " + b.String() + " " + holder)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready == nil {
		return chat.Turn{}, chat.ErrNoTurn
	}
	return *c.ready, nil
}

func (c *chatTurns) ReplyTurn(_ context.Context, b grn.GRN, turn, body string) (chat.Reply, bool, error) {
	c.record("reply " + b.String() + " " + turn)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready == nil || c.ready.ID != turn {
		return chat.Reply{}, false, chat.ErrNoTurn
	}
	_, before := c.replies[turn]
	if !before {
		c.replies[turn] = body
	}
	return chat.Reply{ID: "reply-of-" + turn, SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)}, !before, nil
}

// chatServed is the bot's chat served with botValue live for one bot,
// bound to key.
type chatServed struct {
	base   string
	client *http.Client
	bots   *connectionClusters
	turns  *chatTurns
	key    *dpoptest.Key
}

func serveChat(t *testing.T, g grn.GRN) chatServed {
	t.Helper()
	key := dpoptest.NewKey(t)
	bots := &connectionClusters{held: map[string]bot.HeldBotToken{
		botValue: {Bot: g, Place: connectedGRN, KeyThumbprint: key.Thumbprint(t), ExpiresAt: time.Now().Add(time.Hour)},
	}}
	turns := &chatTurns{replies: map[string]string{}}
	proofs := dpop.NewVerifier(dpoptest.NewStore(nil), nil)
	base, client := serveTLS(t, machineapi.NewServer(&botService{}, nil, &messageService{}, unwatched(t),
		nil, nil, nil, nil, nil, stubKeyring{}).
		WithInstances(nil, bots, proofs, operator.TokenEndpoint{}, mailboxOrigin).
		WithChatTurns(turns), connectedGRN)
	return chatServed{base: base, client: client, bots: bots, turns: turns, key: key}
}

// chatOf is the path of g's chat, and route below it.
func chatOf(g grn.GRN, route string) string {
	return "/bots/" + url.PathEscape(g.String()) + "/chat" + route
}

// call posts body to path with query, with the bot's token and a proof
// for path, and answers the status and the body.
func (c chatServed) call(t *testing.T, path, query, body string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(http.MethodPost, c.base+path+query, reader)
	require.NoError(t, err)
	req.Header.Set("Authorization", "DPoP "+botValue)
	req.Header.Set(dpop.Header, c.key.Proof(t, http.MethodPost, mailboxOrigin+path, "", botValue))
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
	c := serveChat(t, g)
	c.turns.ready = &chat.Turn{
		ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Sender: "grn:acme/iam/user/ada", Message: "message-1",
		Body: "ping", SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}

	status, _ := c.call(t, chatOf(other, ""), "", "")
	assert.Equal(t, http.StatusForbidden, status, "a token of another bot")
	assert.Empty(t, c.turns.calls, "a refused poll reached the turns")

	status, body := c.call(t, chatOf(g, ""), "?cursor=cursor-0", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	assert.Equal(t, machinegen.BotChatDelivery{Cursor: "cursor-1", Attempt: 1, Turn: machinegen.BotChatTurn{
		Id: "turn-1", Conversation: "grn:acme/iam/user/ada", Sender: "grn:acme/iam/user/ada", Message: "message-1",
		Body: "ping", SentAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}}, delivery)
	holder := c.key.Thumbprint(t)
	assert.Equal(t, []string{
		"complete " + g.String() + " cursor-0", "release " + g.String() + " " + holder, "claim " + g.String() + " " + holder,
	}, c.turns.calls)
}

// TestPollBotChat_AnswersAPollPastTheBotsBound429 holds that a poll the
// bot domain does not hold is answered 429 and asks the turns nothing.
func TestPollBotChat_AnswersAPollPastTheBotsBound429(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	c := serveChat(t, g)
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
	c := serveChat(t, g)
	c.turns.ready = &chat.Turn{ID: "turn-1", Cursor: "cursor-1", Attempt: 1}

	status, body := c.call(t, chatOf(g, "/turns/turn-1/reply"), "", `{"body":"pong"}`)
	require.Equal(t, http.StatusCreated, status, string(body))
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
