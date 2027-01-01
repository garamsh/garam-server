// Package message owns the durable queue a message reaches a bot
// through (ADR-0013).
//
// A message is fire-and-forget: nothing here pairs it with a reply,
// which arrives as a message of its own. The queue is a table, so any
// garam instance can hand any recipient's message to a reader and
// nothing about a recipient is held in a process.
package message

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"time"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnBody is what a sealed body is bound to, which the store that
// writes it and the resealing name alike.
const ColumnBody = "messages.body"

// Domain sentinel errors.
var (
	// ErrNoMessageReady is returned when a recipient has nothing a
	// reader may claim. Messages another reader holds are not ready
	// until its lease runs out.
	ErrNoMessageReady = errorx.New(errorx.KindNotFound, "no message ready")
	// ErrStaleClaim is returned when a claim no longer holds the message
	// it was handed. A lease that ran out is claimed by the next reader,
	// and the reader it replaced completes nothing.
	ErrStaleClaim = errorx.New(errorx.KindFailedPrecondition, "message claim is stale")
	// ErrNotRecipient refuses a caller acting on a queue that is not its
	// own. A message is claimed, renewed and completed by the recipient
	// it is addressed to and by nobody else.
	ErrNotRecipient = errorx.New(errorx.KindPermissionDenied, "caller is not the recipient")
	// ErrNoSuchMessage is returned when the caller has no message under
	// that identifier. A message another identity sent, one that never
	// existed, and one the sweep deleted are the same answer, so asking
	// teaches a caller nothing about the queue outside its own messages
	// (ADR-0055).
	ErrNoSuchMessage = errorx.New(errorx.KindNotFound, "no such message")
	// ErrUnsupportedTokenDeliveryContract refuses a durable submission
	// carrying no contract version, or one this release does not serve,
	// and names the one it does (ADR-0083, ADR-0100).
	ErrUnsupportedTokenDeliveryContract = errorx.New(errorx.KindInvalidArgument,
		"unsupported Garam-Contract-Version: a request presenting a bot access token is served under "+TokenDeliveryContractVersion)
	// ErrCreatedLater refuses a durable submission created after the
	// database's decision instant. Its sender's clock runs ahead of the
	// database's, which time resolves, so the refusal is not final
	// (ADR-0083).
	ErrCreatedLater = errorx.New(errorx.KindOutOfRange, "createdAt is later than garam's clock")
	// ErrSubmissionExpired refuses a durable submission whose budget had
	// run out at the decision instant and whose key stores nothing. No
	// later attempt under that key stores one (ADR-0083).
	ErrSubmissionExpired = errorx.New(errorx.KindDeadlineExceeded,
		"createdAt is past the submission budget and nothing is stored under the key")
	// ErrKeyHoldsAnotherMessage refuses a durable submission whose key
	// already stores a message to another recipient or with another
	// body (ADR-0083).
	ErrKeyHoldsAnotherMessage = errorx.New(errorx.KindAlreadyExists,
		"the idempotency key already stores a different message")
	// ErrMailboxFull refuses a message to a declared bot where
	// MaxWaiting wait already. Nothing is stored, so the same key may
	// store it once the bot has taken some.
	ErrMailboxFull = errorx.New(errorx.KindResourceExhausted, "as many messages wait for the bot as may")
)

// ActionSend is the action a policy names to decide what one identity
// may send to another. The constant is declared here because this
// package defines sending; the policy service matches the string only.
const ActionSend = "iam:message.send"

const (
	// MaxBodyLength bounds a submission's body, in characters as the
	// submission schema's maxLength counts them (ADR-0034): well past
	// any plausible bot turn, small enough that the table's worst
	// case is arithmetic.
	MaxBodyLength = 65536
	// MaxWaiting is how many messages wait in one declared bot's
	// mailbox, as many as its mail (registration.MaxWaiting). A refusal
	// garam writes is stored past it.
	MaxWaiting = 1000
	// RetentionWindow is how long an undelivered message is kept before
	// the sweep deletes it whole (ADR-0034). It must exceed the retry
	// budget a sender operates under, because a deleted row cannot
	// suppress a retry — the budget is the senders', and the window
	// names it.
	RetentionWindow = 30 * 24 * time.Hour
	// SubmissionBudget is how long after its creation a durable submission
	// may still store a message (ADR-0083). It is part of
	// TokenDeliveryContractVersion rather than a setting, and sits well
	// inside RetentionWindow, so every message it admits outlives the last
	// retry that could duplicate it.
	SubmissionBudget = 7 * 24 * time.Hour
)

