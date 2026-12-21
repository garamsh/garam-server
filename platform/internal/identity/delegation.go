package identity

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/org"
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
}

// botOwners holds the records [Issuer.IssueDelegation] reads a bot
// under an organization's owner from.
type botOwners struct {
	registrations Registrations
	members       Members
}

// WithBotOwners has the issuer read the owner of a bot under an
// organization from registrations and members (ADR-0362 decision 1).
// An issuer given none refuses every such bot.
func WithBotOwners(registrations Registrations, members Members) Option {
	return func(i *Issuer) { i.botOwners = &botOwners{registrations: registrations, members: members} }
}

// ErrNotDelegable is a delegation whose actor is not a bot, or whose
// owner is not the bot's (ADR-0362 decision 1).
var ErrNotDelegable = errorx.New(errorx.KindInvalidArgument,
	"identity: a bot's token is acted by a bot and owned by the bot's owner")

// errNoBotOwners is an issuer built without [WithBotOwners] asked for
// a bot under an organization.
var errNoBotOwners = errorx.New(errorx.KindFailedPrecondition,
	"identity: the issuer reads no bot owners")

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
// the registered deployments its declaration names before it asks.
func (i *Issuer) IssueDelegation(ctx context.Context, d Delegation) (Exchanged, error) {
	if !isGRNOf(d.Bot, "bot") {
		return Exchanged{}, ErrNotDelegable
	}
	if err := i.checkOwner(ctx, d.Owner, d.Bot); err != nil {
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
	})
	if err != nil {
		return Exchanged{}, err
	}
	return Exchanged{Token: token, ExpiresIn: int(d.Lifetime / time.Second)}, nil
}

// checkOwner answers [ErrNotDelegable] unless owner owns bot (ADR-0362
// decision 1). A bot under the root owner is a person's, and which
// person's is its record's, which the exchange reads. Any other bot's
// owner is [Issuer.OwnerOf]'s.
func (i *Issuer) checkOwner(ctx context.Context, owner, bot grn.GRN) error {
	if bot.Organization == grn.RootOwner {
		return refuseUnless(isGRNOf(owner, "user"))
	}
	owns, err := i.OwnerOf(ctx, bot)
	if err != nil {
		return err
	}
	return refuseUnless(owns == owner)
}

// OwnerOf answers the owner of a bot under an organization (ADR-0362
// decision 1): the member who registered it there, while the
// registration is active and they are still a member, or else, for a
// bot no member registered, the organization itself, whose declared
// bot it is. A registered bot that is not active, is the record of
// another organization or whose registrant left is [ErrNotDelegable],
// and so is a bot under the root owner, whose person only its own
// record names.
func (i *Issuer) OwnerOf(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	if !isGRNOf(bot, "bot") || bot.Organization == grn.RootOwner {
		return grn.GRN{}, ErrNotDelegable
	}
	if i.botOwners == nil {
		return grn.GRN{}, errNoBotOwners
	}
	organization := grn.Org(bot.Organization)
	registered, err := i.botOwners.registrations.Get(ctx, bot)
	switch {
	case errors.Is(err, registration.ErrBotNotFound):
		return organization, nil
	case err != nil:
		return grn.GRN{}, err
	case registered.State != registration.StateActive || registered.Organization != organization ||
		!isGRNOf(registered.Owner, "user"):
		return grn.GRN{}, ErrNotDelegable
	}
	_, err = i.botOwners.members.GetMember(ctx, organization, registered.Owner)
	switch {
	case errors.Is(err, org.ErrMemberNotFound):
		return grn.GRN{}, ErrNotDelegable
	case err != nil:
		return grn.GRN{}, err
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
