package identity

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Delegation is what a bot's token is issued for (ADR-0362 decision
// 2). The exchange that asks has made decision 4's checks.
type Delegation struct {
	// Owner is the person or organization the bot acts for, read from
	// the bot's record.
	Owner grn.GRN
	Bot   grn.GRN
	// Audience is the one service the token is for.
	Audience string
	// Scope is the audience's action names granted, at least one.
	Scope []string
	// ClientID is the device that asked: a cluster's instance GRN or a
	// desktop's registered client.
	ClientID string
	// SessionID is the desktop session the token is exchanged from,
	// empty for a cluster.
	SessionID string
	// KeyThumbprint is the RFC 7638 thumbprint of the key to bind.
	KeyThumbprint string
	// Lifetime is at most [signer.MaxDelegationLifetime].
	Lifetime time.Duration
	// PriorActor is the `act` of the token exchanged from, where a bot
	// acts for another bot.
	PriorActor *signer.Actor
	// Errand is the errand the token is for and Run the number of its
	// run, both empty for any other token.
	Errand string
	Run    int
	// BotRun is the run of an organization's bot the token is for, empty
	// where the assertion names none (ADR-0475 decision 3).
	BotRun string
}

// Registrations is what the issuer reads a personal bot registered
// with an organization through.
type Registrations interface {
	// Get answers the registration of bot, or
	// registration.ErrBotNotFound.
	Get(ctx context.Context, bot grn.GRN) (*registration.Bot, error)
}

// Members is what the issuer reads an organization's members through.
type Members interface {
	// GetMember answers user's membership of organization, or
	// org.ErrMemberNotFound.
	GetMember(ctx context.Context, organization, user grn.GRN) (*org.Membership, error)
	// Erasing reports whether organization is being erased.
	Erasing(ctx context.Context, organization grn.GRN) (bool, error)
}

// BotRecords is what the issuer reads a person's own bot and every
// bot's switch through (ADR-0368).
type BotRecords interface {
	// GetPersonal answers the personal bot, or botrecord.ErrBotNotFound.
	GetPersonal(ctx context.Context, bot grn.GRN) (botrecord.PersonalBot, error)
	// SwitchedOff reports whether bot is switched off.
	SwitchedOff(ctx context.Context, organization, bot grn.GRN) (bool, error)
}

// botOwners holds the records [Issuer.IssueDelegation] reads a bot's
// owner and switch from.
type botOwners struct {
	registrations Registrations
	members       Members
	records       BotRecords
}

// WithBotOwners has the issuer read a bot's owner from registrations,
// members and records, and its switch from records (ADR-0362 decisions
// 1 and 9). An issuer given none refuses every bot. A declared bot is
// read through [WithPlacedBots].
func WithBotOwners(registrations Registrations, members Members, records BotRecords) Option {
	return func(i *Issuer) {
		i.botOwners = &botOwners{registrations: registrations, members: members, records: records}
	}
}

// ErrBotSwitchedOff is a bot its owner or its organization switched
// off (ADR-0362 decision 9): no token is issued for it until it is
// switched on again.
var ErrBotSwitchedOff = errorx.New(errorx.KindFailedPrecondition, "identity: the bot is switched off")

// ErrNotDelegable is a delegation whose actor is not a bot, or whose
// owner is not the bot's (ADR-0362 decision 1).
var ErrNotDelegable = errorx.New(errorx.KindInvalidArgument,
	"identity: a bot's token is acted by a bot and owned by the bot's owner")

// errNoBotOwners is an issuer built without [WithBotOwners] asked for
// a bot under an organization.
var errNoBotOwners = errorx.New(errorx.KindFailedPrecondition,
	"identity: the issuer reads no bot owners")

// errNoPlacedBots is an issuer built without [WithPlacedBots] asked for
// a declared bot.
var errNoPlacedBots = errorx.New(errorx.KindUnavailable, "identity: no declaration of a bot is read here")

