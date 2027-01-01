// Package connection keeps an organization's app connections (ADR
// 0342): an app it signed in to by OAuth, from a provider the
// deployment names, whose tokens garam seals at once, renews in one
// place, and opens only to hand a gateway an access token for a bot the
// connection allows. No answer, error or log line carries a token, a
// client secret, a code or a PKCE verifier.
package connection

import (
	"context"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Bounds an organization's connections and flows are held to.
const (
	// MaxConnections is how many connections an organization holds, so
	// its list answers whole.
	MaxConnections = 100
	// MaxAllowedBots is how many bots an allow list names.
	MaxAllowedBots = 100
	// MaxLiveFlows is how many connecting flows an organization holds
	// at once.
	MaxLiveFlows = 50
	// FlowTTL is how long a connecting flow waits for its callback.
	FlowTTL = 10 * time.Minute
	// renewBefore is how long before its expiry an access token is
	// renewed rather than handed out.
	renewBefore = time.Minute
	maxScopes   = 50
	maxScopeLen = 256
)

// namePattern is a connection's name as a gateway names it.
var namePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// Status is where a connection stands.
type Status string

// The statuses of a connection.
const (
	// StatusConnected is a connection whose token garam can use or
	// renew.
	StatusConnected Status = "connected"
	// StatusReconnectNeeded is a connection whose provider refused to
	// renew it; nothing is issued from it until a person connects it
	// again.
	StatusReconnectNeeded Status = "reconnect_needed"
)

// Event is a change to a connection the audit record keeps.
type Event string

// The audit events of a connection.
const (
	EventConnected        Event = "connected"
	EventReconnected      Event = "reconnected"
	EventDisconnected     Event = "disconnected"
	EventAllowListChanged Event = "allow_list_changed"
	EventReconnectNeeded  Event = "reconnect_needed"
)

// The reasons garam's Slack app is not connected for, beside
// slackapp.ReasonOtherWorkspace.
const (
	ReasonSlackConnected = "slack_connected"
	ReasonWorkspaceTaken = "slack_workspace_taken"
	ReasonEnterprise     = "slack_enterprise"
)

// The refusals of a connection. None quotes a token or what a provider
// answered.
var (
	ErrNotConfigured = errorx.NewWithCode(errorx.KindUnavailable, "connection.not_configured",
		"app connections are not configured on this platform", nil)
	ErrName = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.name",
		"a connection's name is 1 to 63 lower-case letters, digits and hyphens, starting and ending with a letter or digit", nil)
	ErrProvider = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.provider",
		"no such provider is offered on this platform", nil)
	ErrScopes = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.scopes",
		"at most 50 scopes of 1 to 256 printable characters with no space", nil)
	ErrAllowList = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.allow_list",
		"an allow list names at most 100 bots, each a bot of the organization", nil)
	ErrNotFound = errorx.NewWithCode(errorx.KindNotFound, "connection.not_found",
		"the organization holds no such connection", nil)
	ErrNoBot = errorx.NewWithCode(errorx.KindNotFound, "bot.not_found",
		"the organization holds no such bot", nil)
	ErrProviderMismatch = errorx.NewWithCode(errorx.KindAlreadyExists, "connection.provider_mismatch",
		"the organization holds a connection of that name with another provider", nil)
	ErrTooManyConnections = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.too_many",
		"the organization holds 100 connections already", nil)
	ErrTooManyFlows = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.too_many_flows",
		"too many connections are being made in the organization at once; try again in a few minutes", nil)
	ErrFlowNotLive = errorx.NewWithCode(errorx.KindInvalidArgument, "connection.flow_not_live",
		"this connection was not started by you, was already completed, or took longer than ten minutes", nil)
	ErrNotAllowed = errorx.NewWithCode(errorx.KindPermissionDenied, "connection.not_allowed",
		"the connection does not allow this bot", nil)
	ErrReconnectNeeded = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.reconnect_needed",
		"the app refused to renew this connection; connect it again", nil)
	// ErrRenewing refuses a change of a connection that a renewal keeps.
	ErrRenewing = errorx.New(errorx.KindUnavailable,
		"the connection is being renewed; ask again in a moment")
	ErrProviderUnavailable = errorx.NewWithCode(errorx.KindUnavailable, "connection.provider_unavailable",
		"the app could not be reached", nil)
	ErrProviderRefused = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.provider_refused",
		"the app refused the sign-in", nil)
	// ErrSlackConnected refuses an organization a second connection of
	// garam's Slack app.
	ErrSlackConnected = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonSlackConnected},
		"the organization connected a Slack workspace already; disconnect it first")
	// ErrWorkspaceTaken, ErrEnterprise and ErrOtherWorkspace refuse what
	// Slack installed. None says whose a workspace is.
	ErrWorkspaceTaken = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonWorkspaceTaken},
		"another organization connected this Slack workspace")
	ErrEnterprise = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonEnterprise},
		"the app was installed over a whole Slack Enterprise organization, and garam takes one workspace")
	ErrOtherWorkspace = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: slackapp.ReasonOtherWorkspace},
		"this connection is of another Slack workspace")
)

