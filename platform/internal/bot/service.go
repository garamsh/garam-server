// Package bot is garam's bot domain (ADR-0192 decision 10): what
// garam declares for an app's instances to apply and what they report
// back (ADR-0187, ADR-0188), and the tokens a connector exchanges for
// the bots placed on its instance (ADR-0189), each keyed by the
// instance's GRN. A declaration is placed under iam:bot.place. The
// instance itself, its registration, its keys and its last contact
// are internal/app's.
package bot

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// WatchesPerInstance bounds the declaration polls one instance sends
// per operator.ExchangeWindow (ADR-0187 decision 7): three pages a
// second through a full set, and far past one held poll's pace.
const WatchesPerInstance = 300

// Config holds the clock, garam's audience for a bot's token, and how a
// declarations poll is paged and held.
type Config struct {
	// Now supplies the current time; zero takes time.Now.
	Now func() time.Time
	// TokenEndpoint is the machine listener's token endpoint, the
	// audience a bot's token is for.
	TokenEndpoint operator.TokenEndpoint
	// Wakes is where a held declarations poll waits for a write to its
	// record; nil holds each poll until its recheck.
	Wakes *Wakes
	// DeclarationPageSize is how many changes a page answers; zero
	// takes DeclarationPageSize.
	DeclarationPageSize int
	// DeclarationRecheck is how often a held poll reads again unwoken;
	// zero takes DeclarationRecheck.
	DeclarationRecheck time.Duration
	// Decisions decides whether an exchange's actor's installation
	// hosts bots; nil refuses every exchange as unavailable.
	Decisions policydecision.Service
	// Deployments are where the platform's apps run, and Installations
	// answers whether an organization has one installed (ADR-0207).
	Deployments   app.Deployments
	Installations app.LiveInstallations
	// ServiceTokens signs a bot's token for an app's deployment; nil
	// refuses every such exchange as unavailable.
	ServiceTokens ServiceTokenIssuer
	// Switches says whether a bot is switched off (ADR-0368), which no
	// token is minted for; nil refuses every such exchange as
	// unavailable.
	Switches Switches
	// Runs says whether an instance names which run of a bot each token
	// is for, from which no service token is minted, since that names
	// none (ADR-0475 decision 3); nil refuses every such exchange as
	// unavailable.
	Runs botrun.Runs
	// Delegations signs a bot's token for its owner (ADR-0362); nil
	// refuses every cluster exchange for one as unavailable.
	Delegations DelegationIssuer
	// GaramAudience is the issuer's own identifier, the audience of a
	// bot's token for garam's own routes (ADR-0382); empty matches no
	// audience.
	GaramAudience string
	// Availability judges the bots of an instance on each report it
	// keeps (ADR-0197 decision 4); nil judges none.
	Availability *AvailabilityService
	// TrustPolicies is the trusted signers each organization keeps,
	// which every declarations answer carries (DECL-17); nil carries
	// none.
	TrustPolicies TrustPolicyStore
}

// Switches reads bots' switches.
type Switches interface {
	// SwitchedOff reports whether bot is switched off.
	SwitchedOff(ctx context.Context, organization, bot grn.GRN) (bool, error)
}

