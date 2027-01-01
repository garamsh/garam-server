package document

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The limits of the notices.
const (
	// NoticesPerPage is how many a list of notices answers.
	NoticesPerPage = 100
	// MaxNoticesRead is how many one call marks read by name.
	MaxNoticesRead = 100
)

// ErrNoticesRead is a mark that names no notices, too many of them, or
// both some and an end.
var ErrNoticesRead = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.notices_read",
	"name 1 to 100 notices, or the newest one shown, and not both", nil)

// NoticeQuery is which notices of the person or the bot Who are asked
// for: up to Max, the latest first, after the cursor.
type NoticeQuery struct {
	Who   grn.GRN
	After Cursor
	Max   int
	// Unread leaves out those Who has read.
	Unread bool
	// Org keeps those of one organization's pages, and OwnCopies those
	// of a personal page, which is of none. Neither set asks for all.
	Org       grn.GRN
	OwnCopies bool
}

// NoticesRead names the notices to mark read: each of IDs, or every one
// up to UpTo.
type NoticesRead struct {
	IDs  []string
	UpTo string
	// Except are the organizations whose notices a mark up to one leaves
	// as they are: those the reader is not shown.
	Except []string
}

// Check refuses a mark that names none, too many or both.
func (n NoticesRead) Check() error {
	if (len(n.IDs) == 0) == (n.UpTo == "") || len(n.IDs) > MaxNoticesRead {
		return ErrNoticesRead
	}
	return nil
}

// NoticeStore keeps what Cowork tells people and bots.
type NoticeStore interface {
	// Notices answers a page of notices. A title is its page's as it is
	// now: the caller asks whether Who may read a page of an
	// organization. Of the copies it answers only those Who may read.
	Notices(ctx context.Context, q NoticeQuery) ([]Notice, error)
	// ReadNotices marks who's notices read, and passes over those that
	// are not theirs.
	ReadNotices(ctx context.Context, who grn.GRN, read NoticesRead) error
}
