package slackapp

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/garamsh/garam/lib/grn"
)

// ColumnSaid names the sealed column of what a member wrote.
const ColumnSaid = "slack_words.said"

const (
	// WordsKept is how long what was written in Slack is kept at most, from
	// when it was written.
	WordsKept = 3 * 24 * time.Hour
	// WordsKeptRead is how long it is kept after the run that read it ended.
	WordsKeptRead = 24 * time.Hour
	// CallsKept is how long it is kept who called a bot.
	CallsKept = 90 * 24 * time.Hour
	// WordsSweptEvery is how often what is over is deleted.
	WordsSweptEvery = time.Minute
)

// Heard is a message of a linked member.
type Heard struct {
	Workspace Workspace
	Member    grn.GRN
	// Channel is Slack's ID of it, Thread the time of the thread's first
	// message and TS the message's own.
	Channel, Thread, TS string
	// Said is what the member typed, and LeftOut whether Slack sent more.
	Said      string
	LeftOut   bool
	WrittenAt time.Time
	// Callee answers which of the channel's bots the message calls, where
	// the last one called in its thread is was. It is nil for a message that
	// calls nobody.
	Callee func(bots []ChannelBot, was grn.GRN) (grn.GRN, bool)
}

// Hearing is what became of a message that was heard.
type Hearing int

const (
	// HeardNothing is that it is not kept: it came before, is too old, is
	// gone, or calls nobody in a thread that no call is in.
	HeardNothing Hearing = iota
	// HeardKept is that it is kept.
	HeardKept
	// HeardNobody is that it calls none of the channel's bots, and
	// HeardNoBot that the channel has none.
	HeardNobody
	HeardNoBot
)

// WordStore keeps what members write to bots and beside that, for as long as
// this package says.
type WordStore interface {
	// Hear keeps a message, and where it calls a bot its call and the row of
	// the bot's Inbox that starts it, in one transaction. It keeps none of a
	// channel that no bot was given, of a thread in which no bot was called,
	// and none that it had or that is gone.
	Hear(ctx context.Context, h Heard) (Hearing, error)
	// Tell has somebody be told something alone, unless they were told
	// something in that channel in the last NoticeEvery.
	Tell(ctx context.Context, n Notice) error
	// PassBy counts a message of somebody else in a thread in which a bot
	// was called, once for eventID.
	PassBy(ctx context.Context, w Workspace, eventID, channel, thread string) error
	// Gone deletes the message of that time and every conversation that was
	// given it, and keeps it from being heard later.
	Gone(ctx context.Context, w Workspace, channel, ts string) error
	// SweepWords deletes what is over at now.
	SweepWords(ctx context.Context, now time.Time) error
}

// SweepWords has store delete what is over, every until ctx is done. A
// failure is handed to warn.
func SweepWords(ctx context.Context, store WordStore, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := store.SweepWords(ctx, time.Now()); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// heard is e as it is kept, or false where it does not say when it was
// written.
func heard(e Event, w Workspace, member grn.GRN) (Heard, bool) {
	seconds, _, _ := strings.Cut(e.TS, ".")
	at, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return Heard{}, false
	}
	return Heard{Workspace: w, Member: member, Channel: e.Channel, Thread: e.thread(), TS: e.TS,
		Said: e.Text, LeftOut: e.leavesOut(), WrittenAt: time.Unix(at, 0)}, true
}

// Callee is whom a call is for. Bot is zero where that is not one bot, and
// Fits are then those whose name fits alike, none where none does.
type Callee struct {
	Bot  grn.GRN
	Fits []ChannelBot
}

// callee finds the bot that text calls, which mentions botUser: the one
// named after the mention, else was, the last one called in the thread, else
// the channel's own (ADR-0478 decision 7). Only a bot that has the channel
// and the connection and is on is found.
func callee(text, botUser string, bots []ChannelBot, was grn.GRN) Callee {
	var there, fits []ChannelBot
	said := afterMention(text, botUser)
	longest := 0
	for _, b := range bots {
		if b.Off || !b.Connected {
			continue
		}
		there = append(there, b)
		switch n := namedFirst(said, b.Name); {
		case n == 0 || n < longest:
		case n > longest:
			longest, fits = n, []ChannelBot{b}
		default:
			fits = append(fits, b)
		}
	}
	switch len(fits) {
	case 0:
	case 1:
		return Callee{Bot: fits[0].Bot}
	default:
		return Callee{Fits: fits}
	}
	for _, b := range there {
		if b.Bot == was {
			return Callee{Bot: b.Bot}
		}
	}
	for _, b := range there {
		if b.Picked || len(bots) == 1 {
			return Callee{Bot: b.Bot}
		}
	}
	return Callee{}
}

// unescaped undoes the three characters that Slack writes otherwise in a
// text.
var unescaped = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")

// afterMention is what text says after it first mentions user, as it was
// typed.
func afterMention(text, user string) string {
	at := -1
	for _, form := range []string{"<@" + user + ">", "<@" + user + "|"} {
		if i := strings.Index(text, form); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		return ""
	}
	_, after, _ := strings.Cut(text[at:], ">")
	return strings.TrimLeftFunc(unescaped.Replace(after), func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ':' || r == '@'
	})
}

// namedFirst is how many letters of said are name, which it begins with
// whatever the case, and 0 where it begins with another word. What is
// written on to a name without a space, as Korean and Japanese do, leaves
// the name.
func namedFirst(said, name string) int {
	wanted, has := []rune(strings.TrimSpace(name)), []rune(said)
	if len(wanted) == 0 || len(has) < len(wanted) || !strings.EqualFold(string(has[:len(wanted)]), string(wanted)) {
		return 0
	}
	if len(has) > len(wanted) {
		if next := has[len(wanted)]; unicode.IsDigit(next) || unicode.IsLetter(next) && !unicode.In(next, writtenOn...) {
			return 0
		}
	}
	return len(wanted)
}

// writtenOn are the scripts that write on to a name without a space.
var writtenOn = []*unicode.RangeTable{unicode.Hangul, unicode.Han, unicode.Hiragana, unicode.Katakana}
