// Package mail is garam's sending of mail (ADR-0359): one Message to
// one address, handed to whatever Sender the deployment configured,
// and the addresses that bounced or reported garam's mail as spam,
// which nothing is sent to again. garam keeps no address in the clear:
// what it keeps is an address's Hash.
package mail

import (
	"crypto/sha256"
	"net/mail"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
)

// Message is one mail to one address, in plain text and in HTML, which
// a reader's mail program chooses between.
type Message struct {
	To      string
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

// ParseAddress reads s as one bare address, such as name@example.com,
// with no display name, and answers it as written less surrounding
// space.
func ParseAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxAddressLength {
		return "", ErrAddressInvalid
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return "", ErrAddressInvalid
	}
	return a.Address, nil
}

// HashOf answers the Hash of address. The domain is case-insensitive
// by rule and the local part is by every mail service garam is likely
// to meet, so the whole address is folded to lower case first.
func HashOf(address string) Hash {
	return sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(address))))
}
