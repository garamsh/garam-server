package machineapi

import (
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/message"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// anyAction asks no scope of a delegated token: the route takes what
// the bot says of itself and nothing its owner's permissions decide.
const anyAction = ""

// acceptDelegated answers the bot's token a request presents as DPoP
// where the issuer accepts it at this route (ADR-0374 decisions 1 and
// 2): the proof, the token and the three switches, read now. A token
// refused after the bot it was for was read is recorded as a refused
// use of that bot's credential, naming the owner it spoke for; the
// answer is the refusal's challenge, and says no more than that the
// token is not accepted. A token that is the bot's own but was asked for
// less than action is refused 403 insufficient_scope (RFC 6750 §3.1).
func (s *Server) acceptDelegated(w http.ResponseWriter, r *http.Request, token, action string, accept accepting) (identity.Accepted, bool) {
	if s.issuer == nil {
		// A listener that accepts no delegated token holds the token
		// as one it does not know, as it did before they existed.
		refuseBotToken(w, identity.ErrDelegationRefused)
		return identity.Accepted{}, false
	}
	accepted, err := accept(s.issuer, r.Context(), r, s.origin+r.URL.EscapedPath(), token)
	if err == nil && action != anyAction {
		err = identity.RequireScope(accepted.Scope, action)
	}
	if err != nil {
		if !accepted.Bot.IsZero() {
			device, _ := grn.Parse(accepted.ClientID)
			s.auditCredential(r, audit.DelegationUseRefused(accepted.Bot,
				audit.Delegation{Owner: accepted.Owner, Device: device, Audience: s.issuer.Identifier()},
				errorx.KindOf(err)))
		}
		refuseBotToken(w, err)
		return identity.Accepted{}, false
	}
	return accepted, true
}

// postedBy answers who a post is from: the caller the machine
// listener authenticated, with the fence its request presents, or the
// bot a delegated token presented as DPoP stands for, which holds no
// execution fence (ADR-0374 decision 1). It writes the refusal itself.
func (s *Server) postedBy(w http.ResponseWriter, r *http.Request) (grn.GRN, *bot.Fencing, *identity.Accepted, bool) {
	if _, _, found := strings.Cut(r.Header.Get("Authorization"), " "); found && presentsDPoP(r) {
		caller, ok := s.callerBy(w, r, message.ActionSend, (*identity.Issuer).AcceptDelegation)
		if !ok {
			return grn.GRN{}, nil, nil, false
		}
		if caller.Delegated == nil {
			writeError(w, errorx.New(errorx.KindUnauthenticated, "a post is made with a bot's delegated token"))
			return grn.GRN{}, nil, nil, false
		}
		return caller.Bot, nil, caller.Delegated, true
	}
	sender, fence, ok := fenced(w, r)
	return sender, fence, nil, ok
}

// presentsDPoP says whether the request's Authorization header is under
// the DPoP scheme.
func presentsDPoP(r *http.Request) bool {
	scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.EqualFold(scheme, dpop.TokenType)
}
