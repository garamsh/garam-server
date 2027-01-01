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
	// Started keeps to the rows of a bot that started a run, or to those
	// that started none. Nil is both, and what a person's rows are read
	// with.
	Started *bool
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
	// Call is the call, or for a notice an ID of the row's own.
	ID, Call uuid.UUID
	// Notice is what a row that is no call tells, empty for a call, and
	// Connection the connection it is of where it is of one.
	Notice     Notice
	Connection string
	Bot        grn.GRN
	At         time.Time
	Read, Done bool
	// Later is until when its reader put it off.
	Later *time.Time
	// BotThere is false once the bot is gone.
	BotThere bool
	// Started is whether a bot's own row started a run, and AskedOutside
	// whether the run that asked bears the mark of outside words.
	Started, AskedOutside bool
}

// Notice is what is told of a connection (ADR-0477 decisions 4 and 5).
type Notice string

const (
	// NoticeAccountChanged tells who may configure a bot that a
	// connection it has was made again with another account or more
	// scopes.
	NoticeAccountChanged Notice = "account_changed"
	// NoticeAnswererChanged tells who answered a bot while an ask was
	// open that somebody else does now.
	NoticeAnswererChanged Notice = "answerer_changed"
	// NoticeConnectorLeft tells an administrator that who connected a
	// connection left the organization (ADR-0477 decision 4). The
	// database writes it, as a membership ends.
	NoticeConnectorLeft Notice = "connector_left"
	// NoticeNobodyAnswers tells who may configure a bot, once, that a
	// call of its would be asked and nobody answers for it (ADR-0483
	// decision 7).
	NoticeNobodyAnswers Notice = "nobody_answers"
)

// Told is a person to tell that a bot they may configure has a
// connection that was made again.
type Told struct {
	Person, Bot grn.GRN
}

// ReachesMore reports whether a connection made again acts as another
// account than held did, or holds a scope held did not. A provider that
// names no account never reads as another.
func ReachesMore(held, made Record) bool {
	if held.Account != "" && made.Account != "" && held.Account != made.Account {
		return true
	}
	return slices.ContainsFunc(made.Scopes, func(scope string) bool {
		return !slices.Contains(held.Scopes, scope)
	})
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
	}
	if a.conns == nil {
		return out, nil
	}
	var ids []uuid.UUID
	for _, row := range rows {
		if row.Notice == "" {
			ids = append(ids, row.Call)
		}
	}
	read, err := a.readAsked(ctx, org, ids)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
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
	if a.conns == nil {
		return nil, nil
	}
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
