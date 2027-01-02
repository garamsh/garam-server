package agentemail

import (
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// SendState is where a send stands.
type SendState string

// The states of a send.
const (
	SendWaiting  SendState = "waiting"
	SendDelayed  SendState = "delayed"
	SendSending  SendState = "sending"
	SendSent     SendState = "sent"
	SendReturned SendState = "returned"
	SendRefused  SendState = "refused"
	SendLapsed   SendState = "lapsed"
	SendFailed   SendState = "failed"
	SendUnclear  SendState = "unclear"
	SendEnded    SendState = "ended"
)

// ReturnKind is how an email came back.
type ReturnKind string

// A bounce can be taken off by a person, a complaint by nobody.
const (
	ReturnBounce    ReturnKind = "bounce"
	ReturnComplaint ReturnKind = "complaint"
)

const (
	// MaxRecipients is the most addresses one send goes to.
	MaxRecipients = 10
	// MaxSubjectRunes, MaxTextBytes, MaxAttachments and MaxAddressRunes
	// bound a request, as the contract says.
	MaxSubjectRunes = 998
	MaxTextBytes    = 1 << 20
	MaxAttachments  = 20
	MaxAddressRunes = 320
	// MaxWaitingPerBot and MaxWaitingPerOrg are the most sends that wait
	// for a press at once.
	MaxWaitingPerBot = 100
	MaxWaitingPerOrg = 1000
	// MaxSendBytes is the most a send is with its attachments.
	MaxSendBytes = 10 << 20
	// LimitWindow is what the limits are counted over.
	LimitWindow = 24 * time.Hour
	// LapsesAfter is how long a send waits for a press.
	LapsesAfter = 7 * 24 * time.Hour
	// LookedWithin is how old the last look at a domain may be for a
	// send to go from it.
	LookedWithin = 3 * time.Hour
)

// The 400, 409 and 429 reasons of sending.
const (
	ReasonSendReused        = "email.send_reused"
	ReasonOff               = "email.off"
	ReasonSendingStopped    = "email.sending_stopped"
	ReasonRecipientReturned = "email.recipient_returned"
	ReasonRecipientReported = "email.recipient_reported"
	ReasonRecipientSelf     = "email.recipient_self"
	ReasonSendLimit         = "email.send_limit"
	ReasonSendState         = "email.send_state"
	ReasonSendChanged       = "email.send_changed"
	ReasonAttachment        = "email.attachment"
	ReasonTooLarge          = "email.too_large"
)

// Why a send is refused.
var (
	ErrSendReused = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonSendReused}, "this id names another email")
	ErrOff = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonOff}, "the bot's email is off")
	ErrNoFrom          = errorx.New(errorx.KindNotFound, "no such address of this bot")
	ErrFromDomainState = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonState}, "the address is not confirmed, or its domain is not connected")
	ErrSendingStopped = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonSendingStopped}, "the organization's sending is stopped")
	ErrRecipientReturned = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonRecipientReturned}, "an email came back from an address")
	ErrRecipientReported = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonRecipientReported}, "an address reported an email as spam")
	ErrRecipientSelf = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonRecipientSelf}, "an address forwards to this bot")
	ErrSendState = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonSendState}, "the send is not in a state this answers")
	ErrSendNotFound   = errorx.New(errorx.KindNotFound, "no such email of this bot")
	ErrNotResponsible = errorx.New(errorx.KindPermissionDenied,
		"a send is answered by who is responsible for the bot's email")
	ErrNoReplyTo   = errorx.New(errorx.KindInvalidArgument, "this send has no Reply-To to go to")
	ErrSendChanged = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonSendChanged}, "the send was changed since it was read")
	// ErrNoRoom is an email the organization has no storage for.
	ErrNoRoom     = errorx.New(errorx.KindFailedPrecondition, "the organization has no storage for the email")
	ErrAttachment = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonAttachment}, "an attachment is a page or a file of this organization")
	ErrTooLarge = errorx.NewWithReason(errorx.KindInvalidArgument,
		errorx.Reason{Code: ReasonTooLarge},
		"an email is to 10 addresses and of 10 MB, with a subject of 998 characters, a text of 1 MiB and 20 attachments at the most")
)

