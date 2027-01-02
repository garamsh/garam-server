// Package registration owns the personal bots registered with an
// organization and the mail the organization's members send them
// (ADR-0251).
//
// A registration is a handshake: the bot's owner asks with the bot's
// SOUL and an administrator accepts (garam ADR-0335). The organization
// never starts one. Only the bot's SOUL crosses, and both sides can
// read it before the registration is active. The bot runs on its
// owner's PC. The bot is a
// principal of its own in the organization. Its owner is a member, and
// their leaving ends the registration (ADR-0393 decision 7).
package registration

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/naming"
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
	// ErrMemberNotFound refuses a registration of a person the
	// organization does not hold as a member.
	ErrMemberNotFound = errorx.New(errorx.KindNotFound, "member not found")
	// ErrNotActive refuses mail to a registration that is not active.
	ErrNotActive = errorx.New(errorx.KindFailedPrecondition, "the registration is not active")
	// ErrWrongState refuses a step the registration's state does not
	// allow: approving what is not requested, revising the SOUL of
	// what is not requested, or changing an ended one.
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
	// ErrOwnMail refuses mail of a bot to itself.
	ErrOwnMail = errorx.NewWithCode(errorx.KindInvalidArgument, "message.self", "a message goes to someone else", nil)
	// ErrAnswered refuses a second reply to one piece of mail.
	ErrAnswered = errorx.New(errorx.KindAlreadyExists, "the mail is answered already")
)

// State is how far a registration has come.
type State string

const (
	// StateRequested is an owner's request an administrator has not
	// answered.
	StateRequested State = "requested"
	// StateActive is a bot the organization may mail.
	StateActive State = "active"
	// StateEnded is a registration that was refused, withdrawn or
	// ended. Its record and its mail stay with the
	// organization.
	StateEnded State = "ended"
)

// Isolation is how well a registered bot is kept apart from what else
// runs where it does. It is shown to the organization and refuses
// nothing.
type Isolation string

const (
	IsolationIsolated Isolation = "isolated"
	IsolationOnThisPC Isolation = "on_this_pc"
)

// AI is which AI runs a registered bot, as its owner's PC told it.
// It is text to show: garam cannot check it and decides nothing by it.
type AI struct {
	// Engine is named as a declaration names a harness. Company and
	// Model are empty where the PC did not tell them.
	Engine  string
	Company string
	Model   string
}

// ToldAI is an AI with when garam was told it, by garam's clock.
type ToldAI struct {
	AI
	At time.Time
}

// The most characters each part of an AI holds.
const (
	MaxEngine  = 64
	MaxCompany = 64
	MaxModel   = 128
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
	Isolation Isolation
	// SoulVersion is the version of its SOUL, which Store.Soul reads, and
	// 0 for a registration of before that has none.
	SoulVersion int
	CreatedAt   time.Time
	// DecidedAt and EndedAt are the zero time until the registration
	// is active and until it ends.
	DecidedAt time.Time
	EndedAt   time.Time
	// TraceFullAt is when the bot's access record first refused an
	// entry for being full, and the zero time if it never did.
	TraceFullAt time.Time
	// PlaceChangedAt is when Isolation last changed while the
	// registration was active, and the zero time if never.
	PlaceChangedAt time.Time
	// AI is nil until the owner's PC tells it.
	AI *ToldAI
	// Look is how the owner's PC draws the bot, zero until it tells it.
	Look botlook.Look
	// Seat is the address of the seat the bot is in, or was in last, and
	// Job what that is for.
	Seat string
	Job  string
}

// Soul is what a registered bot is told to be and do, and its version.
// It is the zero Soul for a registration of before that has none.
type Soul struct {
	Text    string
	Version int
}

// Offer is what an owner puts forward: a bot's name, SOUL and how it
// is isolated on the owner's PC.
type Offer struct {
	Name      string
	Soul      string
	Isolation Isolation
}

// ColumnMail is what a sealed body of mail is bound to, with a bot and
// at a seat alike, which the stores that write it and the resealing name.
const ColumnMail = "mail.body"

// ColumnInstructions is what the sealed text of what a bot is told is
// bound to, in a registration and in a seat's terms alike, since the
// database copies it from the one to the other.
const ColumnInstructions = "bot.instructions"

// Direction is which way a piece of mail went.
type Direction string

