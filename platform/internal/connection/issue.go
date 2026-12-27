package connection

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

const (
	// IssuesPerCluster bounds the access tokens one record asks for per
	// operator.ExchangeWindow: ten a second, as many as it exchanges bot
	// tokens for, far past one request per workspace a minute.
	IssuesPerCluster = 600
	// unexpiringLifetime is the expiry handed out with a token its
	// provider named none for, so a gateway asks again rather than hold
	// it for good.
	unexpiringLifetime = 5 * time.Minute
)

// Issuance is a gateway's request for a connection's access token, as
// the connector of the record Cluster relays it (cluster-connection
// v1alpha1 CTOK-1, garam ADR-0344), or as a registered bot's PC asks
// with the bot's own credential (garam ADR-0346), through no record and
// for no Sandbox.
type Issuance struct {
	// Cluster is the record the request's token authenticates, zero for
	// a registered bot's PC.
	Cluster grn.GRN
	// Bot is the Bot the request names, in Cluster's organization.
	Bot        grn.GRN
	Connection string
	// Principal is what the gateway read on the Sandbox. It is compared
	// with Bot and decides nothing else.
	Principal string
	Sandbox   Sandbox
}

// Sandbox is the workspace an issuance is for, as its cluster names it.
type Sandbox struct {
	Namespace string
	Name      string
	UID       string
}

// Outcome is what an issuance came to, as its audit row names it.
type Outcome string

// The outcomes of an issuance.
const (
	OutcomeIssued            Outcome = "issued"
	OutcomeNotPlaced         Outcome = "not_placed"
	OutcomePrincipalMismatch Outcome = "principal_mismatch"
	OutcomeNotAllowed        Outcome = "not_allowed"
	OutcomeNotFound          Outcome = "not_found"
	OutcomeReconnectNeeded   Outcome = "reconnect_needed"
	OutcomeUnavailable       Outcome = "unavailable"
)

// IssueEvent is what one issuance came to, in the record's
// organization: never a token.
type IssueEvent struct {
	Issuance
	Org     grn.GRN
	Outcome Outcome
}

// Issue answers the access token iss asks for, deciding from garam's
// own records in this order: a live declaration places iss.Bot on
// iss.Cluster, that bot is switched on (ADR-0368), iss.Principal is
// that bot's GRN, the cluster's
// organization holds the connection, its allow list names the bot, and
// its token is usable or renewed. The first three refuse ErrNotAllowed,
// and the rest refuse as AccessTokenFor does. Each answer, issued or
// refused, is recorded first, and one that cannot be recorded is not
// given (CTOK-3 to CTOK-5). Past IssuesPerCluster it answers
// *operator.Exceeded, and for a record that is gone
// operator.ErrClientInvalid, recording neither.
func (s *Service) Issue(ctx context.Context, iss Issuance) (Token, error) {
	if err := s.issueLimit.Check(iss.Cluster.String()); err != nil {
		return Token{}, err
	}
	org, placed, err := s.store.Placement(ctx, iss.Cluster, iss.Bot.Identifier)
	if err != nil {
		return Token{}, err
	}
	t, outcome, err := s.issueToCluster(ctx, iss, org, placed)
	if recordErr := s.store.RecordIssue(ctx, IssueEvent{Issuance: iss, Org: org, Outcome: outcome}); recordErr != nil {
		return Token{}, recordErr
	}
	return t, err
}

// IssueRegistered answers the access token of the connection the
// registered bot bot, of org, asks for through its PC with its own
// credential, which the caller has authenticated as bot's (garam
// ADR-0346): the organization holds the connection, its allow list
// names the bot, and its token is usable or renewed, refusing as
// AccessTokenFor does. Each answer is recorded first, with no record
// or Sandbox, and one that cannot be recorded is not given. Past
// IssuesPerCluster for the bot it answers *operator.Exceeded, recording
// nothing.
func (s *Service) IssueRegistered(ctx context.Context, org, bot grn.GRN, connection string) (Token, error) {
	if err := s.issueLimit.Check(bot.String()); err != nil {
		return Token{}, err
	}
	iss := Issuance{Bot: bot, Connection: connection, Principal: bot.String()}
	t, outcome, err := s.issue(ctx, iss, org, true)
	if recordErr := s.store.RecordIssue(ctx, IssueEvent{Issuance: iss, Org: org, Outcome: outcome}); recordErr != nil {
		return Token{}, recordErr
	}
	return t, err
}

// issueToCluster is issue for a cluster, which is handed no token for a
// bot switched off. A registered bot's own credential is held to its
// switch where it authenticates.
func (s *Service) issueToCluster(ctx context.Context, iss Issuance, org grn.GRN, placed bool) (Token, Outcome, error) {
	if placed {
		if s.switches == nil {
			return Token{}, OutcomeUnavailable, ErrNotConfigured
		}
		off, err := s.switches.SwitchedOff(ctx, org, iss.Bot)
		if err != nil {
			return Token{}, OutcomeUnavailable, err
		}
		if off {
			return Token{}, OutcomeNotAllowed, ErrNotAllowed
		}
	}
	return s.issue(ctx, iss, org, placed)
}

// issue decides iss for org, the cluster's organization, and names
// what it came to.
func (s *Service) issue(ctx context.Context, iss Issuance, org grn.GRN, placed bool) (Token, Outcome, error) {
	if !placed {
		return Token{}, OutcomeNotPlaced, ErrNotAllowed
	}
	if iss.Principal != iss.Bot.String() {
		return Token{}, OutcomePrincipalMismatch, ErrNotAllowed
	}
	t, err := s.AccessTokenFor(ctx, org, iss.Connection, iss.Bot)
	switch {
	case err == nil:
		if t.ExpiresAt.IsZero() {
			t.ExpiresAt = s.now().Add(unexpiringLifetime)
		}
		return t, OutcomeIssued, nil
	case errors.Is(err, ErrNotFound):
		return Token{}, OutcomeNotFound, err
	case errors.Is(err, ErrNotAllowed):
		return Token{}, OutcomeNotAllowed, err
	case errors.Is(err, ErrReconnectNeeded):
		return Token{}, OutcomeReconnectNeeded, err
	}
	return Token{}, OutcomeUnavailable, err
}