// TokenDeliveryContractVersion names the durable submission contract
// (ADR-0083, ADR-0100). Its route requires the version in the
// Garam-Contract-Version header and answers with it, and the caller's
// execution token travels in a header of its own.
const TokenDeliveryContractVersion = "durable-delivery.v2"

// ID identifies a stored message. ClaimID identifies one reader's hold
// on it; the two are never interchangeable.
type (
	ID      string
	ClaimID string
)

// Author is who wrote a message, which is what garam signs as its
// sender when it hands the message out (ADR-0101).
type Author string

const (
	// AuthorSender is a message the identity its listener authenticated
	// posted, which is every message but one kind.
	AuthorSender Author = "sender"
	// AuthorGaram is a message garam wrote itself: the refusal of a
	// cross-organization post, stored under the intended recipient's
	// identity (ADR-0035). No caller posted it, so garam signs it as its
	// own.
	AuthorGaram Author = "garam"
)

// Standing is where a message's sender stands to the recipient's
// organization, the mark garam puts on every message it hands out
// (ADR-0321). It says nothing of what the message asks: a recipient
// reads the body as material whatever the mark.
type Standing string

const (
	// StandingInOrg is a sender of the recipient's organization.
	StandingInOrg Standing = "in_org"
	// StandingOutOfOrg is a sender of another organization.
	StandingOutOfOrg Standing = "out_of_org"
	// StandingUnknown is a sender garam cannot vouch for.
	StandingUnknown Standing = "unknown"
)

// StandingOf marks a message from sender to recipient. verified says
// sender is the identity garam's listener authenticated for the post;
// a sender garam did not authenticate, or one that names nothing, is
// unknown whatever organization it names, so no stored field alone can
// earn a message the mark of the recipient's organization.
func StandingOf(sender, recipient grn.GRN, verified bool) Standing {
	if !verified || sender.Organization == "" || sender.Validate() != nil {
		return StandingUnknown
	}
	if sender.Organization == recipient.Organization {
		return StandingInOrg
	}
	return StandingOutOfOrg
}

// Standing is m's mark. Only a message its sender posted was
// authenticated as that sender; the one garam writes itself is stored
// under an identity nobody authenticated, so it is unknown.
func (m *Message) Standing() Standing {
	return StandingOf(m.Sender, m.Recipient, m.Author == AuthorSender)
}

// sent is the audit event the post of submitted writes beside what its
// key stores (ADR-0106). The parties are the submission's and the
// message is what the key stores, which a retry finds already there.
// garam's own refusal stands in for a crossing it refused, so its event
// is that send's, with the parties swapped back and no message: the
// one stored is the refusal, not what was sent.
func Sent(submitted, stored *Message) audit.Send {
	if submitted.Author == AuthorGaram {
		return audit.Refused(submitted.Recipient, submitted.Sender)
	}
	return audit.Authorized(submitted.Sender, submitted.Recipient, string(stored.ID), stored.CreatedAt)
}

// ParseAuthor reads an author. The set is closed, so anything else is a
// caller or a row this process does not understand.
func ParseAuthor(s string) (Author, error) {
	switch Author(s) {
	case AuthorSender, AuthorGaram:
		return Author(s), nil
	default:
		return "", errorx.New(errorx.KindInvalidArgument, "message: unknown author "+s)
	}
}

// Message is one message addressed to a recipient. The body is opaque:
// the queue carries it and never reads it. It is dropped at completion
// (ADR-0034), so a message read back after delivery carries none.
//
// Every field is persisted on the row and exported: the type holds no
// invariant over them once built, so it is a data carrier (ADR-0069).
type Message struct {
	ID             ID
	Recipient      grn.GRN
	Sender         grn.GRN
	IdempotencyKey string
	Body           string
	Author         Author
	// CreatedAt is when the queue stored the message, on the database's
	// clock — the one the retention sweep measures with — and the zero
	// time on a message not stored yet.
	CreatedAt time.Time
	// Attempts is how many times the message has been handed to a
	// reader, the hold the caller is reading it through included.
	// Delivery is at-least-once (ADR-0018), so this is what tells a first
	// delivery from a repeat; the count is bounded, and a message that
	// spends it is not handed out again.
	Attempts int
	// Traceparent is the W3C traceparent of the request the queue stored
	// the message under, which a reader's work on it continues (garam
	// ADR-0339), and empty where that request was in no trace. It is
	// telemetry: nothing is decided by it, and no signature covers it.
	Traceparent string
	// Outside is whether outside words are in it, true where garam
	// cannot tell.
	Outside bool
}

