package connection

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/grn"
)

// InboxListing is which rows of calls are asked for.
type InboxListing struct {
	// Done asks for the rows put away in place of the others, and Unread
	// for those not read alone.
	Done, Unread bool
	// Bot keeps to the rows of one, which are then paged by row, and is
	// zero for every bot.
	Bot grn.GRN
	// After and AfterRow are the place of the last of the page before: a
	// bot's newest row, or with Bot a row. Zero is the start.
	After    time.Time
	AfterRow uuid.UUID
	// Max is how many bots, or with Bot rows, are read, and PerBot the
	// most rows of one bot a list of bots reads.
	Max, PerBot int
}

// InboxRow is one reader's row of a call that was asked.
type InboxRow struct {
	ID, Call   uuid.UUID
	Bot        grn.GRN
	At         time.Time
	Read, Done bool
	// Later is until when its reader put it off.
	Later *time.Time
	// BotThere is false once the bot is gone.
	BotThere bool
}

// Asking is a row with its call as the reader may see it.
type Asking struct {
	InboxRow
	// Shown is nil where the reader may no longer read the call.
	Shown *Shown
}

// Inbox answers person's rows of calls, the newest first.
func (a *Asks) Inbox(ctx context.Context, org, person grn.GRN, l InboxListing) ([]InboxRow, error) {
	return a.store.InboxRows(ctx, org, person, l)
}

// Asking answers each of person's rows with its call as Get would answer
// it to them.
func (a *Asks) Asking(ctx context.Context, org, person grn.GRN, rows []InboxRow) ([]Asking, error) {
	out := make([]Asking, len(rows))
	for i, row := range rows {
		out[i].InboxRow = row
		shown, err := a.Get(ctx, org, person, row.Call)
		switch {
		case errors.Is(err, ErrNoCall):
		case err != nil:
			return nil, err
		default:
			out[i].Shown = &shown
		}
	}
	return out, nil
}

// Yours are person's rows of the calls that wait for their press: those
// of the bots they answer for now.
func (a *Asks) Yours(ctx context.Context, org, person grn.GRN) ([]InboxRow, error) {
	open, err := a.store.OpenRows(ctx, org, person)
	if err != nil {
		return nil, err
	}
	answers := map[grn.GRN]bool{}
	var out []InboxRow
	for _, row := range open {
		theirs, asked := answers[row.Bot]
		if !asked {
			who, err := a.conns.store.Answerer(ctx, org, row.Bot)
			if err != nil {
				return nil, err
			}
			theirs = who.Person == person
			answers[row.Bot] = theirs
		}
		if theirs {
			out = append(out, row)
		}
	}
	return out, nil
}

// CallLink is what the Inbox's row of a call opens: the call, as a place
// of the bot that makes it.
func CallLink(bot grn.GRN, call uuid.UUID) string {
	bot.Locator = "call=" + call.String()
	return bot.String()
}
