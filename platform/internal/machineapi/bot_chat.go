package machineapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/message"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithChatTurns gives the server the chat turns of the bots placed on
// clusters (ADR-0360). A server without them answers those routes
// unavailable.
func (s *Server) WithChatTurns(turns chat.Turns) *Server {
	s.turns = turns
	return s
}

// errNotTheBot refuses a bot's token on another bot's chat.
var errNotTheBot = errorx.New(errorx.KindPermissionDenied, "the token is another bot's")

// PollBotChat hands a bot's process the oldest chat turn a person gave
// the bot that it has not acknowledged, acknowledging the one its
// cursor names (ADR-0360). It authenticates as PollBotMailbox does, and
// the turns are the chat's, never the mailbox's.
func (s *Server) PollBotChat(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.PollBotChatParams) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return
	}
	done, err := s.bots.HoldChatPoll(caller.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	defer done()
	bot, ok := s.chatBot(w, caller.Bot, botGRN)
	if !ok {
		return
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}
	t, err := chat.PollTurn(r.Context(), s.turns, bot, caller.KeyThumbprint, cursor, chat.TurnWait, chat.TurnPollInterval, s.mayStillChat(bot))
	if errorx.IsKind(err, errorx.KindNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	turn := machinegen.BotChatTurn{
		Id: t.ID, Conversation: t.Sender, Sender: t.Sender, Message: t.Message, Body: t.Body, SentAt: t.SentAt,
	}
	if t.Context != "" {
		turn.ContextId, turn.Continued = &t.Context, &t.Continued
	}
	if t.Traceparent != "" {
		turn.Traceparent = &t.Traceparent
	}
	writeJSON(w, http.StatusOK, machinegen.BotChatDelivery{Cursor: t.Cursor, Attempt: t.Attempt, Turn: turn})
}

// mayStillChat asks the policy service, as each turn is handed out,
// whether its sender may still chat with bot (ADR-0303 decision 4,
// asked again at delivery): a person who left the organization or was
// forbidden the bot since they wrote is not given to it.
func (s *Server) mayStillChat(bot grn.GRN) chat.Admit {
	return func(ctx context.Context, t chat.Turn) (bool, error) {
		sender, err := grn.Parse(t.Sender)
		if err != nil {
			return false, nil
		}
		d, err := s.decisions.Evaluate(ctx, policydecision.Question{Subject: sender, Action: org.ActionBotChat, Resource: bot})
		if err != nil {
			return false, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		return d.Allowed, nil
	}
}

// ReplyBotChat posts a bot's answer to a chat turn it was handed into
// the turn's conversation, from the bot to the person and replying to
// their message (ADR-0360). A turn keeps one answer, so a retried reply
// is answered with the first.
func (s *Server) ReplyBotChat(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, turn string) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return
	}
	if err := s.bots.AdmitChatCall(caller.Bot); err != nil {
		writeError(w, err)
		return
	}
	bot, ok := s.chatBot(w, caller.Bot, botGRN)
	if !ok {
		return
	}
	var submitted machinegen.BotChatReplySubmission
	if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil {
		writeError(w, errorx.Wrap(err, "reply", errorx.KindInvalidArgument))
		return
	}
	body, err := chat.Body(submitted.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	reply, created, err := s.turns.ReplyTurn(r.Context(), bot, turn, body)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, machinegen.BotChatReply{Id: reply.ID, SentAt: reply.SentAt})
}

// chatBot answers the bot the path names once it is the caller's own
// and the chat is served, and writes the refusal itself where not.
func (s *Server) chatBot(w http.ResponseWriter, caller grn.GRN, botGRN machinegen.BotGrn) (grn.GRN, bool) {
	bot, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return grn.GRN{}, false
	}
	if bot != caller {
		writeError(w, errNotTheBot)
		return grn.GRN{}, false
	}
	if s.turns == nil || s.decisions == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "no chat is served on this listener"))
		return grn.GRN{}, false
	}
	return bot, true
}
