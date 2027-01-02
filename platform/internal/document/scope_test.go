package document_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

const (
	ada = "grn:root/iam/user/ada"
	cy  = "grn:root/iam/user/cy"
	dee = "grn:root/iam/user/dee"
	bot = "grn:acme/iam/bot/runner"
	eng = "grn:acme/iam/group/eng"
	web = "grn:acme/iam/group/web"
)

// acme has ada, bob (agenda_test.go) and cy in eng with the bot, and
// dee in no team.
func acme() document.Directory {
	return document.Directory{
		Members: []string{ada, bob, cy, dee},
		Bots:    []string{bot},
		Teams:   map[string][]string{eng: {ada, bob, cy, bot}, web: {cy}},
	}
}

func may(who string, role document.ShareRole) document.ScopeShare {
	return document.ScopeShare{Recipient: who, Role: role}
}

func views(who string) document.ScopeShare { return may(who, document.RoleView) }

func manages(who string) document.ScopeShare { return may(who, document.RoleManage) }

func list(shares ...document.ScopeShare) document.Scope {
	return document.Scope{Kind: document.ScopeListed, Shares: shares}
}

func hidden(s document.Scope) document.Scope {
	s.Hidden = true
	return s
}

var everyone = document.Scope{Kind: document.ScopeEveryone}

func TestDeciding_IsTheNearestScopeAlone(t *testing.T) {
	near, far := list(manages(ada)), list(manages(bob))
	above := []document.Above{{Page: "plain"}, {Page: "near", Scope: near}, {Page: "far", Scope: far}}

	assert.Equal(t, near, document.Deciding(document.Scope{}, above), "one that follows")
	assert.Equal(t, everyone, document.Deciding(everyone, above), "its own, though wider")
	assert.Equal(t, everyone, document.Deciding(document.Scope{}, above[:1]), "nothing above has one")
}

func TestHolds_ATeamByItsOwnNameAndEveryoneByNoList(t *testing.T) {
	everybody := list(manages(ada), views(eng), views(dee))
	for _, tc := range []struct {
		name  string
		scope document.Scope
		who   string
		want  bool
	}{
		{"named", everybody, dee, true},
		{"in a team that is named", everybody, bob, true},
		{"a bot in a team that is named", everybody, bot, true},
		{"the team that is named", everybody, eng, true},
		{"a team whose people are all named", everybody, web, false},
		{"everyone, though everybody is named", everybody, document.ReaderEveryone, false},
		{"not named", list(manages(ada)), bob, false},
		{"a team by everyone", everyone, web, true},
		{"everyone by everyone", everyone, document.ReaderEveryone, true},
		{"anyone by everyone", everyone, document.ReaderAnyone, false},
		{"named on a list that is not read", hidden(everybody), dee, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.scope.Holds(tc.who, acme()))
		})
	}
}

// TestGate_TheListedFoldersPassedOnTheWayToTheFirstThatHolds asks with
// cy, who manages `inner` through a team, and ada, who manages both.
func TestGate_TheListedFoldersPassedOnTheWayToTheFirstThatHolds(t *testing.T) {
	outer := document.Above{Page: "outer", Scope: list(manages(ada), views(eng))}
	inner := document.Above{Page: "inner", Scope: list(manages(ada), manages(web))}
	open := document.Above{Page: "open", Scope: everyone}
	plain := document.Above{Page: "plain"}
	unread := document.Above{Page: "unread", Scope: hidden(list(manages(cy), views(dee)))}

	for _, tc := range []struct {
		name    string
		caller  string
		joining []string
		above   []document.Above
		want    []string
	}{
		{"nobody joins", bob, nil, []document.Above{inner, outer}, nil},
		{"no folder has a scope", bob, []string{document.ReaderEveryone}, []document.Above{plain}, nil},
		{"held by the nearest", bob, []string{cy}, []document.Above{plain, inner, outer}, nil},
		{"held by the one above, past the nearest", bob, []string{bob}, []document.Above{inner, outer}, []string{"inner"}},
		{"the same by who manages the nearest", cy, []string{bob}, []document.Above{inner, outer}, nil},
		{"held by neither", cy, []string{dee}, []document.Above{inner, outer}, []string{"outer"}},
		{"the same by who manages both", ada, []string{dee}, []document.Above{inner, outer}, nil},
		{"each folder once", bob, []string{dee, document.ReaderEveryone}, []document.Above{inner, outer}, []string{"inner", "outer"}},
		{"a team whose people are all held", bob, []string{web}, []document.Above{outer}, []string{"outer"}},
		{"a folder for everyone holds them before the next", bob, []string{document.ReaderEveryone}, []document.Above{open, outer}, nil},
		{"and does not hold a link", bob, []string{document.ReaderAnyone}, []document.Above{open, outer}, []string{"outer"}},
		{"whom a folder that is not read names", bob, []string{dee}, []document.Above{unread}, []string{"unread"}},
		{"whom it does not", bob, []string{bob}, []document.Above{unread}, []string{"unread"}},
		{"though the caller is given manage on it", cy, []string{dee}, []document.Above{unread}, []string{"unread"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, document.Gate(tc.caller, tc.joining, tc.above, acme()))
		})
	}
}

