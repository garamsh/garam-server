package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
)

// TestPageReaders_CoverIsWhereEveryReaderReads holds the comparison of
// ADR-0395 decision 14: it may say no where the readers are the same,
// and says yes nowhere that somebody would read what they may not.
func TestPageReaders_CoverIsWhereEveryReaderReads(t *testing.T) {
	list := func(named ...string) document.PageList { return document.PageList{Named: named} }
	team := document.PageList{Named: []string{"eng"}, Within: map[string]bool{"dee": true}}
	of := func(lists ...document.PageList) document.PageReaders {
		r := document.PageReaders{Lists: map[string]document.PageList{}}
		for i, l := range lists {
			r.Lists[string(rune('a'+i))] = l
		}
		return r
	}
	bot := func(r document.PageReaders, who string) document.PageReaders {
		r.Bots = map[string]bool{who: true}
		return r
	}
	public := func(r document.PageReaders) document.PageReaders { r.Public = true; return r }
	for name, c := range map[string]struct {
		read, to document.PageReaders
		want     bool
	}{
		"the organization of the organization":             {of(), of(), true},
		"the organization of one person":                   {of(), of(list("bob")), true},
		"one person of the organization":                   {of(list("bob")), of(), false},
		"two of one":                                       {of(list("ada", "bob")), of(list("bob")), true},
		"one of two":                                       {of(list("bob")), of(list("ada", "bob")), false},
		"a team of one in it":                              {of(team), of(list("dee")), true},
		"a team of one who is not":                         {of(team), of(list("bob")), false},
		"one in a team of the team":                        {of(list("dee")), of(team), false},
		"a team of itself":                                 {of(team), of(team), true},
		"a list of nobody of a list of nobody":             {of(list()), of(list()), true},
		"a list of nobody of the organization":             {of(list()), of(), false},
		"two lists of one that both hold":                  {of(list("ada", "bob"), list("bob")), of(list("bob")), true},
		"two lists of one that one does not hold":          {of(list("ada", "bob"), list("ada")), of(list("bob")), false},
		"one list of two, of which one is within it":       {of(list("bob")), of(list("ada", "bob"), list("bob")), true},
		"no link of a public link":                         {of(), public(of()), false},
		"a public link of a public link":                   {public(of()), public(of()), true},
		"a public link on a list, of the organization":     {public(of(list("bob"))), of(), false},
		"a public link of no link":                         {public(of()), of(), true},
		"the organization of a bot that is given one page": {of(), bot(of(), "hal"), false},
		"a bot given both":                                 {bot(of(), "hal"), bot(of(), "hal"), true},
		"a bot of another":                                 {bot(of(), "hal"), bot(of(), "kit"), false},
		"the organization of a list with a bot on it":      {of(), bot(of(list("ada", "hal")), "hal"), false},
		"a page a bot reads of one it does not":            {bot(of(), "hal"), of(), true},
	} {
		assert.Equal(t, c.want, c.read.Covers(c.to), name)
	}
}
