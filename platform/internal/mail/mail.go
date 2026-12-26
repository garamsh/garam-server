// Package mail is garam's sending of mail (ADR-0359): one Message to
// one address, handed to whatever Sender the deployment configured,
// and the addresses that bounced or reported garam's mail as spam,
// which nothing is sent to again. garam keeps no address in the clear:
// what it keeps is an address's Hash.
package mail

import (
	"crypto/sha256"
	"log/slog"
	"net/mail"
	"strings"
	"unicode"

	"github.com/garamsh/garam/lib/errorx"
)

// Message is one mail to one address, in plain text and in HTML, which
// a reader's mail program chooses between.
type Message struct {
	To      Address
	Subject string
	Text    string
	HTML    string
}

// Hash is what garam keeps of an address: the SHA-256 of its
// normalized form, so the same mailbox written in another case is the
// same Hash. It keeps the address out of the database in readable
// form; it does not stop anyone guessing an address and comparing.
type Hash [sha256.Size]byte

// Cause is why an address is suppressed.
type Cause string

const (
	// CauseBounce is a permanent bounce: the address takes no mail.
	CauseBounce Cause = "bounce"
	// CauseComplaint is the recipient reporting garam's mail as spam.
	CauseComplaint Cause = "complaint"
)

// ReasonUnconfigured is the 409 reason of an address given where this
// garam sends no mail.
const ReasonUnconfigured = "mail_unconfigured"

// ErrUnconfigured refuses an address where this garam sends no mail:
// the invitation is handed over as a link.
var ErrUnconfigured = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonUnconfigured}, "this garam sends no mail; hand the invitation over as a link")

// ReasonSuppressed is the 409 reason of an address garam sends nothing
// to again.
const ReasonSuppressed = "mail_suppressed"

// ErrSuppressed refuses an address that bounced or reported garam's
// mail as spam. It never names the address.
var ErrSuppressed = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonSuppressed}, "mail to this address bounced or was reported as spam, so none is sent; hand the invitation over as a link")

// ReasonRateLimited is the 429 reason of an organization's mail past
// its bound.
const ReasonRateLimited = "mail_rate_limited"

// ErrRateLimited refuses an invitation mail an organization sends past
// its bound.
var ErrRateLimited = errorx.NewWithReason(errorx.KindResourceExhausted,
	errorx.Reason{Code: ReasonRateLimited}, "this organization has mailed as many invitations as it may for now")

// ReasonFailed is the 503 reason of a mail the service refused or
// could not be reached for.
const ReasonFailed = "mail_failed"

// ErrFailed says the mail service refused the mail or could not be
// reached, so no invitation stands.
var ErrFailed = errorx.NewWithReason(errorx.KindUnavailable,
	errorx.Reason{Code: ReasonFailed}, "the invitation mail could not be sent, so no invitation was made")

// ErrAddressInvalid refuses a value that is not one bare address. It
// never names the value.
var ErrAddressInvalid = errorx.New(errorx.KindInvalidArgument, "email must be one address, such as name@example.com")

// maxAddressLength is the longest address SMTP carries (RFC 5321's
// path less its angle brackets).
const maxAddressLength = 254

// Address is one address in the one form garam hashes, compares and mails
// to (garam ADR-0421 decision 4): ASCII, in small letters, with nothing
// round it. ParseAddress alone makes one. Every way the standard library
// renders a value renders this one as a mark, so a log line that meets
// it carries no address.
type Address struct{ mailbox string }

// redacted is what an Address renders as, in every form.
const redacted = "[address]"

func (Address) String() string               { return redacted }
func (Address) GoString() string             { return redacted }
func (Address) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (Address) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

// Mailbox answers the address itself, to hand to a mail service.
func (a Address) Mailbox() string { return a.mailbox }

// ParseAddress reads s as one bare address, such as name@example.com,
// with no display name. The spaces round it go and its letters are made
// small: the domain is case-insensitive by rule and the local part is by
// every mail service garam is likely to meet. One with a byte beyond
// ASCII is refused and never folded, since a letter that only looks like
// another would lead a mail to a mailbox that is not the one hashed.
func ParseAddress(s string) (Address, error) {
	s = strings.Trim(s, " \t\r\n")
	if s == "" || len(s) > maxAddressLength || strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII }) {
		return Address{}, ErrAddressInvalid
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return Address{}, ErrAddressInvalid
	}
	return Address{mailbox: strings.ToLower(s)}, nil
}

// HashOf answers the Hash of a.
func HashOf(a Address) Hash { return sha256.Sum256([]byte(a.mailbox)) }

// CountedAs answers the Hash the mails to a are counted by: that of a
// without what stands after a `+`, which many mail services deliver to
// one mailbox.
func CountedAs(a Address) Hash {
	at := strings.LastIndexByte(a.mailbox, '@')
	if plus := strings.IndexByte(a.mailbox[:max(at, 0)], '+'); plus > 0 {
		a.mailbox = a.mailbox[:plus] + a.mailbox[at:]
	}
	return HashOf(a)
}