// TestGate_ALinkIsNotTurnedOnByManagementThatCameOfWriting has cy
// manage a folder for having written it: enough to add dee, and not for
// a link.
func TestGate_ALinkIsNotTurnedOnByManagementThatCameOfWriting(t *testing.T) {
	wrote := manages(cy)
	wrote.FromAuthor = true
	above := []document.Above{{Page: "folder", Scope: list(wrote)}}

	assert.Empty(t, document.Gate(cy, []string{dee}, above, acme()))
	assert.Equal(t, []string{"folder"}, document.Gate(cy, []string{document.ReaderAnyone}, above, acme()))

	above[0].Scope.Shares = append(above[0].Scope.Shares, manages(web))
	assert.Empty(t, document.Gate(cy, []string{document.ReaderAnyone}, above, acme()),
		"who also manages it through a team")
}

func TestJoining_IsWhomTheScopeBeforeDoesNotHold(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after document.Scope
		want          []string
	}{
		{"one person more", list(manages(ada)), list(manages(ada), views(dee)), []string{dee}},
		{"one person fewer", list(manages(ada), views(dee)), list(manages(ada)), nil},
		{"from everyone to a list", everyone, list(manages(ada), views(eng)), nil},
		{"from a list to everyone", list(manages(ada)), everyone, []string{document.ReaderEveryone}},
		{"a team whose people all read it", list(manages(ada), views(eng)), list(manages(ada), views(web)), []string{web}},
		{"a person who read it through a team", list(manages(eng)), list(manages(bob)), nil},
		{"who wrote it, whom the folder does not name", list(manages(ada)), list(manages(dee)), []string{dee}},
		{"anybody, out of a folder that is not read", hidden(list(manages(dee))), list(manages(dee)), []string{dee}},
		{"nobody, back into a folder that is not read", list(manages(ada)), hidden(list(manages(dee))), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.ElementsMatch(t, tc.want, document.Joining(tc.before, tc.after, acme()))
		})
	}
}

// TestJoiningByMove_TakesThePagesOwnListAlong keeps a page with a list
// of its own from being a way round the folder it is moved out of.
func TestJoiningByMove_TakesThePagesOwnListAlong(t *testing.T) {
	own := list(manages(dee), views(eng))

	assert.Equal(t, []string{document.ReaderEveryone}, document.JoiningByMove(document.Scope{}, everyone))
	assert.ElementsMatch(t, []string{document.ReaderEveryone, dee, eng}, document.JoiningByMove(own, everyone))
	assert.ElementsMatch(t, []string{dee, eng, ada}, document.JoiningByMove(own, list(manages(ada), views(eng))))
	assert.NotEmpty(t, document.Gate(bob, document.JoiningByMove(document.Scope{}, everyone),
		[]document.Above{{Page: "folder", Scope: list(manages(ada))}}, acme()))
}

