// Package source is the port that gives garam an email as it came
// (ADR-0476 decision 5). Nothing outside an adapter names a service.
package source

import (
	"context"
	"io"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// MaxRaw is the most an email's raw text is read of.
const MaxRaw = 40 << 20

// Judged is what the source judged of an email by one check.
type Judged string

const (
	// NotKnown is the answer of a source that has none.
	NotKnown Judged = ""
	Passed   Judged = "pass"
	Failed   Judged = "fail"
)

// Asks is what the sender's domain asks to be done with an email that
// fails DMARC.
type Asks string

const (
	AsksNotKnown   Asks = ""
	AsksNone       Asks = "none"
	AsksQuarantine Asks = "quarantine"
	AsksReject     Asks = "reject"
)

// Taken is an email that waited, hidden from other takers for a time.
type Taken struct {
	// ID is the email's at the source. It is the same each time the
	// email is taken.
	ID string
	// To holds the addresses the email was really delivered to, the
	// envelope's and never the headers'.
	To         []string
	ReceivedAt time.Time
	Size       int64
	// Spam and Virus are Failed for an email found to be one.
	Spam, Virus, DMARC Judged
	Asks               Asks
	// Tries is how often it was taken, this take among them.
	Tries int
	// Receipt is the adapter's own of this take.
	Receipt string
}

var (
	// ErrNone says that no email waits.
	ErrNone = errorx.New(errorx.KindNotFound, "no email waits")
	// ErrTooLarge says that an email's raw text is past MaxRaw.
	ErrTooLarge = errorx.New(errorx.KindResourceExhausted, "the email is larger than garam reads")
)

// Source gives garam emails as they came.
type Source interface {
	// Take answers one email that waits and hides it from others for a
	// time, or ErrNone.
	Take(ctx context.Context) (Taken, error)
	// Open reads the raw text of a taken email.
	Open(ctx context.Context, t Taken) (io.ReadCloser, error)
	// Later hides a taken email for after from now, and then it comes
	// again.
	Later(ctx context.Context, t Taken, after time.Duration) error
	// Done deletes the raw text and what announced it. An email that is
	// gone already is done.
	Done(ctx context.Context, t Taken) error
}