const (
	// DirectionIn is mail a member or another bot sent the bot.
	DirectionIn Direction = "in"
	// DirectionOut is a reply the bot sent back to a member. A reply to
	// a bot is mail for that bot, in DirectionIn.
	DirectionOut Direction = "out"
)

// Mail is one message a bot holds or a reply it wrote. The bot is
// registered with an organization or declared on one of its clusters
// (ADR-0388).
type Mail struct {
	ID  string
	Bot grn.GRN
	// Person is the member who wrote it, or whom it answers; for mail
	// another bot wrote, that bot.
	Person    grn.GRN
	Direction Direction
	Body      string
	InReplyTo string
	CreatedAt time.Time
	// Outside is whether outside words are in it, true where garam
	// cannot tell.
	Outside bool
}

// Store keeps the registrations and their mail.
type Store interface {
	// Request records the owner's offer as requested. The owner must be
	// a member of org. Past the bounds it is ErrTooManyRegistrations.
	Request(ctx context.Context, org, owner grn.GRN, offer Offer) (Bot, error)
	// ReviseSoul replaces the SOUL of a requested bot and raises its
	// version. A bot that is not requested is ErrWrongState. Who may is
	// the policy's to decide, not the store's (ADR-0351).
	ReviseSoul(ctx context.Context, bot grn.GRN, soul string) (Bot, error)
	// Approve makes the requested bot active, if its SOUL is still the
	// version the approver read: a later one is ErrSoulChanged.
	Approve(ctx context.Context, bot grn.GRN, soulVersion int) (Bot, error)
	// SetIsolation records how the bot is isolated. An ended
	// registration is ErrWrongState.
	SetIsolation(ctx context.Context, bot grn.GRN, isolation Isolation) (Bot, error)
	// SetAI records which AI runs the bot, in place of what was told
	// before. An ended registration is ErrWrongState.
	SetAI(ctx context.Context, bot grn.GRN, ai AI) (Bot, error)
	// SetLook records how the bot is drawn, in place of what was told
	// before. An ended registration is ErrWrongState.
	SetLook(ctx context.Context, bot grn.GRN, look botlook.Look) (Bot, error)
	// End ends the registration, whatever its state, and revokes its
	// credential; ending one that is ended changes nothing. The record,
	// its mail and its access record stay.
	End(ctx context.Context, bot grn.GRN) error
	// ListActive answers at most MaxListed active bots, oldest first.
	ListActive(ctx context.Context, org grn.GRN) ([]Bot, error)
	// ListAll answers at most MaxListed registrations of any state,
	// newest first.
	ListAll(ctx context.Context, org grn.GRN) ([]Bot, error)
	Get(ctx context.Context, bot grn.GRN) (*Bot, error)
	// Soul answers what the bot is told. One that does not open is an
	// error, and not one that says nothing.
	Soul(ctx context.Context, bot grn.GRN) (Soul, error)
	// InSeat answers the bot in the seat at an address, or
	// ErrBotNotFound.
	InSeat(ctx context.Context, seat grn.GRN) (grn.GRN, error)
	// MemoryOwner answers the person whose the memory of a bot is, which
	// no end of its registration changes, or ErrBotNotFound.
	MemoryOwner(ctx context.Context, bot grn.GRN) (grn.GRN, error)
	// Memories answers the bots whose memory is person's, in every
	// organization, by GRN.
	Memories(ctx context.Context, person grn.GRN) ([]Remembering, error)
	// Send stores mail from writer, a member or another bot of the
	// organization, to an active or declared bot, or refuses it with
	// ErrBotNotFound, ErrNotActive or ErrMailboxFull. It wakes nobody.
	// A bot's send is recorded in the transaction that stores it, for
	// the owner audit.OnBehalfOf marked ctx with (ADR-0106).
	Send(ctx context.Context, bot, writer grn.GRN, body string) (Mail, error)
	// Waiting answers the mail the bot has not taken, oldest first, after
	// the one f names.
	Waiting(ctx context.Context, bot grn.GRN, f listfilter.Filter) ([]Mail, error)
	// Take marks the bot's mail taken, once; taking it again changes
	// nothing.
	Take(ctx context.Context, bot grn.GRN, id string) error
	// Held answers one piece of mail the bot holds, taken or not, or
	// ErrMailNotFound.
	Held(ctx context.Context, bot grn.GRN, id string) (Mail, error)
	// Between answers what person and a bot wrote each other under any
	// of the names bots, the latest first.
	Between(ctx context.Context, bots []grn.GRN, person grn.GRN, f listfilter.Filter) ([]Mail, error)
	// LatestMail answers, by the bot's GRN, when person and each bot of
	// org last wrote each other.
	LatestMail(ctx context.Context, org, person grn.GRN) (map[string]time.Time, error)
	// Reply stores the bot's answer to mail it holds, once: a second is
	// ErrAnswered. An answer to a bot is stored as Send stores mail.
	Reply(ctx context.Context, bot grn.GRN, id, body string) (Mail, error)
	// Replies answers the replies sent to person, newest first, after
	// the one f names.
	Replies(ctx context.Context, person grn.GRN, f listfilter.Filter) ([]Mail, error)
	// IssueCredential keeps the hash of an active bot's credential.
	// The first is free; one issued while the bot holds another rotates
	// it: the old stops at once and an entry of target credential is
	// written to the bot's access record in the same transaction. A bot
	// not registered is ErrBotNotFound, one that is not active
	// ErrNotActive, and one rotated too often ErrTooManyRotations.
	IssueCredential(ctx context.Context, bot grn.GRN, hash string) error
	// Authenticate answers the active bot a credential's hash stands
	// for, or ErrCredentialInvalid.
	Authenticate(ctx context.Context, hash string) (grn.GRN, error)
	// RecordAccess stores an entry of who opened the bot's mailbox or
	// chat. A bot that is not active is ErrNotActive, and one whose
	// record is full ErrTraceFull.
	RecordAccess(ctx context.Context, bot grn.GRN, actor Actor, target Target, openedAt time.Time) (Access, error)
	// Accesses answers the entries of bot, newest first, after the one f
	// names. They are kept after the registration ends.
	Accesses(ctx context.Context, bot grn.GRN, f listfilter.Filter) ([]Access, error)
	// OrgAccesses answers the entries of every registered bot of org,
	// active or ended, newest first, after the one f names, each with its
	// bot's name (ADR-0282).
	OrgAccesses(ctx context.Context, org grn.GRN, f listfilter.Filter) ([]OrgAccess, error)
}

