package identity

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrDelegationRefused is every way a bot's token fails to be accepted
// at garam's own routes, so the answer says nothing of which it was: a
// signature, a date, an audience, a key that is not the proof's, a
// session or device that was cut, a bot switched off, an owner whose
// access was set aside (ADR-0374 decision 2).
var ErrDelegationRefused = errorx.New(errorx.KindUnauthenticated, "identity: the bot's token is not accepted")

// ErrInsufficientScope is a token whose scope does not name the action
// the route it was presented at needs. The token is genuine and the
// bot's own: it was asked for less than this route does (ADR-0374
// decision 2).
var ErrInsufficientScope = errorx.NewWithCode(errorx.KindPermissionDenied, "insufficient_scope",
	"identity: the token's scope does not name the action this route needs", nil)

// RequireScope answers [ErrInsufficientScope] where scope does not name
// action, and nil where it does.
func RequireScope(scope []string, action string) error {
	if slices.Contains(scope, action) {
		return nil
	}
	return ErrInsufficientScope
}

// ErrOwnerLevel is a token whose owner is an organization presented to
// a deployment below [app.LevelBound] (ADR-0374 decision 6).
var ErrOwnerLevel = errorx.New(errorx.KindPermissionDenied,
	"identity: a token owned by an organization goes only to a deployment that checks its key and asks with the actor")

// CheckOwnerLevel answers [ErrOwnerLevel] where owner is an
// organization and level is below [app.LevelBound]: an organization as
// the owner is the whole organization to a service that reads neither
// `act` nor `cnf`, so only a deployment that does gets that token.
func CheckOwnerLevel(owner grn.GRN, level int) error {
	if owner.ServiceType == grn.ServiceTypeOrg && level < app.LevelBound {
		return ErrOwnerLevel
	}
	return nil
}

// Instances is what the issuer reads whether a cluster's device still
// stands through; the app store is one.
type Instances interface {
	// GetInstance answers the instance under g, or
	// app.ErrInstanceNotFound.
	GetInstance(ctx context.Context, g grn.GRN) (*app.Instance, error)
}

// WithDevices has the issuer read a cluster's instance when it accepts
// a token that device asked for, which is the device switch of a token
// no session stands behind (ADR-0374 decision 2).
func WithDevices(instances Instances) Option {
	return func(i *Issuer) { i.instances = instances }
}

// Accepted is a bot's token garam's own route accepted: who the bot
// acts for, which bot, and the device that asked.
type Accepted struct {
	// Owner is `sub` and Bot `act.sub`.
	Owner grn.GRN
	Bot   grn.GRN
	// ClientID is the device that asked for the token and SessionID the
	// session behind it, empty for a cluster's.
	ClientID  string
	SessionID string
	// Scope is the action names the token was asked for.
	Scope []string
	// KeyThumbprint is the thumbprint of the key the token is bound to
	// and the proof was signed by.
	KeyThumbprint string
}

// AcceptDelegation answers the bot's token a request to a route of
// garam presents as DPoP, served at served, once everything that makes
// it acceptable now holds (ADR-0374 decisions 1 and 2):
//   - the proof is by the key the token is bound to, names this request
//     and the token, and is spent once, after the rest holds;
//   - the token is garam's, for garam's own audience, and lives at most
//     600 seconds;
//   - the three switches read at this request: the bot is on and its
//     owner is still the token's `sub` (an owner suspended or gone
//     fails there), and the device that asked is not cut, which is the
//     session's row for a desktop and the instance's record for a
//     cluster.
//
// It writes nothing before the spend, so a request refused for any
// other reason spends no proof. A token refused after its owner and bot
// were read answers them beside the error, so the refusal can be
// recorded under the bot it was for.
func (i *Issuer) AcceptDelegation(ctx context.Context, r *http.Request, served, token string) (Accepted, error) {
	if i.proofs == nil || i.botOwners == nil {
		return Accepted{}, errorx.New(errorx.KindUnavailable, "identity: no bot token is accepted here")
	}
	proof, err := dpop.Proof(r.Header)
	if err != nil {
		return Accepted{}, err
	}
	checked, err := i.proofs.Check(ctx, proof, dpop.Request{Method: r.Method, URL: served, Token: token})
	if err != nil {
		return Accepted{}, err
	}
	_, accepted, err := i.acceptBound(ctx, token, checked.KeyThumbprint, i.issuer)
	if err != nil {
		return accepted, err
	}
	if err := checked.Spend(ctx); err != nil {
		return Accepted{}, err
	}
	return accepted, nil
}