// AllowList is which of an organization's bots may use a connection:
// every one where All is set, and otherwise those Bots names.
type AllowList struct {
	All  bool
	Bots []grn.GRN
}

// Record is a connection as a person reads it: never a token.
type Record struct {
	Org         grn.GRN
	Name        string
	Provider    string
	Scopes      []string
	ConnectedBy string
	ConnectedAt time.Time
	Status      Status
	AllowList   AllowList
	// Account is the account the service named, empty where it named
	// none.
	Account string
	// Number goes up each time the connection is connected, and no two
	// connectings share one, disconnected and made again included.
	Number int
	// Called is set where garam uses the token itself, and no gateway.
	Called bool
	// Workspace is the one a connection of garam's Slack app is of, as it
	// is made and as it is taken away; nil of every other, and as one is
	// read.
	Workspace *Workspace
}

// Sealed is what a connection keeps sealed, with the registered client
// it renews as where it has one. A nil field is one it does not hold.
type Sealed struct {
	ClientID     string
	ClientSecret []byte
	AccessToken  []byte
	// AccessExpiresAt is zero where the provider named no expiry.
	AccessExpiresAt time.Time
	RefreshToken    []byte
}

// Flow is a connecting flow between its start and its callback. Its
// verifier and client secret are sealed.
type Flow struct {
	Org          grn.GRN
	Name         string
	Provider     string
	Scopes       []string
	User         grn.GRN
	Verifier     []byte
	ClientID     string
	ClientSecret []byte
	ExpiresAt    time.Time
}

// Renewal is what a renewal under the connection's lock decided: new
// tokens to keep, the provider's refusal, or nothing to change.
type Renewal struct {
	Sealed          *Sealed
	ReconnectNeeded bool
}

// Taken is a connection that was removed and whose tokens its provider is
// still to revoke.
type Taken struct {
	Record Record
	Sealed Sealed
}