// Remembering is a bot whose memory is somebody's. Name is empty where its
// registration is gone.
type Remembering struct {
	Bot              grn.GRN
	Name             string
	Organization     grn.GRN
	OrganizationName string
}

// OrgAccess is one entry of the organization's access record: the entry
// and the name of the registered bot it opened.
type OrgAccess struct {
	Access
	BotName string
}

// IdentifierPrefix begins the identifier of every bot garam registers,
// and of no other bot.
const IdentifierPrefix = "reg-"

// NewBotGRN is the GRN garam gives a bot it registers in org.
func NewBotGRN(org grn.GRN, identifier string) grn.GRN {
	return grn.New(org.Identifier, ServiceType, identifier)
}

// ValidateName refuses a name that is empty, long or holds a character
// nobody sees.
func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > MaxName || strings.ContainsRune(name, 0) {
		return errorx.New(errorx.KindInvalidArgument, "a bot's name is 1 to 128 characters and holds no NUL character")
	}
	return naming.Check(name)
}

// ValidateSoul refuses a SOUL that is empty, long or holds a NUL.
func ValidateSoul(soul string) error {
	if strings.TrimSpace(soul) == "" || utf8.RuneCountInString(soul) > MaxSoul || strings.ContainsRune(soul, 0) {
		return errorx.New(errorx.KindInvalidArgument, "a SOUL is 1 to 65536 characters and holds no NUL character")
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

// ValidateAI refuses an AI with no engine, a part longer than it
// holds or one with a NUL.
func ValidateAI(a AI) error {
	for _, part := range []struct {
		value    string
		max      int
		optional bool
	}{{a.Engine, MaxEngine, false}, {a.Company, MaxCompany, true}, {a.Model, MaxModel, true}} {
		if part.value == "" && part.optional {
			continue
		}
		if strings.TrimSpace(part.value) == "" || utf8.RuneCountInString(part.value) > part.max ||
			strings.ContainsRune(part.value, 0) {
			return errorx.New(errorx.KindInvalidArgument,
				"an engine and a company are 1 to 64 characters, a model 1 to 128, and none holds a NUL character")
		}
	}
	return nil
}

// ValidateOffer refuses an offer with no name, no SOUL or an isolation
// unknown.
func ValidateOffer(o Offer) error {
	if err := ValidateName(o.Name); err != nil {
		return err
	}
	if err := ValidateSoul(o.Soul); err != nil {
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
