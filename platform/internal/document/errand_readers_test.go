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

// TestErrandMisses_WhatWasLetHoldsForThoseNamedAndNobodyElse holds that
// an owner's yes stands for whom they were shown: who comes to read
// later is missed again, by whatever way they come.
func TestErrandMisses_WhatWasLetHoldsForThoseNamedAndNobodyElse(t *testing.T) {
	const page, bob, cy = "p", "grn:root/iam/user/bob", "grn:root/iam/user/cy"
	const team, hal = "grn:acme/iam/group/eng", "grn:acme/iam/bot/hal"
	list := func(within []string, named ...string) document.PageReaders {
		l := document.PageList{Named: named, Within: map[string]bool{}}
		for _, who := range within {
			l.Within[who] = true
		}
		return document.PageReaders{Lists: map[string]document.PageList{"l": l}}
	}
	everybody := document.PageReaders{}
	set := func(who []string) map[string]bool {
		out := map[string]bool{}
		for _, w := range who {
			out[w] = true
		}
		return out
	}
	yes := document.ErrandAsked{Lets: map[string]bool{page: true}}
	past := func(who ...string) document.ErrandAsked {
		return document.ErrandAsked{Lets: map[string]bool{page: false}, Past: map[string][]string{page: who}}
	}
	withBot := list(nil, bob)
	withBot.Bots = map[string]bool{hal: true}
	open := document.PageReaders{Public: true}
	for name, c := range map[string]struct {
		read, asked, now document.PageReaders
		was, is          document.ErrandAsked
		shown, left      []string
	}{
		"nobody new":                  {list(nil, bob), list(nil, bob, cy), list(nil, bob, cy), yes, yes, []string{cy}, nil},
		"a person new":                {list(nil), list(nil, bob), list(nil, bob, cy), yes, yes, []string{bob}, []string{cy}},
		"the organization new":        {list(nil), list(nil, bob), everybody, yes, yes, []string{bob}, []string{document.ReadersOrg}},
		"a link new":                  {everybody, everybody, open, yes, yes, nil, []string{document.ReadersLink}},
		"a bot new":                   {list(nil), list(nil, bob), withBot, yes, yes, []string{bob}, []string{hal}},
		"the organization still":      {list(nil), everybody, everybody, yes, yes, []string{document.ReadersOrg}, nil},
		"a team still":                {list(nil), list(nil, team), list(nil, team), yes, yes, []string{team}, nil},
		"one the policy service adds": {everybody, everybody, everybody, past(bob), past(bob, cy), []string{bob}, []string{cy}},
		"a member of one let have it": {list(nil), everybody, everybody, past(bob), past(bob, cy), []string{bob, document.ReadersOrg}, nil},
		"a bot of one let have it":    {list(nil), everybody, everybody, yes, past(hal), []string{document.ReadersOrg}, []string{hal}},
	} {
		at := map[string]document.PageReaders{page: c.read}
		shown := document.ErrandMisses(page, at, c.asked, c.was, nil)
		assert.ElementsMatch(t, c.shown, shown, "%s: whom the owner is shown", name)
		assert.Empty(t, document.ErrandMisses(page, at, c.asked, c.was, set(shown)), "%s: control: as it was asked", name)
		assert.ElementsMatch(t, c.left, document.ErrandMisses(page, at, c.now, c.is, set(shown)), "%s: who is asked about again", name)
	}

	// Where there are more readers than are asked about, nobody is named
	// and no yes holds, one to the whole organization among them.
	for _, let := range [][]string{nil, {document.ReadersOrg, bob}} {
		q := document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: []document.ErrandPage{
			{Page: page, Readers: document.ErrandMisses(page, map[string]document.PageReaders{page: everybody}, everybody, past(), set(let))},
		}}.Bound()
		assert.True(t, q.Many, let)
		assert.Equal(t, []document.ErrandPage{{Page: page}}, q.Pages)
		assert.ErrorIs(t, q.Takes(document.ErrandAnswer{Press: document.ErrandLet}), document.ErrErrandAnswer)
		assert.NoError(t, q.Takes(document.ErrandAnswer{Press: document.ErrandStartOver}))
	}

	// Bob read the page by a team when the owner was asked, so they were
	// not shown him; out of the team he is one the owner knows nothing of.
	inTeam, out := list([]string{bob}, team), list(nil, team)
	to := list(nil, bob, cy)
	shown := document.ErrandMisses(page, map[string]document.PageReaders{page: inTeam}, to, yes, nil)
	assert.Equal(t, []string{cy}, shown)
	assert.Equal(t, []string{bob}, document.ErrandMisses(page, map[string]document.PageReaders{page: out}, to, yes, set(shown)))
	assert.Equal(t, []string{bob, cy}, document.ErrandMisses(page, nil, to, yes, nil), "a page that is gone is nobody's")
}
