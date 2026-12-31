package machineapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PollBotMailbox hands a bot's process the oldest message addressed to
// the bot that it has not acknowledged, acknowledging the one its
// cursor names (ADR-0194). It is the first route that accepts a bot's
// token, so it holds ADR-0191 decision 6: the token arrives as DPoP,
// and the proof is by the key the token is bound to, for this request,
// spent once. The token is resolved before the proof is checked, so a
// request presenting no live token writes no jti.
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
	if caller.Delegated != nil && recipient != caller.Bot {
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
	if caller.Delegated != nil && recipient != caller.Bot {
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

// botCaller answers the bot token a request presents as DPoP once
// its proof verified, and writes the refusal itself, with the
// challenge RFC 9449 §7.1 names, where it does not. The token is a
// bot's delegated one (ADR-0374) unless it is a connector's opaque
// one, which the old credential keeps until it is deleted.
//
// It is for the routes of a bot's process, which has a token before it
// has a run, so one that names no run is taken from any place (ADR-0475
// decision 3).
func (s *Server) botCaller(w http.ResponseWriter, r *http.Request, action string) (heldCaller, bool) {
	return s.callerBy(w, r, action, (*identity.Issuer).AcceptBotProcess)
}

// accepting is one of the ways the issuer accepts a bot's token.
type accepting func(i *identity.Issuer, ctx context.Context, r *http.Request, served, token string) (identity.Accepted, error)

func (s *Server) callerBy(w http.ResponseWriter, r *http.Request, action string, accept accepting) (heldCaller, bool) {
	token, err := dpop.Presented(r.Header.Get("Authorization"))
	if err == nil && len(r.Header.Values("Authorization")) > 1 {
		err = dpop.ErrSchemeRefused
	}
	if err != nil {
		refuseBotToken(w, err)
		return heldCaller{}, false
	}
	if s.bots == nil || s.dpopProofs == nil || s.origin == "" {
		writeError(w, errorx.New(errorx.KindUnavailable, "no bot token is accepted on this listener"))
		return heldCaller{}, false
	}
	if !strings.HasPrefix(token, bot.BotTokenPrefix) {
		accepted, ok := s.acceptDelegated(w, r, token, action, accept)
		return heldCaller{HeldBotToken: bot.HeldBotToken{Bot: accepted.Bot, KeyThumbprint: accepted.KeyThumbprint},
			Delegated: &accepted}, ok
	}
	held, err := s.bots.ResolveBotToken(r.Context(), token)
	if err != nil {
		refuseBotToken(w, err)
		return heldCaller{}, false
	}
	if err := s.dpopProofs.Bound(r.Context(), r, s.origin+r.URL.EscapedPath(), token, held.KeyThumbprint); err != nil {
		refuseBotToken(w, err)
		return heldCaller{}, false
	}
	return heldCaller{HeldBotToken: held}, true
}

// heldCaller is the bot a request's token stands for, and where the
// token is a bot's delegated one, what it was accepted as: the owner
// the bot acts for (ADR-0374).
type heldCaller struct {
	bot.HeldBotToken
	Delegated *identity.Accepted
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
	if errors.Is(err, botrun.ErrOver) || errors.Is(err, botrun.ErrNone) {
		reason, _ := errorx.ReasonOf(err)
		writeErrorReason(w, http.StatusForbidden, err, reason.Code)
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