// acceptBound reads token as a bot's token for audience, bound to the
// key proofKey is the thumbprint of, and reads the three switches.
func (i *Issuer) acceptBound(ctx context.Context, token, proofKey, audience string) (signer.Claims, Accepted, error) {
	claims, err := i.verify(token, i.now(), proofKey)
	if err != nil || claims.Issuer != i.issuer || claims.Audience != audience || claims.Actor == "" {
		return signer.Claims{}, Accepted{}, ErrDelegationRefused
	}
	owner, err := grn.Parse(claims.Subject)
	if err != nil || !(isGRNOf(owner, "user") || owner.ServiceType == grn.ServiceTypeOrg) {
		return signer.Claims{}, Accepted{}, ErrDelegationRefused
	}
	bot, err := grn.Parse(claims.Actor)
	if err != nil || !isGRNOf(bot, "bot") {
		return signer.Claims{}, Accepted{}, ErrDelegationRefused
	}
	accepted := Accepted{Owner: owner, Bot: bot, ClientID: claims.ClientID, SessionID: claims.SessionID,
		Scope: strings.Fields(claims.Scope), KeyThumbprint: proofKey}
	if err := i.readSwitches(ctx, owner, bot, claims.ClientID, claims.SessionID); err != nil {
		return signer.Claims{}, accepted, err
	}
	return claims, accepted, nil
}

// StillAccepted reads again the three switches a delegated token was
// accepted under: the bot is on and its owner still the owner, the
// registrant not suspended, and the device and session that asked still
// standing. A request held open past its acceptance, a stream, asks it
// each time it would otherwise go on, as the proof that opened it is
// spent and cannot be asked again. A refusal is [ErrDelegationRefused].
func (i *Issuer) StillAccepted(ctx context.Context, owner, bot grn.GRN, clientID, sessionID string) error {
	if i.botOwners == nil {
		return errorx.New(errorx.KindUnavailable, "identity: no bot token is accepted here")
	}
	return i.readSwitches(ctx, owner, bot, clientID, sessionID)
}

// readSwitches reads, at this request, what the token's issuing
// assumed (ADR-0362 decision 9): the bot's owner is still owner and the
// bot is on, which [Issuer.OwnerOf] reads, a suspended registrant, an
// ended registration and a switched-off bot among its refusals; and the
// device that asked still stands. Any of them is [ErrDelegationRefused]
// and a store that cannot answer is its own error.
func (i *Issuer) readSwitches(ctx context.Context, owner, bot grn.GRN, clientID, sessionID string) error {
	current, err := i.OwnerOf(ctx, bot)
	switch {
	case errors.Is(err, ErrNotDelegable), errors.Is(err, ErrBotSwitchedOff):
		return ErrDelegationRefused
	case err != nil:
		return err
	case current != owner:
		return ErrDelegationRefused
	}
	if sessionID != "" {
		session, err := i.sessions.GetByID(ctx, sessionID)
		switch {
		case errors.Is(err, authn.ErrSessionNotFound):
			return ErrDelegationRefused
		case err != nil:
			return err
		case session.User != owner:
			return ErrDelegationRefused
		}
		return nil
	}
	device, err := grn.Parse(clientID)
	if err != nil || i.instances == nil {
		return ErrDelegationRefused
	}
	if _, err := i.instances.GetInstance(ctx, device); err != nil {
		if errors.Is(err, app.ErrInstanceNotFound) {
			return ErrDelegationRefused
		}
		return err
	}
	return nil
}
