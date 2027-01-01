// Package seat owns the seats an organization keeps for its members'
// bots (ADR-0393, garam ADR-0394).
//
// A seat is a place with an address. The organization asks a member for
// a bot for it, or a member applies with one, and it is filled when the
// member accepts and by nothing else. Its bot is a registration
// (internal/registration), which ends when the bot leaves, and the seat
// stays for the next one. A seat holds no right and no policy names it.
package seat

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ServiceType is the GRN type of a seat's address,
// `grn:<org>/iam/seat/<id>`.
const ServiceType = "seat"

// Bounds on what is written of a seat. Its name and instructions are its
// bot's name and SOUL, and are held to registration's.
const (
	MaxSeats = 1000
	// MaxApplications bounds the applications for a new seat that wait.
	MaxApplications = 1000

	MaxJob    = 128
	MaxAbout  = 200
	MaxTeams  = 50
	MaxPCID   = 64
	MaxPCName = 128
)

// Sentinel errors.
var (
	ErrNotFound        = errorx.New(errorx.KindNotFound, "seat not found")
	ErrRequestNotFound = errorx.New(errorx.KindNotFound, "request not found")
	// ErrChanged refuses a step on what is not as its caller read it:
	// other terms, another bot or PC, or a request that is over.
	ErrChanged = errorx.NewWithCode(errorx.KindAborted, "bot_seat.changed", "the seat changed since you read it; read it again", nil)
	// ErrState refuses a step the seat's state does not allow.
	ErrState = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot_seat.state", "the seat is not in a state that allows this", nil)
	// ErrMemberUnknown refuses to ask, or to name keeper, who is no
	// member of the organization.
	ErrMemberUnknown = errorx.NewWithCode(errorx.KindNotFound, "bot_seat.member_unknown", "no such member in the organization", nil)
	// ErrMemberSuspended refuses a step of a suspended member's, or with
	// one.
	ErrMemberSuspended = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot_seat.member_suspended", "the member is suspended", nil)
	// ErrNotOwner refuses what the owner of the bot in a seat does to
	// anybody else.
	ErrNotOwner = errorx.New(errorx.KindPermissionDenied, "the bot in the seat is not yours")
	// ErrTeamUnknown refuses a team that is none of the organization's.
	ErrTeamUnknown = errorx.New(errorx.KindInvalidArgument, "no such team in the organization")
	// ErrTooMany refuses another seat past MaxSeats.
	ErrTooMany = errorx.New(errorx.KindResourceExhausted, "the organization holds as many seats as it may")
	// ErrTooManyApplications refuses another application for a new seat
	// past MaxApplications.
	ErrTooManyApplications = errorx.New(errorx.KindResourceExhausted, "as many applications wait at the organization as may")
)

// Named is somebody or something and the name people know it by.
type Named struct {
	GRN  grn.GRN
	Name string
}

// Terms are what both sides of a seat agree to. Its bot is called Name
// and told Instructions, and Job is what it is for, which gives no
// right.
type Terms struct {
	Name         string
	Job          string
	Instructions string
}

// Version is one version of a seat's terms, which is never rewritten.
type Version struct {
	Terms
	Number int
	At     time.Time
	// By is who wrote it, read with the seat alone.
	By grn.GRN
	// Hidden says that Instructions were left out, since whoever reads
	// this applied and may not read them yet.
	Hidden bool
	// Unreadable says that Instructions were left out, since they do not
	// open.
	Unreadable bool
}

// PC is where a bot runs, by its owner's word. ID is drawn once by the
// desktop there, and Name is for people to read.
type PC struct {
	ID   string
	Name string
}

// Side is which side of a seat waits for the other's answer.
type Side string

const (
	// ByOrganization is a request to a member, an approved application
	// among them.
	ByOrganization Side = "organization"
	// ByMember is a member's application.
	ByMember Side = "member"
)

// Request is a live request or application. It is good once, and every
// answer names it.
type Request struct {
	ID      string
	By      Side
	Member  Named
	Version int
	At      time.Time
}

// Bot is the bot in a seat.
type Bot struct {
	GRN grn.GRN
	// Name is that of the terms it runs with, those of Accepted.
	Name      string
	Owner     Named
	AI        *registration.ToldAI
	Isolation registration.Isolation
	Accepted  int
	// Declined is the later version its owner declined while that is the
	// last, or 0.
	Declined int
	Since    time.Time
}

