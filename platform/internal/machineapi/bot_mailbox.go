package machineapi

import (
	"errors"
	"net/http"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PollBotMailbox hands a bot's process the oldest message addressed to
// the bot that it has not acknowledged, acknowledging the one its
// cursor names (ADR-0194). The bot presents its delegated token as
// DPoP, with a proof of the key the token is bound to, for this
// request, spent once (ADR-0374).
func (s *Server) PollBotMailbox(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.PollBotMailboxParams) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return
	}
	// The hold is the caller's, so a request that authenticated no bot
	// takes no slot of one.
	done, err := s.bots.HoldMailboxPoll(caller.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	defer done()
	recipient, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	if recipient != caller.Bot {
		// A delegated token is one bot's: another bot's mailbox is
		// refused before the queue is read (ADR-0374 decision 2).
		writeError(w, errNotTheBot)
		return
	}
	var cursor *message.ClaimID
	if params.Cursor != nil {
		id := message.ClaimID(*params.Cursor)
		cursor = &id
	}
	signer, err := s.keys.Signer(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	claim, signed, err := s.messages.Poll(r.Context(), caller.Bot, recipient, caller.KeyThumbprint, cursor, signer)
	if errorx.IsKind(err, errorx.KindNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, machinegen.BotDelivery{
		Cursor: string(claim.ID), Attempt: claim.Message.Attempts, Message: messageBody(claim.Message),
		Content: signed.Content, Signature: signed.Signature,
	})
}

// AckBotMailbox acknowledges the message a bot's cursor names and
// claims nothing, so a bot that is stopping is not handed its last
// message again (ADR-0205). It authenticates as PollBotMailbox does,
// and the queue refuses a caller that is not the recipient.
func (s *Server) AckBotMailbox(w http.ResponseWriter, r *http.Request, botGRN machinegen.BotGrn, params machinegen.AckBotMailboxParams) {
	caller, ok := s.botCaller(w, r, message.ActionSend)
	if !ok {
		return
	}
	if err := s.bots.AdmitMailboxAck(caller.Bot); err != nil {
		writeError(w, err)
		return
	}
	recipient, err := grn.Parse(botGRN)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	if recipient != caller.Bot {
		// A delegated token is one bot's: another bot's mailbox is
		// refused before the queue is read (ADR-0374 decision 2).
		writeError(w, errNotTheBot)
		return
	}
	if err := s.messages.Complete(r.Context(), caller.Bot, recipient, message.ClaimID(params.Cursor), nil); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// botCaller answers what a request's delegated token was accepted as:
// the bot it stands for and the owner it acts for (ADR-0374), presented
// as DPoP with a proof of the key it is bound to. It writes the refusal
// itself, with the challenge RFC 9449 §7.1 names, where it does not.
func (s *Server) botCaller(w http.ResponseWriter, r *http.Request, action string) (identity.Accepted, bool) {
	token, err := dpop.Presented(r.Header.Get("Authorization"))
	if err == nil && len(r.Header.Values("Authorization")) > 1 {
		err = dpop.ErrSchemeRefused
	}
	if err != nil {
		refuseBotToken(w, err)
		return identity.Accepted{}, false
	}
	if s.bots == nil || s.origin == "" {
		writeError(w, errorx.New(errorx.KindUnavailable, "no bot token is accepted on this listener"))
		return identity.Accepted{}, false
	}
	return s.acceptDelegated(w, r, token, action)
}

// refuseBotToken answers a refused bot token or proof 401 with its
// challenge, and any other failure, a store that could not be read
// among them, as its kind maps.
func refuseBotToken(w http.ResponseWriter, err error) {
	if errors.Is(err, identity.ErrInsufficientScope) {
		w.Header().Set("WWW-Authenticate", dpop.TokenType+` error="insufficient_scope"`)
		writeError(w, err)
		return
	}
	challenge := dpop.Challenge(err)
	if challenge == "" && errorx.IsKind(err, errorx.KindUnauthenticated) {
		challenge = dpop.Challenge(dpop.ErrSchemeRefused)
	}
	if challenge == "" {
		writeError(w, err)
		return
	}
	w.Header().Set("WWW-Authenticate", challenge)
	writeErrorStatus(w, http.StatusUnauthorized, err)
}
