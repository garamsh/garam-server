// Package registration owns the personal bots registered with an
// organization and the mail the organization's members send them
// (ADR-0251).
//
// A registration is a handshake: the bot's owner asks and an
// administrator accepts, or an administrator invites a member, the
// member answers with a bot's SOUL, and an administrator accepts. Only the bot's SOUL crosses, and both
// sides can read it before the registration is active. The bot is a
// principal of its own in the organization, and its owner is a member
// whose membership holds the registration.
package registration

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceType is the GRN service type of a registered bot, the one a
// bot of the organization carries (ADR-0203): `grn:<org>/iam/bot/<id>`.
const ServiceType = "bot"

// Bounds on what an owner sends and a member writes.
const (
	MaxName = 128
	MaxSoul = 65536
	MaxBody = 65536
	// MaxMail bounds one read of waiting mail, so a bot that was away
	// takes it in pages.
	MaxMail = 100
	// MaxOpen is how many registrations a member holds that are not
	// ended in one organization, and MaxRecords how many of any state,
	// so a member's ended ones do not pile up without end.
	MaxOpen    = 50
	MaxRecords = 200
	// MaxListed is how many registrations one listing of an
	// organization answers, and MaxWaiting how much mail a bot holds
	// before it takes it.
	MaxListed  = 1000
	MaxWaiting = 1000
)

// Sentinel errors.
var (
	ErrBotNotFound  = errorx.New(errorx.KindNotFound, "registered bot not found")
	ErrMailNotFound = errorx.New(errorx.KindNotFound, "mail not found")
	// ErrMemberNotFound refuses an invitation to a person the
	// organization does not hold as a member.
	ErrMemberNotFound = errorx.New(errorx.KindNotFound, "member not found")
	// ErrNotActive refuses mail to a registration that is not active.
	ErrNotActive = errorx.New(errorx.KindFailedPrecondition, "the registration is not active")
	// ErrWrongState refuses a step the registration's state does not
	// allow: approving what is not requested, answering what is not
	// invited, or changing an ended one.
	ErrWrongState = errorx.New(errorx.KindFailedPrecondition, "the registration is not in a state that allows this")
	// ErrSoulChanged refuses an approval of a SOUL that was revised
	// after the approver read it.
	ErrSoulChanged = errorx.New(errorx.KindAborted, "the SOUL was revised; read it again")
	// ErrTooManyRegistrations refuses a member's registration past the
	// bounds above.
	ErrTooManyRegistrations = errorx.New(errorx.KindResourceExhausted, "the member holds as many registrations as one organization allows")
	// ErrMailboxFull refuses mail to a bot that holds as much as it
	// may before it takes some.
	ErrMailboxFull = errorx.New(errorx.KindResourceExhausted, "the bot holds as much mail as it may before it takes some")
	// ErrAnswered refuses a second reply to one piece of mail.
	ErrAnswered = errorx.New(errorx.KindAlreadyExists, "the mail is answered already")
)

// State is how far a registration has come.
type State string

const (
	// StateRequested is an owner's request an administrator has not
	// answered.
	StateRequested State = "requested"
	// StateInvited is an administrator's invitation its member has not
	// answered with a bot.
	StateInvited State = "invited"
	// StateActive is a bot the organization may mail.
	StateActive State = "active"
	// StateEnded is a registration that was refused, withdrawn,
	// declined or ended. Its record and its mail stay with the
	// organization.
	StateEnded State = "ended"
)

// Starter is who began a registration.
type Starter string

const (
	StartedByOwner        Starter = "owner"
	StartedByOrganization Starter = "organization"
)

// RunsOn is where a registered bot runs, which tells the organization
// who can open it.
type RunsOn string

const (
	// RunsOnMemberPC is a bot on its owner's PC, which the PC's owner
	// and their personal bots can open.
	RunsOnMemberPC RunsOn = "member_pc"
	// RunsOnCluster is a bot on a cluster, which only the
	// organization's administrators can enter.
	RunsOnCluster RunsOn = "cluster"
)

// Isolation is how well a registered bot is kept apart from what else
// runs where it does. It is shown to the organization and refuses
// nothing.
type Isolation string

const (
	IsolationIsolated Isolation = "isolated"
	IsolationOnThisPC Isolation = "on_this_pc"
)

