package document

import (
	"maps"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What an errand's bot writes is read by whoever reads the page it goes
// to, so all of them must be readers of every page its conversation has
// read (ADR-0395 decision 14).

var (
	// ErrErrandReaders is a write whose readers may not all read what
	// the bot has read. The errand waits on its owner from then on.
	ErrErrandReaders = errorx.NewWithCode(errorx.KindFailedPrecondition, "cowork.errand_readers",
		"somebody who can read this page cannot read what you have read: your owner is asked about it", nil)
	// ErrErrandReadMore is a write whose bot read another page, or whose
	// pages are read by others, since the policy service was asked.
	ErrErrandReadMore = errorx.New(errorx.KindAborted, "what you read, or who reads it, has just changed: try again in a few seconds")
	// ErrErrandMention is a page an errand's bot writes that newly
	// mentions somebody. A mention tells them as a message does, which an
	// errand's token does not ask for, on a page as in a comment.
	ErrErrandMention = errorx.NewWithCode(errorx.KindPermissionDenied, "insufficient_scope",
		"the page newly mentions someone, which an errand's bot may not", nil)
	// ErrErrandPage is a page an errand does not have. It is the answer
	// for one that is not there too, so it tells of no page.
	ErrErrandPage = errorx.New(errorx.KindPermissionDenied, "it is not a page of the errand")
)

// ErrandAgain is ErrErrandReadMore with when to try again.
func ErrandAgain(after time.Duration) error { return &RetryError{ErrErrandReadMore, after} }

// PageList is whom the list of a page shared only to those listed
// names, and Within who is on it by a team it names.
type PageList struct {
	Named  []string
	Within map[string]bool
}

func (l PageList) holds(who string) bool {
	if l.Within[who] {
		return true
	}
	for _, n := range l.Named {
		if n == who {
			return true
		}
	}
	return false
}

// PageReaders is what gives a page its readers. With no list it is
// every member of the organization, and otherwise whoever is on every
// one. A bot is no member and reads what is shared with it.
type PageReaders struct {
	// Beneath is whether it is the task's page or one under it.
	Beneath bool
	// Public is whether a public link opens the page.
	Public bool
	// Bots are those the page is shared with, on it or above it.
	Bots  map[string]bool
	Lists map[string]PageList
}

// nobodys is the page nobody reads: one that is not there any more.
var nobodys = PageReaders{Lists: map[string]PageList{"": {}}}

// Misses answers whom of the page to's readers r's are not and let, by
// its names, does not hold: what gives them reading, a person or a bot
// by themselves or by a team they are in, a team by itself, everybody of
// the organization as ReadersOrg and a public link as ReadersLink. It
// may name one another list of to's keeps out, and with none named each
// reader of to is one of r's or of let's.
func (r PageReaders) Misses(to PageReaders, let map[string]bool) []string {
	out := map[string]bool{}
	if to.Public && !r.Public && !let[ReadersLink] {
		out[ReadersLink] = true
	}
	for bot := range to.Bots {
		if !r.Bots[bot] && !let[bot] {
			out[bot] = true
		}
	}
	for _, mine := range r.Lists {
		for _, who := range mine.misses(to.Lists, let) {
			out[who] = true
		}
	}
	return slices.Sorted(maps.Keys(out))
}

// misses answers whom l does not hold and let neither, by the list of
// lists that names the fewest such. Each of lists holds every reader of
// its page, so one that names nobody else is enough.
func (l PageList) misses(lists map[string]PageList, let map[string]bool) []string {
	if len(lists) == 0 {
		if let[ReadersOrg] {
			return nil
		}
		return []string{ReadersOrg}
	}
	var fewest []string
	for i, id := range slices.Sorted(maps.Keys(lists)) {
		var out []string
		for _, who := range lists[id].Named {
			if !l.holds(who) && !let[who] {
				out = append(out, who)
			}
		}
		if i == 0 || len(out) < len(fewest) {
			fewest = out
		}
	}
	return fewest
}

// Covers reports whether each reader of the page to is one of r's. It
// may say no of two pages with the same readers and never yes of two
// without.
func (r PageReaders) Covers(to PageReaders) bool { return len(r.Misses(to, nil)) == 0 }

// ErrandUnsettled is the stamp of pages the policy service has not yet
// been told all of. An answer about them is no answer.
const ErrandUnsettled = "unsettled"

// ErrandAsked is what the policy service answered about pages, asked
// for the readers of one: of each page, whether it lets all of those
// read it, and Past who of them it does not, none where there are more
// than are asked about. Stamp is that of the pages before it was
// asked, and "" where the answer rests on nothing that stamp tells of.
type ErrandAsked struct {
	Lets  map[string]bool
	Past  map[string][]string
	Stamp string
	// Bots are those of the organization the service lets read the page
	// written to, asked for a run of a task's errand, whose words they
	// would then read. Where there are more readers than are asked
	// about, it holds a word for that.
	Bots []string
}

// ReadersUncountedWord stands for readers nobody was asked about.
const ReadersUncountedWord = readersUncounted

// misses answers whom of the readers asked about the service does not
// let read page and let does not hold. Where the organization is let
// have it, its members are. Its bots are not: they are named.
func (a ErrandAsked) misses(page string, let map[string]bool) []string {
	past := a.Past[page]
	switch {
	case a.Lets[page]:
		return nil
	case len(past) == 0:
		return []string{readersUncounted}
	}
	var out []string
	for _, who := range past {
		if g, err := grn.Parse(who); !let[who] && (!let[ReadersOrg] || err != nil || g.ServiceType == "bot") {
			out = append(out, who)
		}
	}
	return out
}

// ErrandMisses answers whom of the page to's readers may not read page,
// as its own readers and the policy service have it, where let holds
// some already. A page that is not there nobody reads.
func ErrandMisses(page string, at map[string]PageReaders, to PageReaders, asked ErrandAsked, let map[string]bool) []string {
	r, there := at[page]
	if !there {
		r = nobodys
	}
	out := append(r.Misses(to, let), asked.misses(page, let)...)
	slices.Sort(out)
	return slices.Compact(out)
}

// Holds reports whether the answer still holds where the pages' stamp
// is now.
func (a ErrandAsked) Holds(now string) bool {
	return a.Stamp == "" || now != ErrandUnsettled && now == a.Stamp
}

// ErrandReader is a member of an organization, or a bot of it with whom
// it answers to.
type ErrandReader struct{ ID, Owner string }

// ErrandWrite is what a write under an errand is held to: the run it is
// made in, the page whose readers read it, and what the policy service
// answered about the pages the run has read.
type ErrandWrite struct {
	Word   ErrandWord
	Target string
	Asked  ErrandAsked
	// Task is set in a run of a task's errand, whose state the base
	// keeps.
	Task *TaskErrandWrite
}