func TestOpeningOf_CountsWhoGainsAndThePagesEachOnce(t *testing.T) {
	pages := []document.Followed{{Page: "page"}, {Page: "under"}}

	opening := document.OpeningOf(list(manages(ada)), everyone, pages, acme())
	assert.ElementsMatch(t, []string{bob, cy, dee}, opening.People)
	assert.Equal(t, []string{bot}, opening.Bots)
	assert.Equal(t, []string{"page", "under"}, opening.Pages)
	assert.Empty(t, opening.Taken)
	assert.True(t, opening.Opens())

	opening = document.OpeningOf(everyone, list(manages(ada), views(eng)), pages, acme())
	assert.False(t, opening.Opens())
	assert.Equal(t, []string{"page", "under"}, opening.Taken, "from dee")

	// A team whose people all read the page opens it to nobody now.
	opening = document.OpeningOf(list(manages(eng)), list(manages(eng), views(web)), pages, acme())
	assert.False(t, opening.Opens())
	assert.Empty(t, opening.Taken)
}

// TestOpeningOf_WhoWroteAPageReadsThatPageAlone has dee as who wrote
// `page`, in a folder open to ada.
func TestOpeningOf_WhoWroteAPageReadsThatPageAlone(t *testing.T) {
	folder := list(manages(ada))
	pages := []document.Followed{{Page: "page", Before: []string{dee}}, {Page: "under"}}

	opening := document.OpeningOf(folder, list(manages(ada), views(dee)), pages, acme())
	assert.Equal(t, []string{dee}, opening.People, "of the page under it")
	assert.Equal(t, []string{"under"}, opening.Pages)

	opening = document.OpeningOf(everyone, folder,
		[]document.Followed{{Page: "page", Before: []string{dee}, After: []string{dee}}}, acme())
	assert.Equal(t, []string{"page"}, opening.Taken, "from the others")
	opening = document.OpeningOf(list(manages(ada), views(dee)), folder,
		[]document.Followed{{Page: "page", Before: []string{dee}, After: []string{dee}}}, acme())
	assert.Empty(t, opening.Taken, "who wrote it goes on reading it")
}

func TestOpeningOf_AFolderThatIsNotReadTellsOfNobody(t *testing.T) {
	pages := []document.Followed{{Page: "page"}}
	one, many := list(manages(dee)), list(manages(ada), views(eng), views(dee))

	assert.Equal(t, document.OpeningOf(list(manages(bob)), hidden(one), pages, acme()),
		document.OpeningOf(list(manages(bob)), hidden(many), pages, acme()))
	assert.Equal(t, document.OpeningOf(hidden(one), everyone, pages, acme()),
		document.OpeningOf(hidden(many), everyone, pages, acme()))
}

func TestLabelOf_SaysWhoReadsThePage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		scope   document.Scope
		besides []string
		want    document.Label
	}{
		{"one person", list(manages(ada)), nil,
			document.Label{Kind: document.LabelOne, Counted: true, People: 1}},
		{"a folder of one and who wrote the page", list(manages(ada)), []string{dee},
			document.Label{Kind: document.LabelListed, Counted: true, People: 2}},
		{"who wrote it is that one", list(manages(ada)), []string{ada},
			document.Label{Kind: document.LabelOne, Counted: true, People: 1}},
		{"named and in a team, counted once", list(manages(ada), views(eng), views(dee)), nil,
			document.Label{Kind: document.LabelListed, Counted: true, People: 4, Bots: 1}},
		{"a team, and one who is in it", list(manages(ada), views(eng)), nil,
			document.Label{Kind: document.LabelListed, Counted: true, People: 3, Bots: 1, Team: eng}},
		{"a team of one is no one person", list(manages(web)), nil,
			document.Label{Kind: document.LabelListed, Counted: true, People: 1, Team: web}},
		{"two teams", list(manages(eng), views(web)), nil,
			document.Label{Kind: document.LabelListed, Counted: true, People: 3, Bots: 1}},
		{"everyone", everyone, []string{dee}, document.Label{Kind: document.LabelEveryone}},
		{"a folder that is not read", hidden(list(manages(ada))), []string{dee},
			document.Label{Kind: document.LabelListed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, document.LabelOf(tc.scope, tc.besides, acme()))
		})
	}
}

