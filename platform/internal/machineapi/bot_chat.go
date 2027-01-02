package machineapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	agentv1alpha1 "github.com/garamsh/garam/bot/api/agent/v1alpha1"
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

// WithChatCards tells a bot's turn about the cards of its chat.
func (s *Server) WithChatCards(cards chat.Cards) *Server {
	s.cards = cards
	return s
}

// WithSuggestions gives the server what tells the processes that
// answer reads of a suggestion (ADR-0423). A server without it drops
// them.
func (s *Server) WithSuggestions(announcer chat.Announcer) *Server {
	s.suggestions = announcer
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
	t, err := chat.PollTurn(r.Context(), s.turns, bot, caller.KeyThumbprint, cursor, chat.TurnWait, chat.TurnPollInterval,
		s.mayStillChat(bot), s.givenTo(bot, caller.KeyThumbprint, params.Takes)...)
	if errorx.IsKind(err, errorx.KindNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	turn := machinegen.BotChatTurn{Id: t.ID, Body: t.Body, SentAt: t.SentAt}
	if t.Kind != "" {
		kind := machinegen.BotChatTurnKind(t.Kind)
		turn.Kind, turn.Outside = &kind, &t.Outside
	}
	if t.On != "" {
		turn.On = &t.On
	}
	if t.Sender != "" {
		turn.Conversation, turn.Sender, turn.Message = &t.Sender, &t.Sender, &t.Message
	}
	if run, err := uuid.Parse(t.Run); err == nil {
		turn.Run = &run
	}
	if q := t.Quoted; q != nil {
		turn.Quoted = &machinegen.BotChatQuote{Sender: q.Sender, Body: q.Body}
	}
	if t.Context != "" {
		turn.ContextId, turn.Continued = &t.Context, &t.Continued
	}
	if t.Suggest {
		turn.Suggest = &t.Suggest
	}
	if t.Traceparent != "" {
		turn.Traceparent = &t.Traceparent
	}
	if t.Kind == "" {
		turn.Body = s.withCardNote(r.Context(), grn.Org(bot.Organization), t)
	}
	writeJSON(w, http.StatusOK, machinegen.BotChatDelivery{
		// The cursor is the hand-out's claim, which the report, the held
		// request and the reply name apart from acknowledging.
		Cursor: t.Cursor, ClaimId: &t.Cursor, Attempt: t.Attempt, Turn: turn,
	})
}

// withCardNote is t's body with garam's line about a card: what was
// pressed on the one the message answers, or that one still waits
// (ADR-0432). A bot of any version reads it. A card that cannot be read
// holds no turn back.
func (s *Server) withCardNote(ctx context.Context, orgGRN grn.GRN, t chat.Turn) string {
	if s.cards == nil {
		return t.Body
	}
	note, err := s.cards.Note(ctx, orgGRN, t.Message)
	if err != nil {
		slog.WarnContext(ctx, "read the card of a chat turn", "turn", t.ID, "error", err)
		return t.Body
	}
	if note == "" {
		return t.Body
	}
	return t.Body + "\n\n[garam] " + note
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
	bot, ok := s.chatCaller(w, r, botGRN)
	if !ok {
		return
	}
	var submitted machinegen.BotChatReplySubmission
	if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil {
		writeError(w, errorx.Wrap(err, "reply", errorx.KindInvalidArgument))
		return
	}
	claim := ""
	if submitted.ClaimId != nil {
		if *submitted.ClaimId == "" {
			writeError(w, errorx.New(errorx.KindInvalidArgument, "claim_id is empty"))
			return
		}
		claim = *submitted.ClaimId
	}
	// A turn nobody typed is answered with no words, which a person's
	// turn may not be.
	if s.given != nil {
		failed := submitted.Failure != nil && submitted.Failure.Alone
		switch err := s.given.Answered(r.Context(), bot, turn, claim, submitted.Body, failed); {
		case err == nil:
			writeJSON(w, http.StatusCreated, machinegen.BotChatReply{Id: turn, SentAt: time.Now().UTC()})
			return
		case !errorx.IsKind(err, errorx.KindNotFound):
			writeError(w, err)
			return
		}
	}
	body, err := chat.Body(submitted.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	answer := chat.Answer{Body: body}
	if f := submitted.Failure; f != nil {
		answer.Failure = chat.FailureOf(f.Reason, f.Alone)
	}
	reply, created, err := s.turns.ReplyTurn(r.Context(), bot, turn, claim, answer)
	if err != nil {
		writeError(w, err)
		return
	}
	s.suggest(r.Context(), reply, submitted.Suggestion)
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, machinegen.BotChatReply{Id: reply.ID, SentAt: reply.SentAt})
}

// suggest passes on what came with a kept answer, where its person is
// to see one. An answer stands without it, so nothing here refuses the
// reply, and no error carries the words.
func (s *Server) suggest(ctx context.Context, reply chat.Reply, text *string) {
	if s.suggestions == nil || reply.Suggests == nil || text == nil || !agentv1alpha1.ShowableSuggestion(*text) {
		return
	}
	err := s.suggestions.Announce(ctx, chat.Suggestion{Dialogue: *reply.Suggests, After: reply.ID, Text: *text})
	if err != nil {
		slog.WarnContext(ctx, "a chat suggestion was not passed on", slog.String("error", err.Error()))
	}
}

// ReadBotChatEarlier answers what was said before the turn in the bot's
// hand (ADR-0526 decision 9).
func (s *Server) ReadBotChatEarlier(
	w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, turn string, params machinegen.ReadBotChatEarlierParams,
) {
	bot, ok := s.chatCaller(w, r, botGRN)
	if !ok {
		return
	}
	history, ok := s.turns.(chat.History)
	if !ok {
		writeError(w, errorx.New(errorx.KindUnavailable, "no chat is kept on this listener"))
		return
	}
	earlier, err := history.Earlier(r.Context(), bot, turn, params.ClaimId)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.BotChatEarlier{Text: earlier.Text, Truncated: earlier.Truncated})
}

// ListBotChatForgets answers the conversations of the bot that were
// deleted and its process has not forgotten (ADR-0413).
func (s *Server) ListBotChatForgets(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.ListBotChatForgetsParams) {
	bot, ok := s.chatCaller(w, r, botGRN)
	if !ok {
		return
	}
	p, err := listfilter.ParsePage(nil, params.PageToken, chat.ForgetPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	names, next, err := s.turns.Forgets(r.Context(), bot, p)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.BotChatForgetList{Conversations: names, NextPageToken: next})
}

// conversationName is the form of a conversation's name in the
// contract.
var conversationName = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// AckBotChatForget takes a deleted conversation off the bot's list once
// its workspace holds nothing of it (ADR-0413).
func (s *Server) AckBotChatForget(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, conversation string) {
	bot, ok := s.chatCaller(w, r, botGRN)
	if !ok {
		return
	}
	if !conversationName.MatchString(conversation) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "not a conversation's name"))
		return
	}
	if err := s.turns.Forgot(r.Context(), bot, conversation); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// chatCaller admits a bot's chat call that holds no poll, and answers
// the bot, or writes the refusal itself.
func (s *Server) chatCaller(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn) (grn.GRN, bool) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return grn.GRN{}, false
	}
	if err := s.bots.AdmitChatCall(caller.Bot); err != nil {
		writeError(w, err)
		return grn.GRN{}, false
	}
	return s.chatBot(w, caller.Bot, botGRN)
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
