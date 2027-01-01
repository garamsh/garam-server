package agentemail

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam/lib/grn"
)

// The columns of the sealed texts of an email that came.
const (
	ColumnEmail   = "emails.content"
	ColumnFileKey = "email_attachments.file_key"
)

// Recipient is who had an address when an email to it was received.
type Recipient struct {
	Org, Bot  grn.GRN
	AddressID uuid.UUID
	Address   string
	// Responsible answers for the bot's email, or is zero.
	Responsible grn.GRN
	// Held says that the domain was not connected then: no list, thread
	// or Inbox has the email.
	Held bool
}

// Arrival is an email as it is kept for one recipient.
type Arrival struct {
	SourceID   string
	ReceivedAt time.Time
	// KeptAt is when garam keeps it, by which the bounds of an hour count.
	KeptAt time.Time
	Size   int64
	Letter letter.Letter
	Judgement
}

// Judgement is kept with an email and decides once (ADR-0476 decision 9).
type Judgement struct {
	Spam, Virus bool
	// VirusChecked says that the source's check answered. What an email
	// it did not answer of holds beside its text goes to no bot.
	VirusChecked bool
	SenderKnown  bool
	// Covers holds the header fields a signature that makes the sender
	// known covers.
	Covers map[string]bool
}

// Inbound keeps the email that comes. What it reads and writes is of the
// organization of the recipient it is given.
type Inbound interface {
	// Recipient answers who had address at a time, whose email is on.
	Recipient(ctx context.Context, address string, at time.Time) (Recipient, bool, error)
	// Taken says that the email is kept already, or set aside.
	Taken(ctx context.Context, sourceID string, to Recipient) (kept, setAside bool, err error)
	// Since counts what was kept, and what was tried and is not, for an
	// address and for its organization from a time on, leaving out the
	// email asked about.
	Since(ctx context.Context, sourceID string, to Recipient, from time.Time) (address, org int, err error)
	// Tried notes that the email is worked on.
	Tried(ctx context.Context, sourceID string, to Recipient, at time.Time) error
	// Keep writes the email, its thread, its attachments and both Inbox
	// rows in one transaction. One kept already is kept once.
	Keep(ctx context.Context, to Recipient, a Arrival) error
	// Failed counts a take that could not read the email, and sets it
	// aside at the limit.
	Failed(ctx context.Context, sourceID string, to Recipient, limit int) (setAside bool, err error)
}

// Room is what an organization's storage has, in bytes: what nothing
// takes yet, and the most its files take together.
type Room interface {
	Room(ctx context.Context, org grn.GRN) (left, limit int64, err error)
}