// Service is how a connector reads what is declared for its instance
// (ADR-0187), reports what it holds (ADR-0188) and exchanges its token
// for a placed bot's (ADR-0189). A member's half is [Declare].
type Service interface {
	// WatchDeclarations answers caller's changes after after, holding
	// an empty page up to wait (DECL-1 to DECL-6). A full set's page is
	// answered at once, empty or not, and a record deleted meanwhile is
	// operator.ErrClientInvalid. Each page carries the organization's
	// trusted signers, and a change of them answers a held poll
	// (DECL-17).
	WatchDeclarations(ctx context.Context, caller grn.GRN, after *string, wait time.Duration) (Page, error)
	// Report keeps r as caller's report in place of the one kept,
	// whatever either's observedAt, with only what names a declaration
	// placed on caller (REP-5, REP-8). Past ReportsPerInstance it answers
	// *operator.Exceeded, and a record deleted meanwhile is
	// operator.ErrClientInvalid.
	Report(ctx context.Context, caller grn.GRN, r Report) error
	// MintBotToken answers a token for the bot a connector's exchange
	// names, to the record whose token is its actor, where a live
	// declaration places the bot on that record (ADR-0189 decision 2,
	// AUTH-5) and the record's installation hosts bots (ADR-0192
	// decision 10). A bot switched off is identity.ErrBotSwitchedOff
	// (ADR-0368). Past BotTokensPerInstance it answers
	// *operator.Exceeded.
	MintBotToken(ctx context.Context, exchange BotExchange) (*BotToken, error)
	// MintServiceToken answers a token of a deployment's audience for
	// the bot whose token the exchange presents (ADR-0209). A bot
	// switched off is identity.ErrBotSwitchedOff (ADR-0368). Past
	// ServiceTokensPerBot it answers *operator.Exceeded.
	MintServiceToken(ctx context.Context, exchange ServiceExchange) (*ServiceToken, error)
	// MintDelegation answers a bot's token for its owner to the cluster
	// device the exchange proves itself as (ADR-0362 decisions 4 and 8).
	// Past BotTokensPerInstance it answers *operator.Exceeded.
	MintDelegation(ctx context.Context, exchange DelegationExchange) (Delegated, error)
	// ResolveBotToken answers the live bot token value is, with the
	// bot and the key it is bound to, or ErrBotTokenInvalid. It proves
	// nothing about the holder: a resource server verifies the proof
	// of that key before it acts (ADR-0191 decision 6).
	ResolveBotToken(ctx context.Context, value string) (HeldBotToken, error)
	// HoldMailboxPoll admits a poll of the bot g's mailbox, under
	// MailboxPollsPerBot and MailboxPollsHeld, and answers what ends
	// the hold; past either it answers *operator.Exceeded (ADR-0194
	// decision 3).
	HoldMailboxPoll(g grn.GRN) (func(), error)
	// AdmitMailboxAck admits an acknowledgement on the bot g's
	// mailbox, which counts against MailboxPollsPerBot with its polls
	// and holds none of MailboxPollsHeld; past the bound it answers
	// *operator.Exceeded (ADR-0205).
	AdmitMailboxAck(g grn.GRN) error
	// HoldChatPoll admits a poll of the bot g's chat turns, on the
	// mailbox's bounds counted apart from it, and answers what ends the
	// hold; past either it answers *operator.Exceeded (ADR-0360).
	HoldChatPoll(g grn.GRN) (func(), error)
	// AdmitChatCall admits a reply of the bot g to a chat turn, counted
	// with its chat polls and holding none (ADR-0360).
	AdmitChatCall(g grn.GRN) error
	// HoldChatWatch admits a request of the bot g held on a chat turn,
	// at most ChatWatchesHeld at once and MailboxPollsPerBot a window,
	// and answers what ends the hold;
	// past it, it answers *operator.Exceeded (ADR-0418).
	HoldChatWatch(g grn.GRN) (func(), error)
	// AdmitChatReport admits a report of a chat turn's work of the bot
	// g, at most ChatReportsPerBot a window, counted apart from every
	// other call.
	AdmitChatReport(g grn.GRN) error
}

type service struct {
	credentials  app.CredentialStore
	declarations DeclarationStore
	reports      ReportStore
	botTokens    BotTokenStore
	cfg          Config
	// watches bounds each instance's declaration polls, reportsLimit
	// its reports and botTokenLimit its bot token exchanges.
	watches       *operator.Limiter
	reportsLimit  *operator.Limiter
	botTokenLimit *operator.Limiter
	// serviceTokenLimit bounds each bot's exchanges for a deployment's
	// audience.
	serviceTokenLimit *operator.Limiter
	// mailboxLimit bounds each bot's mailbox polls and
	// acknowledgements, and polls counts the polls it holds.
	mailboxLimit *operator.Limiter
	polls        *heldPolls
	// chatLimit and chatPolls are the same of its chat turns.
	chatLimit *operator.Limiter
	chatPolls *heldPolls
	// chatReports bounds the reports of chat turns' works, and
	// chatWatchLimit and chatWatches the requests held on turns.
	chatReports    *operator.Limiter
	chatWatchLimit *operator.Limiter
	chatWatches    *heldPolls
}

// NewService constructs the service over the credentials an actor
// token is resolved against, the declarations placed on an instance,
// the reports it sends and its bots' tokens.
func NewService(credentials app.CredentialStore, declarations DeclarationStore, reports ReportStore,
	botTokens BotTokenStore, cfg Config) Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wakes == nil {
		cfg.Wakes = NewWakes()
	}
	if cfg.DeclarationPageSize == 0 {
		cfg.DeclarationPageSize = DeclarationPageSize
	}
	if cfg.DeclarationRecheck == 0 {
		cfg.DeclarationRecheck = DeclarationRecheck
	}
	limiter := func(limit int) *operator.Limiter {
		return operator.NewLimiter(operator.LimiterConfig{Limit: limit, Window: operator.ExchangeWindow,
			MaxKeys: operator.TrackedClients, Now: cfg.Now})
	}
	return &service{credentials: credentials, declarations: declarations, reports: reports,
		botTokens: botTokens, cfg: cfg,
		serviceTokenLimit: limiter(ServiceTokensPerBot),
		watches:           limiter(WatchesPerInstance),
		reportsLimit:      limiter(ReportsPerInstance),
		botTokenLimit:     limiter(BotTokensPerInstance),
		mailboxLimit:      limiter(MailboxPollsPerBot),
		polls:             &heldPolls{held: map[grn.GRN]int{}},
		chatLimit:         limiter(MailboxPollsPerBot),
		chatPolls:         &heldPolls{held: map[grn.GRN]int{}},
		chatReports:       limiter(ChatReportsPerBot),
		chatWatchLimit:    limiter(MailboxPollsPerBot),
		chatWatches:       &heldPolls{held: map[grn.GRN]int{}},
	}
}
