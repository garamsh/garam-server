package machineapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam/lib/grn"
)

// placedTurns are the turns of given work of a bot whose place names its
// runs, which has none.
type placedTurns struct{ givenwork.Turns }

func (placedTurns) Placed(context.Context, grn.GRN) (bool, error)       { return true, nil }
func (placedTurns) EndLeft(context.Context, grn.GRN, botrun.Kind) error { return nil }
func (placedTurns) Claim(context.Context, grn.GRN, botrun.Kind, string, time.Duration, time.Duration, botrun.Limits) (botrun.Handed, error) {
	return botrun.Handed{}, botrun.ErrNotFound
}

type activeWork struct{ givenwork.Work }

func (activeWork) Active(context.Context, grn.GRN, []string) (bool, error) { return true, nil }
func (activeWork) Held(context.Context, grn.GRN, grn.GRN) (bool, error)    { return false, nil }
func (activeWork) Waiting(context.Context, grn.GRN, grn.GRN) ([]botrun.Candidate, error) {
	return nil, nil
}

// oneAutomation is a turn of an automation and one of a wait, where it
// has any.
type oneAutomation struct{ turn, wait chat.Turn }

func (a oneAutomation) ClaimAutomation(context.Context, grn.GRN, string, time.Duration, botrun.Limits) (chat.Turn, error) {
	return a.turn, nil
}

func (a oneAutomation) ClaimWait(context.Context, grn.GRN, string, time.Duration, botrun.Limits) (chat.Waited, error) {
	if a.wait.ID == "" {
		return chat.Waited{}, chat.ErrNoTurn
	}
	return chat.Waited{Turn: a.wait, Askers: []string{"grn:acme/iam/user/ada"}}, nil
}

func TestPollBotChat_AnAutomationsTurnGoesToAProcessThatTakesIt(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	run := uuid.New()
	turn := chat.Turn{
		ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Kind: chat.KindAutomationTurn,
		Sender: ada.String(), Message: "message-1", Body: "Read the news", Outside: true, Run: run.String(),
		SentAt: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC),
	}
	served := serveChat(t, g, allowing([2]grn.GRN{ada, g}), func(s *machineapi.Server) {
		s.WithGivenWork(givenwork.New(placedTurns{}, activeWork{}, botrun.Limits{}).WithAutomations(oneAutomation{turn: turn}, nil))
	})
	served.turns.ready = []chat.Turn{{ID: "typed", Cursor: "cursor-0", Attempt: 1, Sender: ada.String(), Body: "ping"}}
	status, body := served.call(t, chatOf(g, ""), "?takes=given", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	assert.Equal(t, "typed", delivery.Turn.Id)
	assert.Nil(t, delivery.Turn.Kind)

	status, body = served.call(t, chatOf(g, ""), "?takes=given&takes=automation", "")
	require.Equal(t, http.StatusOK, status, string(body))
	delivery = machinegen.BotChatDelivery{}
	require.NoError(t, json.Unmarshal(body, &delivery))
	kind, outside, from, message := machinegen.BotChatTurnAutomation, true, ada.String(), "message-1"
	assert.Equal(t, machinegen.BotChatTurn{
		Id: "turn-1", Kind: &kind, Outside: &outside, Run: &run,
		Conversation: &from, Sender: &from, Message: &message, Body: "Read the news", SentAt: turn.SentAt,
	}, delivery.Turn)
}

func TestPollBotChat_AWaitsTurnGoesToAProcessThatTakesIt(t *testing.T) {
	g := bot.BotGRN("acme", "decl-a")
	ada := grn.New("acme", "user", "ada")
	run := uuid.New()
	// One made in given work is of no chat.
	turn := chat.Turn{
		ID: "turn-1", Cursor: "cursor-1", Attempt: 1, Kind: chat.KindWait, Run: run.String(),
		Context: "task-1", Continued: true, Body: "[garam] The time has come.", SentAt: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC),
	}
	served := serveChat(t, g, allowing([2]grn.GRN{ada, g}), func(s *machineapi.Server) {
		s.WithGivenWork(givenwork.New(placedTurns{}, activeWork{}, botrun.Limits{}).WithAutomations(oneAutomation{wait: turn}, nil))
	})
	status, body := served.call(t, chatOf(g, ""), "?takes=given", "")
	require.Equal(t, http.StatusNoContent, status, string(body))
	status, body = served.call(t, chatOf(g, ""), "?takes=given&takes=wait", "")
	require.Equal(t, http.StatusOK, status, string(body))
	var delivery machinegen.BotChatDelivery
	require.NoError(t, json.Unmarshal(body, &delivery))
	kind, outside, conversation, continued := machinegen.BotChatTurnWait, false, "task-1", true
	assert.Equal(t, machinegen.BotChatTurn{
		Id: "turn-1", Kind: &kind, Outside: &outside, Run: &run, ContextId: &conversation, Continued: &continued,
		Body: "[garam] The time has come.", SentAt: turn.SentAt,
	}, delivery.Turn)
}
