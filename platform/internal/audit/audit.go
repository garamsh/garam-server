// Package audit owns the record garam keeps of what it decided, held
// by garam rather than by either party it decided between (ADR-0106).
//
// It holds send events and machine credential events (ADR-0114).
// Change events are the membership and organization changes of
// ADR-0201. Decisions the policy service makes are its own record
// (ADR-0148).
package audit

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Decision is what garam decided about one send.
type Decision string

const (
	// DecisionAuthorized is a send garam admitted and stored.
	DecisionAuthorized Decision = "authorized"
	// DecisionRefused is a send garam did not deliver to its
	// recipient: a policy denied it, or the recipient's contact was not
	// public across the organization boundary (ADR-0321).
	DecisionRefused Decision = "refused"
)

// Send is one message send as garam decided it. It names the parties
// and the message and never carries a body, so the record outlives no
// content (ADR-0106). The fields are closed: an authorized send always
// names the message it stored, and a refused one never names one.
type Send struct {
	sender    grn.GRN
	recipient grn.GRN
	decision  Decision
	messageID string
	stored    time.Time
	// owner is the person or organization a bot sent for, zero where
	// the sender acted for itself (ADR-0374 decision 3).
	owner grn.GRN
	// within is set by Within.
	within grn.GRN
}

type ownerKey struct{}

// OnBehalfOf marks ctx as the context of a send a bot makes for owner,
// so the event written under it names the owner beside the bot.
func OnBehalfOf(ctx context.Context, owner grn.GRN) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// OwnerFrom answers the owner [OnBehalfOf] marked ctx with, zero where
// it marked none.
func OwnerFrom(ctx context.Context) grn.GRN {
	owner, _ := ctx.Value(ownerKey{}).(grn.GRN)
	return owner
}

// ForOwner is the send as sent for owner, the sender being the bot
// that acted for them.
func (s Send) ForOwner(owner grn.GRN) Send {
	s.owner = owner
	return s
}

// Owner is who the sender acted for, zero where it acted for itself.
func (s Send) Owner() grn.GRN { return s.owner }

// Authorized is the send from sender to recipient that stored the
// message id, which the queue stored at stored.
func Authorized(sender, recipient grn.GRN, messageID string, stored time.Time) Send {
	return Send{sender: sender, recipient: recipient, decision: DecisionAuthorized,
		messageID: messageID, stored: stored}
}

// Refused is the send from sender to recipient that reached no
// recipient.
func Refused(sender, recipient grn.GRN) Send {
	return Send{sender: sender, recipient: recipient, decision: DecisionRefused}
}

// Within records the send as one of the organization org, where the
// parties' own names do not say it, as a person's does not.
func (s Send) Within(org grn.GRN) Send {
	s.within = org
	return s
}

// Orgs answers the organizations the send is recorded under, the
// sender's and the recipient's.
func (s Send) Orgs() (sender, recipient grn.GRN) {
	if !s.within.IsZero() {
		return s.within, s.within
	}
	return grn.Org(s.sender.Organization), grn.Org(s.recipient.Organization)
}

// Sender is the identity that sent.
func (s Send) Sender() grn.GRN { return s.sender }

// Recipient is the identity the send was addressed to.
func (s Send) Recipient() grn.GRN { return s.recipient }

// Decision is what garam decided.
func (s Send) Decision() Decision { return s.decision }

// Message is the identifier of the message an authorized send stored
// and when the queue stored it; ok is false for a refused send.
func (s Send) Message() (id string, stored time.Time, ok bool) {
	return s.messageID, s.stored, s.decision == DecisionAuthorized
}