// Bot is a personal bot registered, or being registered, with an
// organization. Every field is persisted and the type holds no
// invariant over them, so it is a data carrier (ADR-0069).
type Bot struct {
	GRN          grn.GRN
	Organization grn.GRN
	Owner        grn.GRN
	// OwnerName is the owner's name, which the organization's screens
	// show beside the bot.
	OwnerName string
	Name      string
	State     State
	StartedBy Starter
	// RunsOn, Isolation, Soul and SoulVersion are empty or zero for an
	// invitation, which has no bot yet.
	RunsOn      RunsOn
	Isolation   Isolation
	Soul        string
	SoulVersion int
	CreatedAt   time.Time
	// DecidedAt and EndedAt are the zero time until the registration
	// is active and until it ends.
	DecidedAt time.Time
	EndedAt   time.Time
	// TraceFullAt is when the bot's access record first refused an
	// entry for being full, and the zero time if it never did.
	TraceFullAt time.Time
	// PlaceChangedAt is when RunsOn or Isolation last changed while
	// the registration was active, and the zero time if never.
	PlaceChangedAt time.Time
}

// Offer is what an owner puts forward: a bot's name, SOUL, where it
// runs and how it is isolated.
type Offer struct {
	Name      string
	Soul      string
	RunsOn    RunsOn
	Isolation Isolation
}

// Direction is which way a piece of mail went.
type Direction string

const (
	// DirectionIn is mail a member sent a registered bot.
	DirectionIn Direction = "in"
	// DirectionOut is a reply a registered bot sent back to a member.
	DirectionOut Direction = "out"
)

// Mail is one message between a member and a registered bot.
type Mail struct {
	ID        string
	Bot       grn.GRN
	Person    grn.GRN
	Direction Direction
	Body      string
	InReplyTo string
	CreatedAt time.Time
}

// Store keeps the registrations and their mail.
type Store interface {
	// Request records the owner's offer as requested. The owner must be
	// a member of org. Past the bounds it is ErrTooManyRegistrations.
	Request(ctx context.Context, org, owner grn.GRN, offer Offer) (Bot, error)
	// Invite records an invitation of owner, a member of org, to
	// register a bot called name. A person who is no member is
	// ErrMemberNotFound.
	Invite(ctx context.Context, org, owner grn.GRN, name string) (Bot, error)
	// ReviseSoul replaces the SOUL of owner's requested bot and raises
	// its version. A bot that is not requested is ErrWrongState.
	ReviseSoul(ctx context.Context, bot, owner grn.GRN, soul string) (Bot, error)
	// Approve makes the requested bot active, if its SOUL is still the
	// version the approver read: a later one is ErrSoulChanged.
	Approve(ctx context.Context, bot grn.GRN, soulVersion int) (Bot, error)
	// Answer is the owner's answer to an invitation: it attaches the
	// offer, SOUL included, and the registration becomes requested, so
	// an administrator accepts or refuses it with the SOUL in view. A
	// registration that is not an invitation is ErrWrongState.
	Answer(ctx context.Context, bot, owner grn.GRN, offer Offer) (Bot, error)
	// SetIsolation records how the owner's bot is isolated. An ended
	// registration is ErrWrongState.
	SetIsolation(ctx context.Context, bot, owner grn.GRN, isolation Isolation) (Bot, error)
	// SetRunsOn records where the owner's bot runs. While the
	// registration is requested a change raises the version an
	// administrator must name to accept it, so what is accepted is what
	// was read; once it is active a change is recorded in
	// PlaceChangedAt, shown to the organization and not asked again. An
	// ended registration is ErrWrongState.
	SetRunsOn(ctx context.Context, bot, owner grn.GRN, runsOn RunsOn) (Bot, error)
	// End ends the registration, whatever its state, and revokes its
	// credential; ending one that is ended changes nothing. The record,
	// its mail and its access record stay.
	End(ctx context.Context, bot grn.GRN) error
	// ListActive answers at most MaxListed active bots, oldest first.
	ListActive(ctx context.Context, org grn.GRN) ([]Bot, error)
	// ListAll answers at most MaxListed registrations of any state,
	// newest first; with owner set, only that member's.
	ListAll(ctx context.Context, org grn.GRN, owner *grn.GRN) ([]Bot, error)
	Get(ctx context.Context, bot grn.GRN) (*Bot, error)
	// Send stores mail from person to an active bot, or refuses it with
	// ErrNotActive or ErrMailboxFull.
	Send(ctx context.Context, bot, person grn.GRN, body string) (Mail, error)
	// Waiting answers the mail the bot has not taken, oldest first.
	Waiting(ctx context.Context, bot grn.GRN, max int) ([]Mail, error)
	// Take marks the bot's mail taken, once; taking it again changes
	// nothing.
	Take(ctx context.Context, bot grn.GRN, id string) error
	// Reply stores the bot's answer to mail it holds, once: a second is
	// ErrAnswered.
	Reply(ctx context.Context, bot grn.GRN, id, body string) (Mail, error)
	// Replies answers the replies sent to person that were stored before
	// the time given, newest first, so a caller reaches older ones by
	// asking again before the oldest it holds.
	Replies(ctx context.Context, person grn.GRN, before time.Time, max int) ([]Mail, error)
	// IssueCredential keeps the hash of owner's active bot's credential.
	// The first is free; one issued while the bot holds another rotates
	// it: the old stops at once and an entry of target credential is
	// written to the bot's access record in the same transaction. A bot
	// that is not owner's is ErrBotNotFound, one that is not active
	// ErrNotActive, and one rotated too often ErrTooManyRotations.
	IssueCredential(ctx context.Context, bot, owner grn.GRN, hash string) error
	// Authenticate answers the active bot a credential's hash stands
	// for, or ErrCredentialInvalid.
	Authenticate(ctx context.Context, hash string) (grn.GRN, error)
	// RecordAccess stores an entry of who opened the bot's mailbox or
	// chat. A bot that is not active is ErrNotActive, and one whose
	// record is full ErrTraceFull.
	RecordAccess(ctx context.Context, bot grn.GRN, actor Actor, target Target, openedAt time.Time) (Access, error)
	// Accesses answers at most max entries opened before the time given,
	// newest first, so a caller reaches older ones by asking again
	// before the oldest it holds. They are kept after the registration
	// ends.
	Accesses(ctx context.Context, bot grn.GRN, before time.Time, max int) ([]Access, error)
	// OrgAccesses answers at most max entries of every registered bot of
	// org, active or ended, opened before the time given, newest first,
	// each with its bot's name (ADR-0282).
	OrgAccesses(ctx context.Context, org grn.GRN, before time.Time, beforeID string, max int) ([]OrgAccess, error)
}

