package connection

import (
	"context"
	"slices"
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
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.Call
	}
	read, err := a.readAsked(ctx, org, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Asking, len(rows))
	for i, row := range rows {
		out[i].InboxRow = row
		c, there := read.calls[row.Call]
		if !there {
			continue
		}
		// As Get: to who answers, and to who asked.
		who := read.answerers[c.Bot]
		if person != who.Person && !slices.Contains(c.Askers, person) {
			continue
		}
		shown, err := a.show(ctx, c, person, who, read.names)
		if err != nil {
			return nil, err
		}
		out[i].Shown = &shown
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
	var bots []grn.GRN
	for _, row := range open {
		if !slices.Contains(bots, row.Bot) {
			bots = append(bots, row.Bot)
		}
	}
	answerers, err := a.conns.store.Answerers(ctx, org, bots)
	if err != nil {
		return nil, err
	}
	var out []InboxRow
	for _, row := range open {
		if answerers[row.Bot].Person == person {
			out = append(out, row)
		}
	}
	return out, nil
}

// askedCalls are asked calls read at once, who answers for their bots,
// and the names already read.
type askedCalls struct {
	calls     map[uuid.UUID]Call
	answerers map[grn.GRN]Answerer
	names     map[grn.GRN]string
}

// readAsked reads those of ids that were asked, in one go.
func (a *Asks) readAsked(ctx context.Context, org grn.GRN, ids []uuid.UUID) (askedCalls, error) {
	out := askedCalls{names: map[grn.GRN]string{}}
	calls, err := a.store.Calls(ctx, org, ids)
	if err != nil {
		return out, err
	}
	var bots []grn.GRN
	for id, c := range calls {
		if !c.Asked {
			delete(calls, id)
		} else if !slices.Contains(bots, c.Bot) {
			bots = append(bots, c.Bot)
		}
	}
	out.calls = calls
	out.answerers, err = a.conns.store.Answerers(ctx, org, bots)
	return out, err
}

// CallLink is what the Inbox's row of a call opens: the call, as a place
// of the bot that makes it.
func CallLink(bot grn.GRN, call uuid.UUID) string {
	bot.Locator = "call=" + call.String()
	return bot.String()
}