// SendLimited refuses a send past a limit, until RetryAfter.
type SendLimited struct{ RetryAfter time.Duration }

// Error says which refusal it is.
func (e *SendLimited) Error() string { return "past the limit of addresses for 24 hours" }

// Unwrap answers the reason a client branches on.
func (e *SendLimited) Unwrap() error {
	return errorx.NewWithReason(errorx.KindResourceExhausted,
		errorx.Reason{Code: ReasonSendLimit}, e.Error())
}

// SendLimits are the most addresses written to in LimitWindow. The
// deployment's has no value of its own.
type SendLimits struct{ Bot, Org, Deployment int }

// DefaultBotSendLimit and DefaultOrgSendLimit hold without a setting.
const (
	DefaultBotSendLimit = 50
	DefaultOrgSendLimit = 200
)

// Counted is what was counted in LimitWindow, and when room comes back.
type Counted struct {
	Bot, Org, Deployment int
	// BotFrees, OrgFrees and DeploymentFrees are how long until enough
	// of each leaves the window for this send.
	BotFrees, OrgFrees, DeploymentFrees time.Duration
}

// Within answers a SendLimited where n more addresses pass a limit.
func (l SendLimits) Within(c Counted, n int) error {
	var wait time.Duration
	over := false
	for _, of := range []struct {
		count, limit int
		frees        time.Duration
	}{{c.Bot, l.Bot, c.BotFrees}, {c.Org, l.Org, c.OrgFrees}, {c.Deployment, l.Deployment, c.DeploymentFrees}} {
		if of.count+n > of.limit {
			over, wait = true, max(wait, of.frees)
		}
	}
	if !over {
		return nil
	}
	return &SendLimited{RetryAfter: wait}
}

// SendFacts is what DecideSend reads of a bot and of where a send goes.
type SendFacts struct {
	On    bool
	Value Policy
	// Held says that the bot holds the address it goes from, and
	// Confirmed that mail of it may go out.
	Held, Confirmed bool
	Domain          State
	// Stale says that the domain was not looked at within LookedWithin,
	// so what its state says may no longer hold.
	Stale, Stopped bool
	// Returned is how an address it goes to came back, and Self whether
	// one forwards to the bot.
	Returned   []ReturnKind
	Self       bool
	SendLimits SendLimits
	Counted    Counted
}

// DecideSend answers the state a send begins in and why it waits, or why
// it is refused (ADR-0476 decision 14). A press asks it again with
// pressed, which leaves out the two answers of wait.
func DecideSend(f SendFacts, asking Asking, d Draft, pressed bool) (SendState, []WaitReason, error) {
	switch {
	case !f.On:
		return "", nil, ErrOff
	case !f.Held:
		return "", nil, ErrNoFrom
	case !f.Confirmed || (f.Domain != StateConnected && f.Domain != StateDoubted):
		return "", nil, ErrFromDomainState
	case f.Stopped:
		return "", nil, ErrSendingStopped
	}
	for _, kind := range f.Returned {
		if kind == ReturnComplaint {
			return "", nil, ErrRecipientReported
		}
	}
	if len(f.Returned) > 0 {
		return "", nil, ErrRecipientReturned
	}
	if f.Self {
		return "", nil, ErrRecipientSelf
	}
	if err := f.SendLimits.Within(f.Counted, len(d.To)); err != nil {
		return "", nil, err
	}
	if !pressed {
		if why := Judgment(f.Value, asking, d); len(why) > 0 {
			return SendWaiting, why, nil
		}
	}
	if f.Domain == StateDoubted || f.Stale {
		return SendDelayed, nil, nil
	}
	return SendSending, nil, nil
}
