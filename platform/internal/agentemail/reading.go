package agentemail

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Reading a bot's email (garam ADR-0482 decision 9, ADR-0476 decisions
// 10 and 11). Who may read is decided before these are asked.

// ErrNoThread for a thread the bot does not have, and for one a reader
// is given nothing of.
var ErrNoThread = errorx.New(errorx.KindNotFound, "no such email thread")

// Thread is one thread as a list shows it. Its subject and the addresses
// are their writers' words.
type Thread struct {
	ID      uuid.UUID
	Subject string
	// With are the addresses on the other side of the bot's.
	With   []letter.Address
	LastAt time.Time
	// Count is of the emails that came and went.
	Count int
	// Waiting says that a send in it waits for a press.
	Waiting bool
}

// Attachment is what is said of one file of an email.
type Attachment struct {
	Number     int
	Name, Type string
	// Size is of its content, where Sized says that it is known.
	Size  int64
	Sized bool
	// Kept says that its content can be read.
	Kept bool
}

// Message is one email that came or went.
type Message struct {
	// ID is an email's, or the key of the send of one that went.
	ID uuid.UUID
	At time.Time
	// Send is the ID its asker gave the send, zero of an email that came.
	Send          uuid.UUID
	From, ReplyTo *letter.Address
	To, Cc        []letter.Address
	Subject, Text string
	Attachments   []Attachment
	SenderKnown   bool
	Truncated     bool
	Automatic     bool
	Virus         bool
	Spam          bool
}

// ThreadPageBytes bounds what is sealed of the emails of one page of a
// thread; a page has one email at least.
const ThreadPageBytes = 4 << 20

// Folder is which of a bot's email a request is for.
type Folder struct {
	// Spam lists the spam folder in place of the threads.
	Spam bool
}

// Reading is the store of what is read of a bot's email. Nothing held is
// answered.
type Reading interface {
	// Threads lists a bot's threads, the newest first.
	Threads(ctx context.Context, org, bot grn.GRN, folder Folder, page listfilter.Filter) ([]Thread, error)
	// Thread reads one thread with what came and went in it, the oldest
	// first. It is ErrNoThread where the bot has none such. It answers
	// true where it stopped short of the page for ThreadPageBytes.
	Thread(ctx context.Context, org, bot grn.GRN, thread uuid.UUID,
		page listfilter.Filter) (Thread, []Message, bool, error)
}