// Seat is a seat as its organization reads it. Every field is persisted
// and the type holds no invariant over them, so it is a data carrier
// (ADR-0069).
type Seat struct {
	GRN          grn.GRN
	Organization grn.GRN
	State        State
	// Last is the last version of its terms, whose instructions a list
	// leaves out.
	Last Version
	// InstructionsShown says whether every member may read the
	// instructions while the seat is open.
	InstructionsShown bool
	About             string
	// Keeper is the administrator who answers for the seat, nil where
	// none was named or who was is no member any more.
	Keeper *Named
	Teams  []Named
	// TeamsApart are the teams a filled seat or its bot is in and the
	// other is not.
	TeamsApart []Named
	Bot        *Bot
	Request    *Request
	CreatedAt  time.Time
}

// ShownTo says whether member may read the seat's instructions where the
// organization's administrators may (ADR-0393 decision 4): whom it asks,
// whose bot is in it, everybody while it is open and shows them, and who
// applied where it shows them or they wrote them.
func (s Seat) ShownTo(member grn.GRN) bool {
	switch {
	case s.Bot != nil:
		return s.Bot.Owner.GRN == member
	case s.Request == nil:
		return s.State == Open && s.InstructionsShown
	case s.Request.Member.GRN != member:
		return false
	}
	return s.Request.By == ByOrganization || s.InstructionsShown || s.Last.By == member
}

// Mine is a seat as the member it asks, who applied, or whose bot is or
// was in it reads it.
type Mine struct {
	Organization Named
	Seat         grn.GRN
	State        MyState
	// Last is the last version, and of a removed bot the one its owner
	// accepted.
	Last Version
	// Accepted is the version the bot runs with where that is not Last.
	Accepted *Version
	Declined int
	Keeper   *Named
	Teams    []Named
	Request  *Request
	// Bot is the zero GRN until one is in the seat.
	Bot grn.GRN
	// PC is nil until a PC said the bot runs on it.
	PC        *PC
	Since     time.Time
	RemovedAt time.Time
}

// MyState is what a seat is to a member.
type MyState string

const (
	MyAsked   MyState = "asked"
	MyApplied MyState = "applied"
	MyFilled  MyState = "filled"
	// MyRemoved is a bot that was taken out of its seat, for as long as
	// its registration is kept.
	MyRemoved MyState = "removed"
)

// Draft is a seat an administrator makes.
type Draft struct {
	Terms Terms
	About string
	Teams []grn.GRN
	// Keeper is whoever makes it where it is zero.
	Keeper            grn.GRN
	InstructionsShown bool
}

// Patch is what an administrator changes of a seat beside its terms.
// What is nil stays.
type Patch struct {
	About             *string
	Teams             *[]grn.GRN
	Keeper            *grn.GRN
	InstructionsShown *bool
}

// Acceptance is what a member accepts a request with.
type Acceptance struct {
	Version   int
	PC        PC
	Isolation registration.Isolation
	// AI is nil where the PC did not tell it.
	AI *registration.AI
	// May names the entries confirmed with the request that whoever
	// confirmed them may give now. The rest is left out.
	May []string
}

// ValidateTerms refuses terms past the bounds.
func ValidateTerms(t Terms) error {
	if err := registration.ValidateName(t.Name); err != nil {
		return err
	}
	if utf8.RuneCountInString(t.Job) > MaxJob {
		return errorx.New(errorx.KindInvalidArgument, "a seat's job holds at most 128 characters")
	}
	return registration.ValidateSoul(t.Instructions)
}

// ValidateAbout refuses an introduction past its bound. An empty one is
// none.
func ValidateAbout(about string) error {
	if utf8.RuneCountInString(about) > MaxAbout || strings.ContainsAny(about, "\n\r") {
		return errorx.New(errorx.KindInvalidArgument, "an introduction is one line of at most 200 characters")
	}
	return nil
}

// ValidateTeams refuses more teams than a seat is in.
func ValidateTeams(teams []grn.GRN) error {
	if len(teams) > MaxTeams {
		return errorx.New(errorx.KindInvalidArgument, "a seat is in at most 50 teams")
	}
	return nil
}

// ValidatePC refuses a PC past the bounds.
func ValidatePC(pc PC) error {
	if n := utf8.RuneCountInString(pc.ID); n == 0 || n > MaxPCID {
		return errorx.New(errorx.KindInvalidArgument, "a PC's identifier is 1 to 64 characters")
	}
	if n := utf8.RuneCountInString(pc.Name); n == 0 || n > MaxPCName {
		return errorx.New(errorx.KindInvalidArgument, "a PC's name is 1 to 128 characters")
	}
	return nil
}

// Cursor is where m stands in the list of a member's.
func (m Mine) Cursor() listfilter.Cursor {
	switch {
	case m.Request != nil:
		return listfilter.At(m.Request.At, m.Request.ID)
	case m.State == MyRemoved:
		return listfilter.At(m.RemovedAt, m.Bot.String())
	}
	return listfilter.At(m.Since, m.Bot.String())
}
