package agentemail

import (
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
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
	ID      string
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
	ID, Name, Type string
	Size           int64
	// Kept says that its content can be read.
	Kept bool
}

// Message is one email that came or went.
type Message struct {
	ID string
	At time.Time
	// Sent is the key of its send, empty of an email that came.
	Sent          string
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

// Folder is which of a bot's email a request is for.
type Folder struct {
	// Spam lists the spam folder in place of the threads.
	Spam bool
}

// Page is where a list goes on from, empty for its start, and how long
// it is at most.
type Page struct {
	After string
	Limit int
}

// Reading is the store of what is read of a bot's email. Nothing held is
// answered, and no send whose content is deleted.
type Reading interface {
	// Threads lists a bot's threads, the newest first, and where the
	// list goes on.
	Threads(ctx context.Context, org, bot grn.GRN, folder Folder, page Page) ([]Thread, string, error)
	// Thread reads one thread, the oldest email first, and where it goes
	// on.
	Thread(ctx context.Context, org, bot grn.GRN, thread string, page Page) (Thread, []Message, string, error)
}