func TestStamp_DiffersWithWhatThePreviewSaid(t *testing.T) {
	key := []byte("a key of the server")
	change := document.ScopeChange{
		Caller: ada, Page: "page", From: "folder", Before: list(manages(ada)), After: list(manages(ada), views(eng)),
	}
	opening := document.Opening{People: []string{bob, cy}, Bots: []string{bot}, Pages: []string{"page"}}
	stamp := document.Stamp(key, change, opening)

	again := change
	again.After = list(views(eng), manages(ada))
	assert.Equal(t, stamp, document.Stamp(key, again, document.Opening{
		People: []string{cy, bob}, Bots: []string{bot}, Pages: []string{"page"},
	}), "in another order it is the same change")

	for name, other := range map[string]string{
		"key":    document.Stamp([]byte("another key"), change, opening),
		"caller": stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) { c.Caller = bob }),
		"page":   stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) { c.Page = "other" }),
		"from":   stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) { c.From = "other" }),
		"to":     stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) { c.To = "other" }),
		"before": stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) { c.Before = everyone }),
		"role": stampWith(key, change, opening, func(c *document.ScopeChange, _ *document.Opening) {
			c.After = list(manages(ada), may(eng, document.RoleEdit))
		}),
		"people": stampWith(key, change, opening, func(_ *document.ScopeChange, o *document.Opening) { o.People = []string{bob, cy, dee} }),
		"bots":   stampWith(key, change, opening, func(_ *document.ScopeChange, o *document.Opening) { o.Bots = nil }),
		"pages":  stampWith(key, change, opening, func(_ *document.ScopeChange, o *document.Opening) { o.Pages = []string{"page", "under"} }),
		"between": stampWith(key, change, opening, func(_ *document.ScopeChange, o *document.Opening) {
			o.Bots, o.Pages = []string{bot, "page"}, nil
		}),
	} {
		assert.NotEqual(t, stamp, other, name)
	}
}

func stampWith(
	key []byte, change document.ScopeChange, opening document.Opening,
	with func(*document.ScopeChange, *document.Opening),
) string {
	with(&change, &opening)
	return document.Stamp(key, change, opening)
}

// TestStamp_AFolderThatIsNotReadMovesItByNothing keeps somebody who
// tries a preview twice from learning that the folder's list changed
// between.
func TestStamp_AFolderThatIsNotReadMovesItByNothing(t *testing.T) {
	stamp := func(from string, before document.Scope) string {
		return document.Stamp([]byte("key"), document.ScopeChange{
			Caller: bob, Page: "page", From: from, Before: before, After: list(manages(bob)),
		}, document.Opening{})
	}
	assert.Equal(t, stamp("one", hidden(list(manages(ada)))), stamp("two", hidden(list(manages(dee), views(eng)))))
	assert.NotEqual(t, stamp("one", list(manages(ada))), stamp("one", list(manages(dee))), "one that is read does")
}

// TestIntersect_GivesEachWhatBothListsGiveThem draws pairs of lists and
// holds the one made of them to what nested lists gave before: a
// person's role is the lesser of the two, and a team is let in by both
// or not.
func TestIntersect_GivesEachWhatBothListsGiveThem(t *testing.T) {
	people := acme()
	recipients := []string{ada, bob, cy, dee, bot, eng, web}
	roles := []document.ShareRole{document.RoleView, document.RoleComment, document.RoleEdit, document.RoleManage}
	random := rand.New(rand.NewPCG(1, 2))
	draw := func() document.Scope {
		var s document.Scope
		s.Kind = document.ScopeListed
		for _, who := range recipients {
			if random.IntN(2) == 0 {
				s.Shares = append(s.Shares, may(who, roles[random.IntN(len(roles))]))
			}
		}
		return s
	}
	role := func(s document.Scope, who string) int {
		most := 0
		for _, share := range s.Shares {
			if share.Recipient == who || slices.Contains(people.Teams[share.Recipient], who) {
				most = max(most, slices.Index(roles, share.Role)+1)
			}
		}
		return most
	}
	let := 0
	for range 2000 {
		inner, outer := draw(), draw()
		got := document.Scope{Kind: document.ScopeListed, Shares: document.Intersect(inner, outer, people)}
		for _, who := range recipients {
			want := min(role(inner, who), role(outer, who))
			require.Equal(t, want, role(got, who), "%s by %v in %v: %v", who, inner, outer, got)
			let += want
		}
		names := map[string]bool{}
		for _, share := range got.Shares {
			require.False(t, names[share.Recipient], "%s is named once", share.Recipient)
			names[share.Recipient] = true
		}
	}
	assert.Positive(t, let, "the lists let somebody in")
}
