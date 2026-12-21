package machineapi

import (
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// acceptDelegated answers the bot's token a request presents as DPoP
// where the issuer accepts it at this route (ADR-0374 decisions 1 and
// 2): the proof, the token and the three switches, read now. A token
// refused after the bot it was for was read is recorded as a refused
// use of that bot's credential, naming the owner it spoke for; the
// answer is the refusal's challenge, and says no more than that the
// token is not accepted.
func (s *Server) acceptDelegated(w http.ResponseWriter, r *http.Request, token string) (identity.Accepted, bool) {
	if s.issuer == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "no bot token is accepted on this listener"))
		return identity.Accepted{}, false
	}
	accepted, err := s.issuer.AcceptDelegation(r.Context(), r, s.origin+r.URL.EscapedPath(), token)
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
		caller, ok := s.botCaller(w, r)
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
