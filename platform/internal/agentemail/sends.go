package agentemail

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Asked is what a request says of a send, as it was written: garam keeps
// a digest of it, by which the same request is known again.
type Asked struct {
	// ID is the caller's, counted for the bot.
	ID uuid.UUID `json:"id"`
	// From is the ID of one of the bot's addresses.
	From    uuid.UUID `json:"from"`
	To      []string  `json:"to"`
	Subject string    `json:"subject"`
	Text    string    `json:"text"`
	// Answers is the email it answers, or zero.
	Answers uuid.UUID `json:"answers"`
	// Attachments are the pages and files, by GRN.
	Attachments []string `json:"attachments,omitempty"`
}

// SendContent is what a send says and to whom, as it was shown and as it
// goes.
type SendContent struct {
	FromName string   `json:"from_name"`
	To       []string `json:"to"`
	// ReplyTo is the Reply-To of the email it answers, where it differs
	// from that From.
	ReplyTo string `json:"reply_to,omitempty"`
	Subject string `json:"subject"`
	// Text has the last line that says an AI wrote it.
	Text       string   `json:"text"`
	InReplyTo  string   `json:"in_reply_to,omitempty"`
	References []string `json:"references,omitempty"`
}

// SendFile is what is shown of a copy a send goes with.
type SendFile struct {
	Number     int
	Name, Type string
	Size       int64
}

// Send is one send as it stands.
type Send struct {
	Files []SendFile
	// Key is garam's own: the Message-ID's left part and the service's
	// tag. ID is the caller's.
	Key, ID  uuid.UUID
	Thread   uuid.UUID
	State    SendState
	Revision int
	Why      []WaitReason
	// AddressID is the row it goes from, and From its address.
	AddressID uuid.UUID
	From      string
	Content   SendContent
	// Automatic says that it answers with nobody having pressed or asked.
	Automatic bool
	// AskedBy are who asked in the run it was asked in.
	AskedBy []string
	// WasDelayed says that it was delayed once: how it ends is then told.
	WasDelayed bool
	CreatedAt  time.Time
	// Again is the ID of the send a person made of this one, or zero.
	Again uuid.UUID
	// ContentDeletedAt is when what it said was deleted for its age, and
	// zero for one that still says it: Content and Files are then empty.
	ContentDeletedAt time.Time
}

// Making is a send that is asked for.
type Making struct {
	// Files are the copies of what Asked.Attachments names, as read for
	// who may read them.
	Files  []OutFile
	Asked  Asked
	Asking Asking
	// Automatic says that no person's chat began the run.
	Automatic bool
	// Named are the lines the text that goes is to hold, one for each
	// service to name that the run read. They are no part of what was
	// asked: a request sent again is the same one whatever its run read
	// since.
	Named []string
}

// SendQuery narrows a list of a bot's sends, the newest first.
type SendQuery struct {
	// State and Thread narrow it where they are not zero.
	State  SendState
	Thread uuid.UUID
	Page   listfilter.Filter
}

// PressKind is what the responsible person does with a send that waits
// or whose outcome is unknown.
type PressKind string

// The first two answer a waiting send, the others an unclear one.
const (
	PressSend      PressKind = "send"
	PressRefuse    PressKind = "refuse"
	PressSendAgain PressKind = "send_again"
	PressEnd       PressKind = "end"
)

// Press is one answer of a person to a send.
type Press struct {
	ID     uuid.UUID
	Person grn.GRN
	Kind   PressKind
	// Revision is the one the person was shown.
	Revision int
	// ToReplyTo sends to the Reply-To of the email answered in place of
	// its From.
	ToReplyTo bool
}

// LostAfter is how long a send is sending before its outcome is taken to
// be unknown: what handed it over is gone.
const LostAfter = 10 * time.Minute

// Permit is what the policy said of a delayed send that is to go.
type Permit int

// The answers of the policy, and none where it was not asked. PermitOff is
// of a bot that is switched off: what of it was delayed waits for a press.
const (
	PermitUnasked Permit = iota
	PermitAllowed
	PermitRefused
	PermitOff
)

// ErrBotOff refuses what a bot would send by itself while it is switched
// off. A person's press is not refused for it.
var ErrBotOff = errorx.New(errorx.KindPermissionDenied, "this bot is switched off")

// DueSend is a send that time or its domain has something to do to.
type DueSend struct {
	Org, Bot grn.GRN
	ID       uuid.UUID
	// Delayed says that it was delayed when listed, and Permit what the
	// policy says of the bot sending it now.
	Delayed bool
	Permit  Permit
}

// Sends keeps what bots send.
type Sends interface {
	// Files reads the copies a send goes with.
	Files(ctx context.Context, org grn.GRN, key uuid.UUID) ([]OutFile, error)
	// File reads one of the copies of the bot's send, or answers
	// ErrSendNotFound.
	File(ctx context.Context, org, bot grn.GRN, send uuid.UUID, number int) (OutFile, error)
	// Admit answers the refusal Ask would answer of what can be told
	// before the attachments are read, and nil for a request made before.
	Admit(ctx context.Context, org, bot grn.GRN, asked Asked) error
	// Division answers the name an organization's email goes under at the
	// mail service, which does not tell the organization.
	Division(ctx context.Context, org grn.GRN) (string, error)
	// Ask reads the facts of a send, asks DecideSend, and writes what it
	// answers, in one transaction under the locks of the organization
	// and of the deployment. created is false where the same request was
	// made before; it then answers that send as it stands.
	Ask(ctx context.Context, org, bot grn.GRN, m Making) (send Send, created bool, err error)
	// Get answers the send of the caller's id, or ErrNotFound.
	Get(ctx context.Context, org, bot grn.GRN, id uuid.UUID) (Send, error)
	// List answers a bot's sends as q narrows them.
	List(ctx context.Context, org, bot grn.GRN, q SendQuery) ([]Send, error)
	// Press answers a send under the locks Ask holds. The send it
	// answers is the one to hand over where its state is sending: for
	// send_again it is the new one.
	Press(ctx context.Context, org, bot grn.GRN, p Press) (Send, error)
	// Due lists sends Advance has something to do to.
	Due(ctx context.Context) ([]DueSend, error)
	// Advance lapses a send that has waited 7 days, takes one sending for
	// LostAfter as unclear, refuses or fails one whose address or domain
	// is gone, and lets one that was delayed go where its domain stands
	// again, or has it wait for a press where its bot is switched off. handOver says that the send is now to be handed over.
	Advance(ctx context.Context, of DueSend) (send Send, handOver bool, err error)
	// Settle records how a handing over ended. It changes a send that is
	// sending, and no other.
	Settle(ctx context.Context, org grn.GRN, key uuid.UUID, state SendState, serviceID string) error
}