// IssueDelegation answers a bot's token (ADR-0362 decision 2): `sub`
// the owner, `act` the bot, bound to the key d names, and `org` the
// organization the bot is under, none for a bot under the root owner.
// An owner that is not the bot's is [ErrNotDelegable].
//
// The caller decides the audience, as for [Issuer.IssueDelegated], and
// the issuer checks only that there is one. A bot's token is for an
// app's deployment as often as for one of [Audiences], and which
// deployments a bot may hold a token for is its declaration's, which
// the issuer does not read: the exchange checks the audience against
// the registered deployments its declaration names, or garam's own
// (ADR-0382), before it asks.
func (i *Issuer) IssueDelegation(ctx context.Context, d Delegation) (Exchanged, error) {
	if !isGRNOf(d.Bot, "bot") {
		return Exchanged{}, ErrNotDelegable
	}
	if err := i.checkOwner(ctx, d); err != nil {
		return Exchanged{}, err
	}
	if err := i.checkRun(ctx, d); err != nil {
		return Exchanged{}, err
	}
	jti, err := newJTI()
	if err != nil {
		return Exchanged{}, err
	}
	token, err := i.key.SignDelegation(signer.Delegation{
		Issuer:        i.issuer,
		Subject:       d.Owner.String(),
		Audience:      d.Audience,
		IssuedAt:      i.now(),
		Lifetime:      d.Lifetime,
		JTI:           jti,
		ClientID:      d.ClientID,
		SessionID:     d.SessionID,
		Org:           organizationOf(d.Bot),
		Scope:         d.Scope,
		Actor:         d.Bot.String(),
		PriorActor:    d.PriorActor,
		KeyThumbprint: d.KeyThumbprint,
		Errand:        d.Errand,
		Run:           d.Run,
		BotRun:        d.BotRun,
	})
	if err != nil {
		return Exchanged{}, err
	}
	return Exchanged{Token: token, Type: dpop.TokenType, ExpiresIn: int(d.Lifetime / time.Second)}, nil
}

// checkOwner answers [ErrNotDelegable] unless d's owner owns its bot
// (ADR-0362 decision 1), as the path the token is asked by reads it:
// a cluster's by [Issuer.DeclaredOwner] and a session's by
// [Issuer.RegisteredOwner].
func (i *Issuer) checkOwner(ctx context.Context, d Delegation) error {
	owns, err := i.ownerBy(ctx, d.Bot, d.ClientID, d.SessionID)
	if err != nil {
		return err
	}
	return refuseUnless(owns == d.Owner)
}

// ownerBy answers bot's owner as the device clientID with the session
// sessionID, empty for a cluster's, may act for it. One identifier
// names one bot, and the two paths never read each other's records: a
// cluster's token is never a person's, and a session's never an
// organization's.
func (i *Issuer) ownerBy(ctx context.Context, bot grn.GRN, clientID, sessionID string) (grn.GRN, error) {
	if sessionID != "" {
		return i.RegisteredOwner(ctx, bot)
	}
	device, err := grn.Parse(clientID)
	if err != nil {
		return grn.GRN{}, ErrNotDelegable
	}
	return i.DeclaredOwner(ctx, device, bot)
}

// RegisteredOwner answers the person who owns a bot (ADR-0362 decision
// 1) that is switched on (decision 9):
//   - a bot under the root owner is the person's its record names;
//   - a bot under an organization is the member's who registered it
//     there, while the registration is active and they are still a
//     member.
//
// A bot no person holds, a registered bot that is not active, is the
// record of another organization or whose registrant left or is
// suspended, and a GRN that is no bot's are [ErrNotDelegable]. A bot
// switched off is [ErrBotSwitchedOff].
func (i *Issuer) RegisteredOwner(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	if !isGRNOf(bot, "bot") {
		return grn.GRN{}, ErrNotDelegable
	}
	if i.botOwners == nil {
		return grn.GRN{}, errNoBotOwners
	}
	return i.botOwners.registeredAndOn(ctx, bot)
}

// Standing is [Issuer.RegisteredOwner]'s judgement for a caller that
// issues nothing, so it holds where no issuer is configured.
type Standing struct{ owners botOwners }

// NewStanding answers a [Standing] reading the records
// [WithBotOwners] takes.
func NewStanding(registrations Registrations, members Members, records BotRecords) *Standing {
	return &Standing{botOwners{registrations: registrations, members: members, records: records}}
}

// RegisteredOwner answers as [Issuer.RegisteredOwner] does.
func (s *Standing) RegisteredOwner(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	if !isGRNOf(bot, "bot") {
		return grn.GRN{}, ErrNotDelegable
	}
	return s.owners.registeredAndOn(ctx, bot)
}

// registeredAndOn is the person who owns bot, where it is switched on.
func (o *botOwners) registeredAndOn(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	owner, err := o.registeredOwner(ctx, bot)
	if err != nil {
		return grn.GRN{}, err
	}
	if err := o.refuseErasing(ctx, bot); err != nil {
		return grn.GRN{}, err
	}
	if err := o.refuseSwitchedOff(ctx, bot); err != nil {
		return grn.GRN{}, err
	}
	return owner, nil
}

