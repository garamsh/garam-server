// Package directmessage keeps the messages two of an organization send
// each other one at a time, which only those two read (garam ADR-0498).
// A body is sealed under the organization's key, and no error, record or
// log of this package carries one.
package directmessage

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// ColumnBody names where a body is kept, which it is sealed for.
	ColumnBody = "direct_messages.body"
	// MaxBody is the most bytes of UTF-8 a body holds.
	MaxBody = 32 * 1024
	// MaxPage is the most messages of a conversation one page holds.
	MaxPage = 50
	// HourlyLimit is how many messages to people a person sends in an
	// hour (ADR-0498 decision 14).
	HourlyLimit = 120
)

// Sentinel errors.
var (
	ErrSelf          = errorx.NewWithCode(errorx.KindInvalidArgument, "message.self", "a message goes to somebody else", nil)
	ErrRequestID     = errorx.NewWithCode(errorx.KindInvalidArgument, "message.request_id", "a request id is 1 to 128 letters, digits and ._~-", nil)
	ErrRequestReused = errorx.NewWithCode(errorx.KindAlreadyExists, "message.request_reused", "the request id names a message that says something else or goes to somebody else", nil)
	ErrBody          = errorx.New(errorx.KindInvalidArgument, "a message is 1 byte to 32 KiB of UTF-8")
	ErrNotFound      = errorx.New(errorx.KindNotFound, "no such recipient")
	ErrUnavailable   = errorx.NewWithCode(errorx.KindFailedPrecondition, "message.recipient_unavailable", "this one cannot be written to", nil)
	ErrLimit         = errorx.NewWithCode(errorx.KindResourceExhausted, "message.limit", "too many messages in the last hour", nil)
)

var requestID = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

// Draft is a message to be sent.
type Draft struct {
	RequestID string
	From, To  grn.GRN
	Body      string
	// Admit is set of a bot's send, which it counts against what reaches
	// someone, and refuses past that. A send made again is not counted.
	Admit func() error
}

// Validate refuses a draft that is none.
func (d Draft) Validate() error {
	switch {
	case d.From == d.To:
		return ErrSelf
	case !requestID.MatchString(d.RequestID):
		return ErrRequestID
	case d.Body == "" || len(d.Body) > MaxBody || !utf8.ValidString(d.Body):
		return ErrBody
	}
	return nil
}

// Message is one message as one of its two reads it.
type Message struct {
	ID        string
	From, To  string
	Body      string
	Outside   bool
	CreatedAt time.Time
}

// Other is where the other one of a conversation stands to whoever asks.
type Other struct {
	// Name is empty where there is none to show.
	Name string
	// Member says they are of the organization, and Suspended that they
	// are suspended in it.
	Member, Suspended bool
	// Deleted says they deleted their account.
	Deleted bool
	// Exchanged says the one who asks has a message with them.
	Exchanged bool
}

// Reachable reports whether a send to them is accepted as far as they go.
func (o Other) Reachable() bool { return o.Member && !o.Suspended && !o.Deleted }

// Link is what the rows of a reader's Inbox open: their conversation
// with who, in org.
func Link(org, who grn.GRN) string {
	return "grn:" + org.Identifier + "/iam/direct-message/" + who.ServiceType + "/" + who.Identifier
}

// IsLink reports whether link is a conversation's, which is no GRN of
// one thing.
func IsLink(link string) bool {
	part := strings.Split(link, "/")
	return len(part) == 5 && strings.HasPrefix(part[0], "grn:") && part[1] == "iam" && part[2] == "direct-message"
}

// Received is a message as its recipient's Inbox draws it.
type Received struct {
	Message
	Sender Other
}

// Store keeps the messages.
type Store interface {
	// Send keeps d in org and answers it, or the message already kept
	// under its request id. The recipient's Inbox gains a row, and the
	// sender's rows of the conversation are done.
	Send(ctx context.Context, org grn.GRN, d Draft) (Message, error)
	// SendToBot keeps d as mail of bot, which is at the address d.To,
	// and answers it likewise.
	SendToBot(ctx context.Context, org grn.GRN, d Draft, bot grn.GRN) (Message, error)
	// Latest answers, by their address, when me and each other one of a
	// message kept here last wrote.
	Latest(ctx context.Context, org, me grn.GRN) (map[string]time.Time, error)
	// Other answers where other stands in org to me.
	Other(ctx context.Context, org, me, other grn.GRN) (Other, error)
	// Conversation answers the messages between me and other, the latest
	// first, from before on.
	Conversation(ctx context.Context, org, me, other grn.GRN, f listfilter.Filter) ([]Message, error)
	// Received answers, by their id, those of ids that were sent to me.
	// One that does not open has no body.
	Received(ctx context.Context, org, me grn.GRN, ids []string) (map[string]Received, error)
}

// BodyAt is where the body of the message id of an organization is kept.
// It is bound to both ends, so that one given another recipient does not
// open.
func BodyAt(org string, id uuid.UUID, from, to string) sealedtext.Place {
	return sealedtext.Place{Org: org, ID: id, Column: ColumnBody, Row: from + " " + to}
}