// OrgAccess is one entry of the organization's access record: the entry
// and the name of the registered bot it opened.
type OrgAccess struct {
	Access
	BotName string
}

// NewBotGRN is the GRN garam gives a bot it registers in org.
func NewBotGRN(org grn.GRN, identifier string) grn.GRN {
	return grn.New(org.Identifier, ServiceType, identifier)
}

// ValidateName refuses a name that is empty, long or holds a NUL.
func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsRune(name, 0) {
		return errorx.New(errorx.KindInvalidArgument, "a bot's name is 1 to 128 characters and holds no NUL character")
	}
	return nil
}

// ValidateSoul refuses a SOUL that is empty, long or holds a NUL.
func ValidateSoul(soul string) error {
	if strings.TrimSpace(soul) == "" || utf8.RuneCountInString(soul) > MaxSoul || strings.ContainsRune(soul, 0) {
		return errorx.New(errorx.KindInvalidArgument, "a SOUL is 1 to 65536 characters and holds no NUL character")
	}
	return nil
}

// ValidateRunsOn refuses a place that is neither a member's PC nor a
// cluster.
func ValidateRunsOn(r RunsOn) error {
	if r != RunsOnMemberPC && r != RunsOnCluster {
		return errorx.New(errorx.KindInvalidArgument, "a bot runs on a member_pc or a cluster")
	}
	return nil
}

// ValidateIsolation refuses a value that is neither isolated nor on
// this PC. It is the only thing about isolation that is refused.
func ValidateIsolation(i Isolation) error {
	if i != IsolationIsolated && i != IsolationOnThisPC {
		return errorx.New(errorx.KindInvalidArgument, "isolation is isolated or on_this_pc")
	}
	return nil
}

// ValidateOffer refuses an offer with no name, no SOUL, a place that
// is not a member's PC or a cluster, or an isolation unknown.
func ValidateOffer(o Offer) error {
	if err := ValidateName(o.Name); err != nil {
		return err
	}
	if err := ValidateSoul(o.Soul); err != nil {
		return err
	}
	if err := ValidateRunsOn(o.RunsOn); err != nil {
		return err
	}
	return ValidateIsolation(o.Isolation)
}

// ValidateBody refuses mail with no text or more than a message holds.
func ValidateBody(body string) error {
	if strings.TrimSpace(body) == "" || utf8.RuneCountInString(body) > MaxBody || strings.ContainsRune(body, 0) {
		return errorx.New(errorx.KindInvalidArgument, "mail is 1 to 65536 characters and holds no NUL character")
	}
	return nil
}
