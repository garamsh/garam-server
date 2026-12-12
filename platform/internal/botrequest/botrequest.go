// Package botrequest owns the requests an organization makes of a
// person to create a bot for it (ADR-0257).
//
// The organization writes the SOUL it wants and names the person. The
// person reads it and accepts or refuses. Accepting creates the bot as
// an agent of the organization, which owns it and keeps it when the
// person leaves; it is not a registered bot, which a member hands over
// and takes back (ADR-0251).
package botrequest

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/agent"
)

// Bounds on what an administrator writes and on what waits.
const (
	MaxName = agent.NameMaxLength
	MaxSoul = 65536
	// MaxAsked is how many requests one person holds unanswered from one
	// organization, so an administrator cannot bury a member in asks.
	MaxAsked = 20
	// MaxListed is how many requests one listing answers.
	MaxListed = 1000
)

// Sentinel errors.
var (
	ErrRequestNotFound = errorx.New(errorx.KindNotFound, "bot request not found")
	// ErrMemberNotFound refuses a request to a person the organization
	// does not hold as a member.
	ErrMemberNotFound = errorx.New(errorx.KindNotFound, "member not found")
	// ErrNotAsked refuses an answer, or a withdrawal, of a request that
	// is no longer waiting.
	ErrNotAsked = errorx.New(errorx.KindFailedPrecondition, "the request is not waiting for an answer")
	// ErrTooManyAsked refuses a request to a person who holds as many
	// unanswered ones from the organization as they may.
	ErrTooManyAsked = errorx.New(errorx.KindResourceExhausted, "the person holds as many unanswered requests from this organization as one may")
)

// State is how far a request has come.
type State string

const (
	// StateAsked waits for the person.
	StateAsked State = "asked"
	// StateAccepted is a request whose bot exists.
	StateAccepted State = "accepted"
	// StateRefused is a request the person declined.
	StateRefused State = "refused"
	// StateWithdrawn is a request the organization took back.
	StateWithdrawn State = "withdrawn"
	// StateLapsed is a request nobody answered before it expired. It
	// is derived from the clock when the request is read and is never
	// stored; it neither counts toward the person's cap nor can be
	// answered.
	StateLapsed State = "lapsed"
)

// Request is an organization's ask of a person to create a bot. Every
// field is persisted and the type holds no invariant over them, so it
// is a data carrier (ADR-0069).
type Request struct {
	ID           string
	Organization grn.GRN
	Person       grn.GRN
	// PersonName and RequestedByName are what the organization's and
	// the person's screens show beside the request.
	PersonName      string
	RequestedBy     grn.GRN
	RequestedByName string
	// Name and Soul are what the organization asked for. The SOUL
	// never changes, so what the person accepts is what both read.
	Name  string
	Soul  string
	State State
	// Bot is the agent the acceptance created, the zero GRN until then.
	Bot       grn.GRN
	CreatedAt time.Time
	// ExpiresAt is when an unanswered request lapses.
	ExpiresAt time.Time
	// DecidedAt is the zero time while the request is asked.
	DecidedAt time.Time
}

// Store keeps the requests, and creates the bot an acceptance asks for
// in the transaction that records it.
type Store interface {
	// Ask records the request by requestedBy, a member of org, of
	// person, who must be a member too: a person who is not is
	// ErrMemberNotFound.
	Ask(ctx context.Context, org, requestedBy, person grn.GRN, name, soul string) (Request, error)
	// ListByOrg answers at most MaxListed requests of the organization
	// in every state, newest first.
	ListByOrg(ctx context.Context, org grn.GRN) ([]Request, error)
	// ListByPerson answers at most MaxListed requests made of the
	// person, in every state and every organization, newest first.
	ListByPerson(ctx context.Context, person grn.GRN) ([]Request, error)
	// Withdraw takes back a request of org that waits, or is
	// ErrNotAsked.
	Withdraw(ctx context.Context, org grn.GRN, id string) (Request, error)
	// Accept creates the bot for the request made of person and records
	// it as accepted, in one transaction. A request not made of the
	// person, or of an organization they have left, is not found; one
	// that no longer waits is ErrNotAsked.
	Accept(ctx context.Context, person grn.GRN, id string) (Request, error)
	// Refuse declines a request made of person that waits.
	Refuse(ctx context.Context, person grn.GRN, id string) (Request, error)
}

// ValidateName refuses a name that is not a valid agent name, which is
// what the bot is called.
func ValidateName(name string) error {
	_, err := agent.ParseName(name)
	return err
}

// ValidateSoul refuses a SOUL that is empty, long or holds a NUL.
func ValidateSoul(soul string) error {
	if strings.TrimSpace(soul) == "" || utf8.RuneCountInString(soul) > MaxSoul || strings.ContainsRune(soul, 0) || !utf8.ValidString(soul) {
		return errorx.New(errorx.KindInvalidArgument, "a SOUL is 1 to 65536 characters of text and holds no NUL character")
	}
	return nil
}