// refuseErasing answers [pgxerr.ErrOrgDeleting] for a bot of an
// organization being erased (ADR-0467 decision 15).
func (o *botOwners) refuseErasing(ctx context.Context, bot grn.GRN) error {
	if bot.Organization == grn.RootOwner {
		return nil
	}
	erasing, err := o.members.Erasing(ctx, grn.Org(bot.Organization))
	if err == nil && erasing {
		err = pgxerr.ErrOrgDeleting
	}
	return err
}

// DeclaredOwner answers the organization a declared bot is of (ADR-0362
// decision 1), where the bot is switched on (decision 9) and its live
// declaration is placed on device. Any other bot is [ErrNotDelegable],
// and one switched off is [ErrBotSwitchedOff].
func (i *Issuer) DeclaredOwner(ctx context.Context, device, bot grn.GRN) (grn.GRN, error) {
	owner, place, err := i.declared(ctx, bot)
	if err != nil {
		return grn.GRN{}, err
	}
	if place != device {
		return grn.GRN{}, ErrNotDelegable
	}
	return owner, nil
}

// declared answers the organization of a declared bot switched on, and
// the instance it is placed on.
func (i *Issuer) declared(ctx context.Context, bot grn.GRN) (owner, place grn.GRN, err error) {
	if !isGRNOf(bot, "bot") || bot.Organization == grn.RootOwner {
		return grn.GRN{}, grn.GRN{}, ErrNotDelegable
	}
	if i.botOwners == nil {
		return grn.GRN{}, grn.GRN{}, errNoBotOwners
	}
	if i.placed == nil {
		return grn.GRN{}, grn.GRN{}, errNoPlacedBots
	}
	place, err = i.placed.BotPlace(ctx, bot)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return grn.GRN{}, grn.GRN{}, ErrNotDelegable
	}
	if err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	if err := i.botOwners.refuseErasing(ctx, bot); err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	if err := i.botOwners.refuseSwitchedOff(ctx, bot); err != nil {
		return grn.GRN{}, grn.GRN{}, err
	}
	return grn.Org(bot.Organization), place, nil
}

// refuseSwitchedOff answers [ErrBotSwitchedOff] for a bot switched off.
func (o *botOwners) refuseSwitchedOff(ctx context.Context, bot grn.GRN) error {
	off, err := o.records.SwitchedOff(ctx, grn.Org(bot.Organization), bot)
	if err != nil {
		return err
	}
	if off {
		return ErrBotSwitchedOff
	}
	return nil
}

// registeredOwner reads bot's owner from its record, as
// [Issuer.RegisteredOwner] says.
func (o *botOwners) registeredOwner(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	if bot.Organization == grn.RootOwner {
		personal, err := o.records.GetPersonal(ctx, bot)
		switch {
		case errors.Is(err, botrecord.ErrBotNotFound):
			return grn.GRN{}, ErrNotDelegable
		case err != nil:
			return grn.GRN{}, err
		}
		return personal.Owner, nil
	}
	organization := grn.Org(bot.Organization)
	registered, err := o.registrations.Get(ctx, bot)
	switch {
	case errors.Is(err, registration.ErrBotNotFound):
		return grn.GRN{}, ErrNotDelegable
	case err != nil:
		return grn.GRN{}, err
	case registered.State != registration.StateActive || registered.Organization != organization ||
		!isGRNOf(registered.Owner, "user"):
		return grn.GRN{}, ErrNotDelegable
	}
	member, err := o.members.GetMember(ctx, organization, registered.Owner)
	switch {
	case errors.Is(err, org.ErrMemberNotFound):
		return grn.GRN{}, ErrNotDelegable
	case err != nil:
		return grn.GRN{}, err
	case member.SuspendedAt != nil:
		// A suspended member's access is set aside (ADR-0366), and the
		// bots they registered with it.
		return grn.GRN{}, ErrNotDelegable
	}
	return registered.Owner, nil
}

// refuseUnless answers [ErrNotDelegable] where owned is false.
func refuseUnless(owned bool) error {
	if owned {
		return nil
	}
	return ErrNotDelegable
}

// isGRNOf reports whether g is a valid GRN of the iam type serviceType
// with no locator.
func isGRNOf(g grn.GRN, serviceType string) bool {
	return g.Validate() == nil && g.Service == "iam" && g.ServiceType == serviceType && g.Locator == ""
}
