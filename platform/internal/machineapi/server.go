// Package machineapi implements the ServerInterface generated from
// api/machine.yaml into api/machine (imported as machinegen): what
// `garam serve machine` serves.
//
// A handler's caller is the machine identity the request's token
// authenticated as and nothing else — no session, no user row, no
// organization membership (ADR-0100). What an operator may
// reach is bounded by the assignments it holds, which `internal/bot`
// decides, and whose queue a caller may act on is `internal/message`'s
// to decide; this package reads the caller off the request, parses what
// the path names, and renders the answer.
//
// What a caller may send inside its organization is the policy
// service's decision, and across the boundary whether the recipient's
// contact is public. This package asks the service over a seam of
// policydecision's, only for a recipient inside the sender's
// organization that it could hold the question about: which those are
// is send.go's (ADR-0321).
package machineapi

import (
	"context"
	"net/http"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/givenwork"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/machine"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/watch"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Server implements machinegen.ServerInterface.
type Server struct {
	// given starts the bots on what was given to them.
	given     *givenwork.Service
	records   bot.RecordService
	operators operator.Service
	messages  message.Service
	watches   watch.Service
	authority operator.AuthorityService
	// recheck reads the caller's token dates and registration again on
	// a decision.
	rechecker Rechecker
	proofs    operator.ProofService
	// executions is what a lifecycle authority does to a bot's
	// execution (ADR-0078).
	executions bot.ExecutionService
	// admissions is agent-enrollment.v1's approval and admission
	// (ADR-0102).
	admissions bot.AdmissionService
	// keys signs each message handed out and publishes the keys it
	// signs with (ADR-0101).
	keys message.Keyring
	// decisions decides every send, and held reads the sender's own
	// organization's bots for it (ADR-0168), as mailed does the
	// registered and declared ones; nil answers a send as unavailable.
	decisions policydecision.Service
	held      BotReader
	mailed    MailedBots
	// feed holds the answer of a route that creates a bot until the
	// policy service holds its entity (ADR-0165); nil waits for nothing.
	feed policyfeed.Gate
	// credentialAudit records every credential issued, renewed or
	// refused (ADR-0114); nil records nothing.
	credentialAudit CredentialAudit
	// issuer and principals answer introspection of the tokens garam
	// signs as an OIDC issuer (ADR-0141) and exchange a service
	// principal's assertion for one (ADR-0129); nil answers 404 or
	// 503.
	issuer     *identity.Issuer
	principals *identity.Principals
	// instances exchanges an app's instance's assertions (ADR-0184
	// decision 5, ADR-0192 decision 5), and bots mints a placed
	// bot's token for garam-bot-connector's (ADR-0189); nil refuses
	// either as unavailable.
	instances app.Service
	bots      bot.Service
	// dpopProofs verifies the DPoP proof a bot exchange carries, for the
	// token endpoint at tokenURL, and the one a bot's token is sent
	// with, for the route it reaches at origin, this listener's
	// external https origin (ADR-0191); nil, or no URL, refuses either
	// as unavailable.
	dpopProofs *dpop.Verifier
	endpoint   operator.TokenEndpoint
	origin     string
	// availability answers a bot's availability (ADR-0197); nil answers
	// the route unavailable.
	availability *bot.AvailabilityService
	// turns are the chat turns of the bots placed on clusters
	// (ADR-0360); nil answers those routes unavailable.
	turns chat.Turns
	// cards says what was pressed on the card a turn's message answers
	// (ADR-0432); nil says nothing.
	cards chat.Cards
	// works keeps what the bots tell of their turns' work, and
	// turnWakes wakes the requests held for a turn (ADR-0418); nil
	// works answers those routes unavailable.
	works       chat.Works
	turnWakes   *chat.TurnWakes
	suggestions chat.Announcer
	// runs are the runs of the bots placed on clusters (ADR-0475); nil
	// answers their route unavailable.
	runs      botrun.Runs
	runAllows RunAllows
}

// Rechecker reads again, for one decision, what admitted the caller's
// identity: [machine.Recheck] satisfies it.
type Rechecker interface {
	Recheck(ctx context.Context, identity machine.Identity) error
}

// Compile-time check that Server satisfies the generated interface.
var _ machinegen.ServerInterface = (*Server)(nil)

// NewServer constructs the machine API server over the services it
// answers from: what an operator does to its bots, how an operator
// exchanges its key, what a machine identity does to its own queue, who
// is watching one work and what it is saying, what a hosted operator
// reads its delegated operations back through, what rechecks a caller
// on a decision, what proves a controller's current authority to that
// operator, what activates, inspects and recovers a bot's
// execution, what prepares and admits an agent-enrollment.v1 approval, and what signs each
// message handed out. What decides a send is attached with
// [Server.WithSendPolicy].
func NewServer(records bot.RecordService, operators operator.Service, messages message.Service, watches watch.Service, authority operator.AuthorityService, recheck Rechecker, proofs operator.ProofService, executions bot.ExecutionService, admissions bot.AdmissionService, keys message.Keyring) *Server {
	return &Server{records: records, operators: operators, messages: messages, watches: watches, authority: authority,
		rechecker: recheck, proofs: proofs, executions: executions, admissions: admissions, keys: keys}
}

// caller returns the GRN the request's token proved, and writes the
// refusal itself when there is none. It is what a handler needing only
// the identity takes it through; see identityOf for why taking it is
// not optional.
func caller(w http.ResponseWriter, r *http.Request) (grn.GRN, bool) {
	identity, ok := identityOf(w, r)
	return identity.GRN(), ok
}

// identityOf returns the identity the request proved, and writes the
// refusal itself when there is none.
//
// The listener admits a request presenting no token, so that the
// routes authenticated by what else a request carries can be reached.
// That makes this refusal the only one standing between such a request
// and a handler: every handler but those has to take its identity
// through here, through callerCredential, or through parties, and a new
// one that does not is a route an unauthenticated caller reaches.
//
// A request that presented a token which proved nothing is refused
// with the reason the listener read (ADR-0100), so a caller holding a
// voided token learns that rather than that it presented nothing.
func identityOf(w http.ResponseWriter, r *http.Request) (machine.Identity, bool) {
	identity, ok := machine.IdentityOf(r)
	if !ok {
		if err := machine.RefusalOf(r); err != nil {
			writeError(w, err)
			return machine.Identity{}, false
		}
		writeError(w, errorx.New(errorx.KindUnauthenticated, "no machine identity"))
		return machine.Identity{}, false
	}
	return identity, true
}

// callerCredential returns the identity and the token it presented,
// whose serial and dates the execution fence reads (ADR-0080,
// ADR-0100), and writes the refusal itself where there is none. An
// operator's token carries no serial, so it is refused here.
func callerCredential(w http.ResponseWriter, r *http.Request) (machine.Identity, bool) {
	identity, ok := identityOf(w, r)
	if !ok {
		return machine.Identity{}, false
	}
	if identity.Serial() == "" {
		writeError(w, errorx.New(errorx.KindUnauthenticated,
			"this operation reads a credential's serial, and this token carries none"))
		return machine.Identity{}, false
	}
	return identity, true
}
