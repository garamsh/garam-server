package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CredentialRecorder writes the credential events this listener
// records: the refused uses of a delegated token (ADR-0374 decision 3).
// internal/audit/postgres's CredentialStore implements it.
type CredentialRecorder interface {
	RecordCredential(ctx context.Context, c audit.Credential) error
}

// WithCredentialRecorder has the server record a refused use of a
// delegated token, and answers the server. A server without one refuses
// the use all the same and records nothing.
func (s *Server) WithCredentialRecorder(a CredentialRecorder) *Server {
	s.credentialRecorder = a
	return s
}

// delegatedPresented says whether a request carries a token under the
// DPoP scheme, which only a delegated token is presented as.
func delegatedPresented(r *http.Request) bool {
	scheme, _, found := strings.Cut(r.Header.Get("Authorization"), " ")
	return found && strings.EqualFold(scheme, dpop.TokenType)
}

// delegated answers the bot a request's delegated token stands for and
// the owner it speaks for: the proof, the token and the three switches,
// read on this request (ADR-0374 decisions 1 and 2). A refusal after
// the bot was read is recorded as a refused use of the bot's
// credential; the caller is told no more than that the token is not
// accepted. A personal bot's token stands for its owner, held to the
// errand it names (ADR-0395 decision 12), and one that names no run
// opens the routes of [askedByHub] alone once its place names its runs.
func (s *Server) delegated(r *http.Request) (*user.User, error) {
	if s.issuer == nil {
		return nil, errorx.New(errorx.KindUnavailable, "no bot token is accepted on this listener")
	}
	_, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	accept := s.issuer.AcceptErrandOrDelegation
	if askedByHub(r) {
		accept = s.issuer.AcceptBotProcess
	}
	accepted, err := accept(r.Context(), r, s.issuer.Identifier()+r.URL.EscapedPath(), token)
	var on *user.Errand
	if err == nil {
		on, err = s.errandOf(r, accepted)
	}
	if err != nil {
		if !accepted.Bot.IsZero() && s.credentialRecorder != nil {
			device, _ := grn.Parse(accepted.ClientID)
			_ = s.credentialRecorder.RecordCredential(r.Context(), audit.DelegationUseRefused(accepted.Bot,
				audit.Delegation{Owner: accepted.Owner, Device: device, Audience: s.issuer.Identifier()},
				errorx.KindOf(err)))
		}
		return nil, err
	}
	if err := s.refuseErased(r.Context(), orgGRN(accepted.Bot.Organization)); err != nil {
		return nil, err
	}
	orgchange.ByBot(r.Context(), accepted.Bot.String(), accepted.Owner.String())
	if on != nil {
		// The PC is its owner's program, believed as the owner is: what a
		// run writes with no outside words in it is written as theirs.
		// Any other run names nobody, which is read as outside words.
		if on.Clean {
			outside.ByPerson(r.Context(), accepted.Owner)
		}
		return &user.User{GRN: accepted.Owner, Scope: accepted.Scope, Errand: on}, nil
	}
	if err := s.enterRun(r, accepted.Standing); err != nil {
		return nil, err
	}
	return &user.User{GRN: accepted.Bot, OnBehalfOf: accepted.Owner, Scope: accepted.Scope,
		DelegationDevice: accepted.ClientID, DelegationSession: accepted.SessionID,
		DelegationIssuedAt: accepted.IssuedAt, BotRun: accepted.BotRun,
		BotRunByPerson: accepted.Standing.ByAPerson(),
		BotRunOutside:  accepted.Standing.Outside}, nil
}

// delegatedOrSession is who a route the desktop's bots call with the
// delegated token acts for: that bot on its owner's behalf, or the
// signed-in person. A registered bot's own credential is not read here.
func (s *Server) delegatedOrSession(r *http.Request) (*user.User, error) {
	if delegatedPresented(r) {
		return s.delegated(r)
	}
	return s.currentUser(r)
}