// New builds a message from what a sender supplied. The recipient is
// not checked against the bots garam knows: garam stores a message
// before it can route it and reports a routing failure back as a
// message (ADR-0013), so an unknown recipient is not a reason to refuse
// one.
func New(recipient, sender grn.GRN, idempotencyKey, body string) (*Message, error) {
	return newAuthored(recipient, sender, idempotencyKey, body, AuthorSender)
}

// newAuthored is New for a message whose author is given.
func newAuthored(recipient, sender grn.GRN, idempotencyKey, body string, author Author) (*Message, error) {
	if _, err := ParseAuthor(string(author)); err != nil {
		return nil, err
	}
	if err := recipient.Validate(); err != nil {
		return nil, errorx.Wrap(err, "message: recipient")
	}
	if err := sender.Validate(); err != nil {
		return nil, errorx.Wrap(err, "message: sender")
	}
	// The key scopes duplicate suppression to the sender, so an empty
	// one would collapse everything that sender ever sends into a single
	// stored message.
	if idempotencyKey == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "message: empty idempotency key")
	}
	// The bound is the schema's maxLength, counted the way it counts.
	if len([]rune(body)) > MaxBodyLength {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"message: body must be at most "+strconv.Itoa(MaxBodyLength)+" characters")
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	return &Message{
		ID:             id,
		Recipient:      recipient,
		Sender:         sender,
		IdempotencyKey: idempotencyKey,
		Body:           body,
		Author:         author,
	}, nil
}

// Claim is a message handed to one reader and the token that proves the
// reader still holds it. It expires: a reader that dies leaves the
// message claimable instead of stranded. It is a data carrier, its
// fields exported (ADR-0069).
type Claim struct {
	Message *Message
	ID      ClaimID
	// ClaimedAt is when the claim was taken, on the database's clock.
	// The lease ceiling is measured from it, and so is a hand-out's
	// signature (ADR-0101).
	ClaimedAt time.Time
	ExpiresAt time.Time
}

// State is how far a message has got, as its sender may observe it
// (ADR-0055). The four are exhaustive over a stored message: what is
// not one of them is a message that is no longer stored, which is
// ErrNoSuchMessage rather than a state.
type State string

const (
	// StatePending is a message waiting for a reader, or one whose last
	// claim lapsed and which will be handed out again.
	StatePending State = "pending"
	// StateClaimed is a message a reader holds under a lease that has
	// not run out.
	StateClaimed State = "claimed"
	// StateCompleted is a message a reader reported delivered.
	StateCompleted State = "completed"
	// StateExhausted is a message that has spent its attempts without
	// being completed, so the queue hands it out no further (ADR-0018).
	StateExhausted State = "exhausted"
)

// Status is what a sender may observe of a message it sent: what garam
// knows about it that the sender does not. It carries no body — the
// sender wrote it, and a completed message no longer has one
// (ADR-0034) — and no recipient or key, which were the submission's.
// The state is the store's to decide: the lease it rests on is measured
// where the queue measures every other one, so no process's clock
// decides whether a claim still stands. It is a data carrier, its
// fields exported (ADR-0069).
type Status struct {
	ID        ID
	State     State
	Attempts  int
	CreatedAt time.Time
}

// newID mints a message identifier. A message is a queue entry rather
// than a resource a policy names, so it carries an opaque identifier
// and no GRN.
func newID() (ID, error) {
	s, err := randomHex()
	if err != nil {
		return "", err
	}
	return ID(s), nil
}

// NewClaimID mints the token one claim is fenced by.
func NewClaimID() (ClaimID, error) {
	s, err := randomHex()
	if err != nil {
		return "", err
	}
	return ClaimID(s), nil
}

// randomHex returns sixteen random bytes, hex-encoded.
func randomHex() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errorx.Wrap(err, "message: random identifier")
	}
	return hex.EncodeToString(b[:]), nil
}

// Fence is what a bot's write presents to the bot execution fence
// (ADR-0080), as the transport authenticated it: the bot, the
// certificate its connection verified, and the hash of the execution
// token its request carries, nil where it carries none.
type Fence struct {
	Bot       grn.GRN
	Serial    string
	NotBefore time.Time
	NotAfter  time.Time
	TokenHash []byte
}
