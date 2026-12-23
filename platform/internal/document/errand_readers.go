package document

import "github.com/garamsh/garam/lib/errorx"

// What an errand's bot writes is read by whoever reads the page it goes
// to, so all of them must be readers of every page its conversation has
// read (ADR-0395 decision 14).

var (
	// ErrErrandReaders is a write whose readers may not all read what
	// the bot has read. The errand waits on its owner from then on.
	ErrErrandReaders = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.errand_readers",
		"somebody who can read this page cannot read what you have read: your owner is asked about it", nil)
	// ErrErrandReadMore is a write whose bot read another page after the
	// policy service was asked.
	ErrErrandReadMore = errorx.New(errorx.KindAborted, "the bot read another page meanwhile: try again")
	// ErrErrandPage is a page an errand does not have. It is the answer
	// for one that is not there too, so it tells of no page.
	ErrErrandPage = errorx.New(errorx.KindPermissionDenied, "it is not a page of the errand")
)

// PageList is whom the list of a page shared only to those listed names,
// and Within who is on it by a team it names.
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

// Covers reports whether each reader of the page to is one of r's, told
// by what gives them reading: a person or a bot by themselves or by a
// team they are in, a team by itself, and a public link by a public
// link. It may say no of two pages with the same readers and never yes
// of two without.
func (r PageReaders) Covers(to PageReaders) bool {
	if to.Public && !r.Public {
		return false
	}
	for bot := range to.Bots {
		if !r.Bots[bot] {
			return false
		}
	}
	for _, mine := range r.Lists {
		if !mine.within(to.Lists) {
			return false
		}
	}
	return true
}

// within reports whether one of lists, each of which holds every reader
// of its page, names nobody that l does not hold.
func (l PageList) within(lists map[string]PageList) bool {
	for _, theirs := range lists {
		all := true
		for _, who := range theirs.Named {
			all = all && l.holds(who)
		}
		if all {
			return true
		}
	}
	return false
}

// ErrandWrite is what a write under an errand is held to: the run it is
// made in, the page whose readers read it, and, of each page the policy
// service was asked about, whether it lets all of those read it.
type ErrandWrite struct {
	Word   ErrandWord
	Target string
	Asked  map[string]bool
}