// Store keeps an organization's connections, its connecting flows and
// their audit events.
type Store interface {
	// Holds reports whether the organization holds the bot.
	Holds(ctx context.Context, org, bot grn.GRN) (bool, error)
	// BotConnections lists the connections whose list has bot, by name.
	BotConnections(ctx context.Context, org, bot grn.GRN) ([]BotConnection, error)
	// GivenBots lists the bots given each connection, by its name.
	GivenBots(ctx context.Context, org grn.GRN) (map[string][]GivenBot, error)
	// Given reports whether bot was given the connection.
	Given(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (bool, error)
	// ValueOf answers the value bot was given the connection with, and
	// the zero Value where it was not given it.
	ValueOf(ctx context.Context, org grn.GRN, name string, bot grn.GRN) (Value, error)
	// Give writes a giving: ErrNotOnList where the connection's list has
	// not the bot, and ErrSameService where the bot has the service.
	Give(ctx context.Context, g Giving) (BotConnection, error)
	// Answerer reads who the bot's asks go to.
	Answerer(ctx context.Context, org, bot grn.GRN) (Answerer, error)
	// Answerers is Answerer of each of bots.
	Answerers(ctx context.Context, org grn.GRN, bots []grn.GRN) (map[grn.GRN]Answerer, error)
	// NameAnswerer names person for bot: ErrAnswerer where the bot's
	// owner answers for it or person is no active member.
	NameAnswerer(ctx context.Context, org, bot, person grn.GRN) (Answerer, error)
	// TakeFrom takes the connection from bot.
	TakeFrom(ctx context.Context, org grn.GRN, name string, bot grn.GRN) error
	// PutFlow keeps a flow under the hash of its state, after dropping
	// the organization's lapsed flows, or answers ErrTooManyFlows where
	// MaxLiveFlows are live.
	PutFlow(ctx context.Context, stateHash []byte, f Flow) error
	// TakeFlow spends the live flow the hash names that user started,
	// or answers ErrFlowNotLive.
	TakeFlow(ctx context.Context, stateHash []byte, user grn.GRN) (Flow, error)
	// Connect keeps r and its tokens, replacing those of a connection
	// of that name and keeping its allow list, and records who did it.
	// It answers whether it replaced one, ErrProviderMismatch where the
	// name is held with another provider, ErrTooManyConnections, and
	// user.ErrAccountClosing where who connects it asked for their account
	// to be deleted. One of a workspace is bound to it, or refused
	// ErrSlackConnected, ErrWorkspaceTaken or ErrOtherWorkspace.
	Connect(ctx context.Context, r Record, s Sealed, told ...Told) (bool, error)
	// NobodyAnswersTold says whether a notice that nobody answers for the
	// bot stands.
	NobodyAnswersTold(ctx context.Context, org, bot grn.GRN) (bool, error)
	// NobodyAnswers writes, for each of told that has none, the notice
	// that nobody answers for their bot, naming the connection called.
	NobodyAnswers(ctx context.Context, org grn.GRN, name string, told []Told) error
	// ContentRead answers, for each of ids, the connections of providers
	// that answered a call in it or in an earlier one of its
	// conversation.
	ContentRead(ctx context.Context, org grn.GRN, ids []uuid.UUID, providers []string) (map[uuid.UUID][]Read, error)
	// List answers the organization's connections by name.
	List(ctx context.Context, org grn.GRN) ([]Record, error)
	// Get answers one connection and what it keeps sealed, or
	// ErrNotFound.
	Get(ctx context.Context, org grn.GRN, name string) (Record, Sealed, error)
	// Delete removes the connection, records who did and answers what is
	// left to revoke, or answers ErrNotFound.
	Delete(ctx context.Context, org grn.GRN, name string, actor grn.GRN) (Taken, error)
	// WhileUnbound runs do where no connection is of the Slack workspace,
	// and lets none be bound to it until do has ended.
	WhileUnbound(ctx context.Context, workspace string, do func(ctx context.Context) error) error
	// EndInstallation ends r, of a Slack workspace, as garam's own act,
	// where r is the last installation there.
	EndInstallation(ctx context.Context, r Record) error
	// SetAllowList replaces the connection's allow list, records who
	// did, and answers the connection; ErrNotFound where there is none
	// and ErrAllowList where a bot is not the organization's.
	SetAllowList(ctx context.Context, org grn.GRN, name string, list AllowList, actor grn.GRN) (Record, error)
	// Renew runs decide on the connection under its row lock and keeps
	// what it decided: the new tokens, or the status reconnect_needed
	// with its audit event. An error from decide changes nothing.
	Renew(ctx context.Context, org grn.GRN, name string,
		decide func(Record, Sealed) (Renewal, error)) (Record, Sealed, error)
	// Placement answers the organization of the record cluster and
	// whether a live declaration places the bot declared as botID on
	// it, or operator.ErrClientInvalid where the record is gone.
	Placement(ctx context.Context, cluster grn.GRN, botID string) (grn.GRN, bool, error)
	// ToolList answers the connection's tools as last read, zero where
	// none were.
	ToolList(ctx context.Context, org grn.GRN, name string) (ToolList, error)
	// ClaimToolRead takes the reading of the connection's tools for this
	// replica at now, and answers false where they were read at since or
	// later, or another claimed them after claimedBefore.
	ClaimToolRead(ctx context.Context, org grn.GRN, name string, since, claimedBefore, now time.Time) (bool, error)
	// PutToolList keeps the list read of the connection as connected for
	// the number'th time, and drops it where it was connected again.
	PutToolList(ctx context.Context, org grn.GRN, name string, number int, list ToolList) error
	// ReleaseToolRead moves the claim taken at claimed to to, so another
	// may claim the reading sooner; a claim taken since stays.
	ReleaseToolRead(ctx context.Context, org grn.GRN, name string, claimed, to time.Time) error
	// Forms answers each provider there are connections of, and how they
	// were made.
	Forms(ctx context.Context) ([]Form, error)
	// RecordIssue keeps what one issuance came to, with no token.
	RecordIssue(ctx context.Context, e IssueEvent) error
}

// Sealer seals a value under a key the process holds, bound to where
// it belongs; a ca.Sealer is one.
type Sealer interface {
	Seal(ctx context.Context, binding, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, binding, sealed []byte) ([]byte, error)
}

// What a sealed value is, as its binding names it.
const (
	sealedAccess   = "access-token"
	sealedRefresh  = "refresh-token"
	sealedSecret   = "client-secret"
	sealedVerifier = "pkce-verifier"
)

// binding names where a sealed value belongs, so the bytes moved to
// another organization's or connection's row, or to another column,
// do not open there.
func binding(org grn.GRN, name, what string) []byte {
	return []byte("app-connection\x00" + org.String() + "\x00" + name + "\x00" + what)
}

// flowBinding names a flow's sealed values by the hash of its state.
func flowBinding(stateHash []byte, what string) []byte {
	return []byte("app-connection-flow\x00" + string(stateHash) + "\x00" + what)
}

// CheckName refuses a connection name a gateway could not name.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return ErrName
	}
	return nil
}

// Form is how connections of a provider were made: whether garam uses
// their token itself, and whether they are of its Slack app.
type Form struct {
	Provider string
	Called   bool
	SlackApp bool
}
