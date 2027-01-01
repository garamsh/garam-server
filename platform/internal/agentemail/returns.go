package agentemail

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// Return is what the mail service says came back of one email it was
// handed.
type Return struct {
	// Keys are the IDs the email's tags may name it by, and ServiceID
	// the one the service answered as it took it.
	Keys      []uuid.UUID
	ServiceID string
	Kind      ReturnKind
	Addresses []string
}

// ParseReturn reads an SES event. ok is false for what is no return: a
// bounce that may pass, a delivery, or a message of another shape.
func ParseReturn(message []byte) (r Return, ok bool) {
	var e struct {
		NotificationType, EventType string
		Bounce                      *struct {
			BounceType        string
			BouncedRecipients []struct{ EmailAddress string }
		}
		Complaint *struct {
			ComplainedRecipients []struct{ EmailAddress string }
		}
		Mail struct {
			MessageID string `json:"messageId"`
			Tags      map[string][]string
		}
	}
	if json.Unmarshal(message, &e) != nil {
		return Return{}, false
	}
	kind := e.NotificationType
	if kind == "" {
		kind = e.EventType
	}
	switch {
	case kind == "Bounce" && e.Bounce != nil && e.Bounce.BounceType == "Permanent":
		r.Kind = ReturnBounce
		for _, one := range e.Bounce.BouncedRecipients {
			r.Addresses = append(r.Addresses, one.EmailAddress)
		}
	case kind == "Complaint" && e.Complaint != nil:
		r.Kind = ReturnComplaint
		for _, one := range e.Complaint.ComplainedRecipients {
			r.Addresses = append(r.Addresses, one.EmailAddress)
		}
	default:
		return Return{}, false
	}
	// The tag's name is the deployment's, so every tag that reads as an
	// ID is tried.
	for _, values := range e.Mail.Tags {
		for _, value := range values {
			if key, err := uuid.Parse(value); err == nil {
				r.Keys = append(r.Keys, key)
			}
		}
	}
	r.ServiceID = e.Mail.MessageID
	return r, true
}

// TakeEvent takes one event of the mail service. An error says to tell it
// again; one that is no return, or names nothing sent, is dropped.
func (o *Outbound) TakeEvent(ctx context.Context, message string) error {
	r, ok := ParseReturn([]byte(message))
	if !ok {
		return nil
	}
	taken, err := o.Standing.TakeReturn(ctx, r)
	if err != nil {
		return err
	}
	if o.Returned != nil {
		o.Returned(r.Kind, taken)
	}
	if !taken {
		// The log names no address (ADR-0476 decision 21).
		o.Logger.WarnContext(ctx, "a return that names nothing sent was dropped", slog.String("kind", string(r.Kind)))
	}
	return nil
}

// ErrStillSending says that a return came before the end of its handing
// over was recorded: the service is to tell it again.
var ErrStillSending = errors.New("the send a return names is still being handed over")

// StopThresholds are the counts at which an organization's sending stops.
type StopThresholds struct {
	// Returns is how many of the last ReturnsOver addresses written to
	// came back, and Reports how many of the last ReportsOver reported.
	Returns, Reports int
}

// The numbers an organization is stopped at (ADR-0476 decision 18), and
// those they are counted over. DefaultStopReturns and DefaultStopReports
// hold without a setting.
const (
	ReturnsOver        = 100
	ReportsOver        = 1000
	DefaultStopReturns = 5
	DefaultStopReports = 2
)

// Sending is where an organization's sending stands.
type Sending struct {
	Stopped              bool
	StoppedAt, ResumedAt time.Time
	// Returns and Reports are those counted towards a stop.
	Returns, Reports int
}

// Standing keeps what came back and which organizations are stopped.
type Standing interface {
	// TakeReturn records a return of a send: its addresses get no more
	// from the organization, and the organization is stopped where that
	// reaches a threshold. taken is false where no send or none of its
	// addresses is what r names. It answers ErrStillSending for a send
	// not yet settled.
	TakeReturn(ctx context.Context, r Return) (taken bool, err error)
	// RemoveReturn lets an organization write again to an address that
	// came back. One that reported stays: ErrRecipientReported.
	RemoveReturn(ctx context.Context, org grn.GRN, address string) error
	// Stop and Resume are for who runs the deployment.
	Stop(ctx context.Context, org grn.GRN) error
	Resume(ctx context.Context, org grn.GRN) error
	Status(ctx context.Context, org grn.GRN) (Sending, error)
}
