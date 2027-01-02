package contact_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var acme = grn.Org("acme")

func person(id string) string { return "grn:root/iam/user/" + id }
func team(id string) string   { return "grn:acme/iam/group/" + id }
func bot(id string) string    { return "grn:acme/iam/bot/" + id }
func seat(id string) string   { return "grn:acme/iam/seat/" + id }

// world is one organization's rows, and what the policy service refuses
// of anybody.
type world struct {
	// Store has what no test here calls.
	contact.Store
	entries     []contact.Entry
	groups      []contact.Group
	memberships []contact.Membership
	exchanged   map[string]time.Time

	refused map[contact.Question]bool
	down    bool
	// asked has each call to the policy service.
	asked [][]contact.Question
	// selected has each reading of entries.
	selected []contact.Selection
}

func (w *world) Entries(_ context.Context, _ grn.GRN, sel contact.Selection) ([]contact.Entry, error) {
	w.selected = append(w.selected, sel)
	var out []contact.Entry
	for _, e := range w.entries {
		if sel.PeopleOnly && e.Kind != contact.Person {
			continue
		}
		if sel.Every || slices.Contains(sel.Addresses, e.ID) || slices.Contains(sel.Addresses, e.GRN) || sel.Owner != "" && e.Owner == sel.Owner {
			out = append(out, e)
		}
	}
	return out, nil
}

func (w *world) Groups(context.Context, grn.GRN) ([]contact.Group, error) {
	return slices.Clone(w.groups), nil
}

func (w *world) EveryMembership(context.Context, grn.GRN) ([]contact.Membership, error) {
	return w.memberships, nil
}

func (w *world) Memberships(_ context.Context, _ grn.GRN, teams, members []string) ([]contact.Membership, error) {
	var out []contact.Membership
	for _, m := range w.memberships {
		if slices.Contains(teams, m.Team) || slices.Contains(members, m.Address) || slices.Contains(members, strings.Replace(m.Address, "/iam/seat/", "/iam/bot/reg-", 1)) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (w *world) Exchanged(context.Context, grn.GRN, string, time.Time) (map[string]time.Time, error) {
	return maps.Clone(w.exchanged), nil
}

// person adds a member called name to teams.
func (w *world) person(id, name string, teams ...string) {
	w.entries = append(w.entries, contact.NewPerson(person(id), name, "", false))
	w.join(person(id), teams...)
}

// membersBot adds the bot reg-<id> of owner's.
func (w *world) membersBot(id, name, owner string, teams ...string) {
	w.entries = append(w.entries, contact.NewSeat(contact.Seat{
		Address: seat(id), Bot: bot("reg-" + id), Name: name, ByMember: true, AnsweredFor: person(owner), AnsweredForName: "Owner " + owner,
	}))
	w.join(seat(id), teams...)
}

// declared adds a bot the organization declares.
func (w *world) declared(id, name, role string, teams ...string) {
	w.entries = append(w.entries, contact.NewDeclaredBot(bot(id), name, role, "", false))
	w.join(bot(id), teams...)
}

func (w *world) join(who string, teams ...string) {
	for _, t := range teams {
		w.memberships = append(w.memberships, contact.Membership{Team: team(t), Address: who})
	}
}

// team adds a team under parent, or at the top where that is empty.
func (w *world) team(id, name, parent string) {
	g := contact.Group{ID: team(id), Name: name}
	if parent != "" {
		g.Parent = team(parent)
	}
	w.groups = append(w.groups, g)
}

// refuse has the policy service refuse action on each.
func (w *world) refuse(action string, on ...string) {
	if w.refused == nil {
		w.refused = map[contact.Question]bool{}
	}
	for _, o := range on {
		w.refused[contact.Question{Action: action, On: o}] = true
	}
}

func (w *world) ask(_ context.Context, questions []contact.Question) ([]bool, error) {
	if w.down {
		return nil, errorx.New(errorx.KindUnavailable, "policy decision")
	}
	w.asked = append(w.asked, questions)
	out := make([]bool, len(questions))
	for i, q := range questions {
		out[i] = !w.refused[q]
	}
	return out, nil
}

func (w *world) asPerson(id string) contact.Caller {
	return contact.Caller{GRN: person(id), Ask: w.ask}
}

func (w *world) asBot(id, owner string) contact.Caller {
	return contact.Caller{GRN: bot(id), Bot: true, Owner: owner, Ask: w.ask}
}

func (w *world) list(t *testing.T, c contact.Caller) contact.List {
	t.Helper()
	list, err := contact.NewService(w).List(context.Background(), acme, c)
	require.NoError(t, err)
	return list
}

func (w *world) search(t *testing.T, c contact.Caller, s contact.Search) contact.Found {
	t.Helper()
	found, err := contact.NewService(w).Search(context.Background(), acme, c, s)
	require.NoError(t, err)
	return found
}

func ids(contacts []contact.Contact) []string {
	out := []string{}
	for _, c := range contacts {
		out = append(out, c.ID)
	}
	return out
}

func words(q ...string) contact.Search { return contact.Search{Wordings: q} }

// small is an organization of two teams under one, with people, a
// member's bot and declared ones.
func small() *world {
	w := &world{}
	w.team("company", "Company", "")
	w.team("pay", "Payments", "company")
	w.team("ops", "Operations", "company")
	w.person("kim", "Kim", "pay")
	w.person("lee", "Lee", "pay", "ops")
	w.person("park", "Park", "ops")
	w.membersBot("one", "Kim's helper", "kim", "pay")
	w.declared("refund", "Refunds", "refund a card payment that failed", "pay")
	w.declared("deploy", "Deploys", "roll out a release to production", "ops")
	return w
}

func TestList_IsTheTeamsMembersAndTheNearTeams(t *testing.T) {
	w := small()
	w.exchanged = map[string]time.Time{bot("refund"): time.Now()}

	list := w.list(t, w.asPerson("kim"))

	assert.Equal(t, []string{bot("refund"), seat("one"), person("lee")}, ids(list.Own),
		"the one written to lately first, then by name, and never the caller")
	assert.Equal(t, []string{team("company"), team("ops")}, ids(list.Teams), "above and then beside")
	assert.False(t, list.MoreOwn || list.MoreTeams)
	assert.Equal(t, []contact.Placed{{ID: team("pay"), Name: "Payments", Path: []string{"Company"}}}, list.Own[0].Teams)
	assert.Equal(t, []string{"Company"}, list.Teams[1].Path)
	assert.True(t, list.Presence)
}

func TestList_OfABotInNoTeamIsWhoAnswersForItAndTheTop(t *testing.T) {
	w := small()
	w.membersBot("two", "Scout", "park")

	list := w.list(t, w.asBot("reg-two", person("park")))

	assert.Equal(t, []string{person("park")}, ids(list.Own))
	assert.Equal(t, []string{team("company")}, ids(list.Teams))
}

func TestList_OfABotInTwoTeamsNamesNobodyTwice(t *testing.T) {
	w := small()
	w.membersBot("two", "Scout", "lee", "pay", "ops")

	list := w.list(t, w.asBot("reg-two", person("lee")))

	assert.ElementsMatch(t, []string{person("kim"), person("lee"), person("park"), seat("one"), bot("refund"), bot("deploy")}, ids(list.Own))
	assert.Equal(t, []string{team("company"), team("ops"), team("pay")}, ids(list.Teams))
}

// TestList_InATreeOf111Teams holds ADR-0396's count: a caller in the
// middle of three levels of ten is near its parent, the ten beneath and
// the nine beside, and nobody else.
func TestList_InATreeOf111Teams(t *testing.T) {
	w := &world{}
	w.team("t", "Top", "")
	for i := range 10 {
		mid := fmt.Sprintf("m%d", i)
		w.team(mid, "Middle "+mid, "t")
		for j := range 10 {
			w.team(fmt.Sprintf("%s-%d", mid, j), fmt.Sprintf("Leaf %s-%d", mid, j), mid)
		}
	}
	w.person("mid", "Mid", "m3")
	w.person("leaf", "Leaf", "m3-4")
	w.person("top", "Top", "t")
	w.person("none", "None")

	middle := w.list(t, w.asPerson("mid")).Teams
	assert.Len(t, middle, 20)
	assert.Equal(t, team("t"), middle[0].ID)
	assert.Equal(t, team("m3-0"), middle[1].ID)
	assert.Equal(t, team("m0"), middle[11].ID)
	assert.Len(t, w.list(t, w.asPerson("leaf")).Teams, 10)
	assert.Len(t, w.list(t, w.asPerson("top")).Teams, 10)
	assert.Equal(t, []string{team("t")}, ids(w.list(t, w.asPerson("none")).Teams))
}

// TestList_HidesATeamAboveWithNoSign holds ADR-0409 decision 2: what
// stood under a team the caller may not read is at the top for them.
func TestList_HidesATeamAboveWithNoSign(t *testing.T) {
	w := small()
	w.team("sales", "Sales", "")
	w.refuse(org.ActionGroupRead, team("company"))

	list := w.list(t, w.asPerson("kim"))

	assert.Equal(t, []string{team("ops"), team("sales")}, ids(list.Teams), "beside it stand those at the top")
	for _, c := range list.Teams {
		assert.Empty(t, c.Path)
	}
	assert.Empty(t, list.Own[0].Teams[0].Path)
}

func TestList_AHiddenTeamOfTheCallersMakesNobodyOwn(t *testing.T) {
	for _, action := range []string{org.ActionGroupRead, org.ActionGroupMemberList} {
		w := small()
		w.refuse(action, team("pay"))

		list := w.list(t, w.asPerson("kim"))

		assert.Equal(t, []string{seat("one")}, ids(list.Own), "%s: the bot the caller answers for alone", action)
		assert.Empty(t, list.Own[0].Teams, action)
		assert.Equal(t, []string{team("company")}, ids(list.Teams), "%s: as one in no team", action)
	}
}

func TestList_SaysThereAreMoreThanThirty(t *testing.T) {
	w := small()
	for i := range 40 {
		w.person(fmt.Sprintf("p%02d", i), fmt.Sprintf("P%02d", i), "pay")
	}
	list := w.list(t, w.asPerson("kim"))
	assert.Len(t, list.Own, contact.MaxListed)
	assert.True(t, list.MoreOwn)

	w.refuse(org.ActionOrgMemberList, acme.String())
	list = w.list(t, w.asPerson("kim"))
	assert.Equal(t, []string{seat("one"), bot("refund")}, ids(list.Own))
	assert.False(t, list.MoreOwn, "those kept from the caller are not told of")
	assert.False(t, list.Own[0].AnswersFor, "nor is a member named as who answers for a bot")
}

func TestForbid_TakesAnEntryOutEverywhere(t *testing.T) {
	for name, tt := range map[string]struct {
		action, on, gone string
	}{
		"a bot":            {org.ActionBotRead, bot("refund"), bot("refund")},
		"a member's bot":   {org.ActionBotRead, bot("reg-one"), seat("one")},
		"a bot unwritable": {message.ActionSend, bot("refund"), bot("refund")},
		"a team":           {org.ActionGroupRead, team("ops"), team("ops")},
	} {
		t.Run(name, func(t *testing.T) {
			w := small()
			w.membersBot("two", "Scout", "lee", "pay")
			me := w.asBot("reg-two", person("lee"))
			everywhere := func() []string {
				list := w.list(t, me)
				looked, err := contact.NewService(w).Lookup(context.Background(), acme, me, []string{tt.gone})
				require.NoError(t, err)
				all := slices.Concat(ids(list.Own), ids(list.Teams), slices.Collect(maps.Keys(looked.At)))
				for _, q := range []string{"Refunds", "Kim's helper", "Operations"} {
					all = append(all, ids(w.search(t, me, words(q)).Contacts)...)
				}
				return all
			}
			require.Contains(t, everywhere(), tt.gone, "control")

			w.refuse(tt.action, tt.on)

			assert.NotContains(t, everywhere(), tt.gone)
		})
	}
}

func TestSearch_MoreCountsOnlyWhomTheCallerMaySee(t *testing.T) {
	w := small()
	for i := range 8 {
		w.declared(fmt.Sprintf("ledger-%d", i), fmt.Sprintf("Ledger %d", i), "keep the ledger of invoices")
	}
	found := w.search(t, w.asPerson("kim"), words("ledger of invoices"))
	assert.Len(t, found.Contacts, 5)
	assert.True(t, found.More)
	assert.Equal(t, "close", found.Contacts[0].Match)

	w.refuse(org.ActionBotRead, bot("ledger-0"), bot("ledger-1"), bot("ledger-2"))
	found = w.search(t, w.asPerson("kim"), words("ledger of invoices"))
	assert.Len(t, found.Contacts, 5, "the page is filled from those that are left")
	assert.False(t, found.More)
}

// TestSearch_AHiddenTeamFindsNobody holds ADR-0409 decision 1.
func TestSearch_AHiddenTeamFindsNobody(t *testing.T) {
	for _, action := range []string{org.ActionGroupRead, org.ActionGroupMemberList} {
		w := small()
		w.team("acquire", "Zephyr", "company")
		w.join(person("park"), "acquire")
		found := w.search(t, w.asPerson("kim"), words("Zephyr"))
		require.Contains(t, ids(found.Contacts), person("park"), "control")

		w.refuse(action, team("acquire"))

		found = w.search(t, w.asPerson("kim"), words("Zephyr"))
		assert.NotContains(t, ids(found.Contacts), person("park"), action)
		found = w.search(t, w.asPerson("kim"), words("Park"))
		at := slices.IndexFunc(found.Contacts, func(c contact.Contact) bool { return c.ID == person("park") })
		require.GreaterOrEqual(t, at, 0)
		assert.Equal(t, []contact.Placed{{ID: team("ops"), Name: "Operations", Path: []string{"Company"}}}, found.Contacts[at].Teams)
	}
}

// TestSearch_AHiddenTeamOfTheCallersOrdersNothing has two that fit
// alike, one of them in a team of the caller's.
func TestSearch_AHiddenTeamOfTheCallersOrdersNothing(t *testing.T) {
	w := small()
	w.declared("a-audit", "Audit A", "audit the books")
	w.declared("z-audit", "Audit Z", "audit the books", "pay")
	first := func() string { return w.search(t, w.asPerson("kim"), words("audit the books")).Contacts[0].ID }
	require.Equal(t, bot("z-audit"), first(), "control")

	w.refuse(org.ActionGroupMemberList, team("pay"))

	assert.Equal(t, bot("a-audit"), first())
}

func TestSearch_InATeam(t *testing.T) {
	w := small()
	w.team("night", "Night shift", "ops")
	w.person("choi", "Choi", "night")

	found := w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops")})
	assert.Equal(t, []string{bot("deploy"), person("lee"), person("park"), team("night")}, ids(found.Contacts),
		"its members by name and then the teams directly beneath")
	assert.Empty(t, found.Contacts[0].Match)

	found = w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops"), Wordings: []string{"Choi"}})
	assert.Equal(t, []string{person("choi")}, ids(found.Contacts), "from all beneath")
	found = w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops"), Wordings: []string{"Kim"}})
	assert.Empty(t, found.Contacts, "and from nowhere else")
	found = w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops"), Kind: contact.Person})
	assert.Equal(t, []string{person("lee"), person("park")}, ids(found.Contacts))

	w.refuse(org.ActionGroupMemberList, team("ops"))
	found = w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops")})
	assert.Equal(t, []string{team("night")}, ids(found.Contacts), "whose members are not to be seen")

	w.refuse(org.ActionGroupRead, team("night"))
	found = w.search(t, w.asPerson("kim"), contact.Search{Team: team("ops"), Wordings: []string{"Choi"}})
	assert.Empty(t, found.Contacts, "a hidden team ends what is beneath")

	for _, s := range []contact.Search{{Team: team("night")}, {Team: team("nowhere")}, {Team: team("night"), Wordings: []string{"Choi"}}} {
		_, err := contact.NewService(w).Search(context.Background(), acme, w.asPerson("kim"), s)
		assert.ErrorIs(t, err, contact.ErrTeamNotFound)
	}
}

// TestSearch_ATeamThatIsNotThereIsAskedAboutToo has the policy service
// permit everything, a team of another organization included.
func TestSearch_ATeamThatIsNotThereIsAskedAboutToo(t *testing.T) {
	w := small()
	for _, id := range []string{team("nowhere"), "grn:other/iam/group/ops"} {
		for _, s := range []contact.Search{{Team: id}, {Team: id, Wordings: []string{"Lee"}}} {
			w.down, w.asked = false, nil
			_, err := contact.NewService(w).Search(context.Background(), acme, w.asPerson("kim"), s)
			assert.ErrorIs(t, err, contact.ErrTeamNotFound)
			require.Len(t, w.asked, 1)
			for _, action := range []string{org.ActionGroupRead, org.ActionGroupMemberList} {
				assert.Contains(t, w.asked[0], contact.Question{Action: action, On: id})
			}

			w.down = true
			_, err = contact.NewService(w).Search(context.Background(), acme, w.asPerson("kim"), s)
			assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err), "as one that is there")
		}
	}
}

func TestSearch_TellsTwoOfOneNameApart(t *testing.T) {
	w := small()
	w.membersBot("two", "Refunds", "park")
	found := w.search(t, w.asPerson("kim"), words("Refunds"))
	require.Len(t, found.Contacts, 2)
	assert.True(t, found.Contacts[0].Alike && found.Contacts[1].Alike)

	w.refuse(org.ActionBotRead, bot("reg-two"))
	found = w.search(t, w.asPerson("kim"), words("Refunds"))
	require.Len(t, found.Contacts, 1)
	assert.False(t, found.Contacts[0].Alike, "nobody the caller may not see is told of")
}

// TestSearch_TellsOfALookAlikeBehindManyHiddenOnes has more of one name
// that the caller may not see than are asked about at once.
func TestSearch_TellsOfALookAlikeBehindManyHiddenOnes(t *testing.T) {
	w := small()
	for i := range 50 {
		id := fmt.Sprintf("a%02d", i)
		w.declared(id, "Night desk", "")
		w.refuse(org.ActionBotRead, bot(id))
	}
	w.declared("y", "Night desk", "")
	w.declared("z", "Night desk", "")
	look := func() []contact.Contact {
		looked, err := contact.NewService(w).Lookup(context.Background(), acme, w.asPerson("kim"), []string{bot("z")})
		require.NoError(t, err)
		return slices.Collect(maps.Values(looked.At))
	}
	found := look()
	require.Len(t, found, 1)
	assert.True(t, found[0].Alike)

	w.refuse(org.ActionBotRead, bot("y"))
	found = look()
	require.Len(t, found, 1)
	assert.False(t, found[0].Alike, "where none of them may be seen")
}

// TestList_AsksAboutSoManyLookAlikesInAllAndNoMore has thirty entries
// that each look like a hundred others the caller may not see.
func TestList_AsksAboutSoManyLookAlikesInAllAndNoMore(t *testing.T) {
	w := small()
	hidden := map[string]bool{}
	var listed []string
	for i := range 30 {
		name := "Desk " + strings.Repeat("x", i+1)
		listed = append(listed, bot(fmt.Sprintf("own%02d", i)))
		w.declared(fmt.Sprintf("own%02d", i), name, "")
		for n := range 100 {
			id := fmt.Sprintf("h%02d-%02d", i, n)
			w.declared(id, name, "")
			w.refuse(org.ActionBotRead, bot(id))
			hidden[bot(id)] = true
		}
	}
	about, calls := map[string]bool{}, 0
	who := w.asPerson("kim")
	ask := who.Ask
	who.Ask = func(ctx context.Context, questions []contact.Question) ([]bool, error) {
		calls++
		for _, q := range questions {
			if hidden[q.On] {
				about[q.On] = true
			}
		}
		return ask(ctx, questions)
	}
	looked, err := contact.NewService(w).Lookup(context.Background(), acme, who, listed)
	require.NoError(t, err)
	require.Len(t, looked.At, 30)
	for id, c := range looked.At {
		assert.False(t, c.Alike, id)
	}
	assert.Len(t, about, 1000)
	assert.LessOrEqual(t, calls, 4, "the first of each are asked about with everything else")
}

// TestSearch_KeepsTheOneCalledSoPastTheFirstRound has more who do the
// work than one round asks about, and one called what was asked.
func TestSearch_KeepsTheOneCalledSoPastTheFirstRound(t *testing.T) {
	w := small()
	for i := range 400 {
		w.declared(fmt.Sprintf("d%03d", i), fmt.Sprintf("Desk %03d", i), "translate documents")
	}
	w.membersBot("two", "Translate documents", "park")
	found := w.search(t, w.asPerson("kim"), words("translate documents"))
	require.Len(t, found.Contacts, 5)
	assert.Equal(t, seat("two"), found.Contacts[4].ID)
	assert.Equal(t, "name", found.Contacts[4].Match)
	assert.True(t, found.More)
}

func TestSearch_StopsAskingAtAThousand(t *testing.T) {
	w := small()
	for i := range 1300 {
		w.declared(fmt.Sprintf("d%04d", i), fmt.Sprintf("Desk %04d", i), "translate documents")
		w.refuse(org.ActionBotRead, bot(fmt.Sprintf("d%04d", i)))
	}
	found := w.search(t, w.asPerson("kim"), words("translate documents"))
	assert.Empty(t, found.Contacts)
	assert.False(t, found.More)
	asked := 0
	for _, call := range w.asked {
		for _, q := range call {
			if q.Action == org.ActionBotRead {
				asked++
			}
		}
	}
	assert.Equal(t, 1000, asked)
}

func TestSearch_RefusesWhatCannotBeLookedFor(t *testing.T) {
	w := small()
	long := string(slices.Repeat([]rune{'가'}, contact.MaxWording+1))
	for name, tt := range map[string]struct {
		search contact.Search
		want   error
	}{
		"nothing":           {contact.Search{}, contact.ErrNothingAsked},
		"an empty wording":  {words("card", "  "), contact.ErrWording},
		"a long wording":    {words(long), contact.ErrWording},
		"six wordings":      {words("a", "b", "c", "d", "e", "f"), contact.ErrWording},
		"a limit past what": {contact.Search{Wordings: []string{"a"}, Limit: 31}, contact.ErrLimit},
		"a limit below":     {contact.Search{Wordings: []string{"a"}, Limit: -1}, contact.ErrLimit},
	} {
		_, err := contact.NewService(w).Search(context.Background(), acme, w.asPerson("kim"), tt.search)
		assert.ErrorIs(t, err, tt.want, name)
	}
}

func TestLookup_LeavesOutWhatIsNotThereAndWhatIsNotSeenAlike(t *testing.T) {
	w := small()
	w.refuse(org.ActionBotRead, bot("deploy"))
	addresses := []string{
		seat("one"), bot("reg-one"), person("lee"), team("ops"), bot("deploy"),
		bot("nobody"), seat("nobody"), "grn:other/iam/seat/one", "grn:other/iam/group/ops", "nonsense",
	}
	addresses = append(addresses, "\x00", person("lee")+"\x00", team("ops")+"\x00", "grn:acme/iam/bot/\xff")
	looked, err := contact.NewService(w).Lookup(context.Background(), acme, w.asPerson("kim"), addresses)
	require.NoError(t, err)
	for _, sel := range w.selected {
		for _, id := range sel.Addresses {
			_, err := grn.Parse(id)
			assert.NoError(t, err, "only an address is read by: %q", id)
		}
	}
	assert.ElementsMatch(t, addresses[:4], slices.Collect(maps.Keys(looked.At)))
	assert.Equal(t, seat("one"), looked.At[bot("reg-one")].ID, "a member's bot is answered as its seat")
	assert.Equal(t, "Owner kim", looked.At[seat("one")].OwnerName)
	assert.True(t, looked.At[seat("one")].AnswersFor)

	for _, n := range []int{0, contact.MaxLookup + 1} {
		_, err := contact.NewService(w).Lookup(context.Background(), acme, w.asPerson("kim"), make([]string, n))
		assert.ErrorIs(t, err, contact.ErrAddresses)
	}
}

// TestVacantSeat_IsAContactThatIsAskedOnTheOrganization holds ADR-0394
// decision 14: no policy names a seat, so one with no bot is seen by who
// may read the organization's bots, and is sent nothing yet.
func TestVacantSeat_IsAContactThatIsAskedOnTheOrganization(t *testing.T) {
	w := small()
	w.entries = append(w.entries, contact.NewSeat(contact.Seat{
		Address: seat("empty"), Name: "Reviewer", Job: "Reads pulls", AnsweredFor: person("lee"), AnsweredForName: "Lee",
	}))
	w.join(seat("empty"), "ops")
	looked, err := contact.NewService(w).Lookup(context.Background(), acme, w.asPerson("kim"), []string{seat("empty")})
	require.NoError(t, err)
	e := looked.At[seat("empty")]
	assert.True(t, e.Vacant())
	assert.Equal(t, "Lee", e.OwnerName, "its keeper answers for it")
	assert.Empty(t, e.Accepts)
	require.Len(t, e.Teams, 1)
	assert.Equal(t, team("ops"), e.Teams[0].ID)

	w.refuse(org.ActionBotRead, acme.String())
	looked, err = contact.NewService(w).Lookup(context.Background(), acme, w.asPerson("kim"), []string{seat("empty"), seat("one")})
	require.NoError(t, err)
	assert.NotContains(t, looked.At, seat("empty"))
	assert.Contains(t, looked.At, seat("one"), "a filled one is asked on its bot")
}

func TestAccepts(t *testing.T) {
	w := small()
	w.membersBot("two", "Scout", "lee")
	all := []string{person("lee"), bot("refund"), seat("one"), team("ops"), person("kim"), seat("two")}
	accepts := func(c contact.Caller) map[string][]contact.Accepts {
		looked, err := contact.NewService(w).Lookup(context.Background(), acme, c, all)
		require.NoError(t, err)
		out := map[string][]contact.Accepts{}
		for id, found := range looked.At {
			out[id] = found.Accepts
		}
		return out
	}
	mail, chat, none := []contact.Accepts{contact.Mail}, []contact.Accepts{contact.Chat}, []contact.Accepts{}
	assert.Equal(t, map[string][]contact.Accepts{
		person("lee"): none, bot("refund"): {contact.Mail, contact.Chat}, seat("one"): mail, team("ops"): mail,
		person("kim"): none, seat("two"): mail,
	}, accepts(w.asPerson("kim")))
	assert.Equal(t, map[string][]contact.Accepts{
		person("lee"): chat, bot("refund"): mail, seat("one"): mail, team("ops"): mail,
		person("kim"): chat, seat("two"): none,
	}, accepts(w.asBot("reg-two", person("lee"))), "a bot sends itself nothing")

	w.refuse(org.ActionBotChat, bot("refund"))
	assert.Equal(t, mail, accepts(w.asPerson("kim"))[bot("refund")])
	w.refuse(message.ActionSend, team("ops"))
	assert.Equal(t, mail, accepts(w.asPerson("kim"))[team("ops")], "a person who may read a team may write to it")
	assert.Equal(t, none, accepts(w.asBot("reg-two", person("lee")))[team("ops")])

	for i := range w.entries {
		w.entries[i].Stopped = true
	}
	for id, got := range accepts(w.asBot("reg-two", person("lee"))) {
		assert.Empty(t, got, id)
	}
}

func TestAnswer_IsUnavailableWhereNothingIsDecided(t *testing.T) {
	w := small()
	w.down = true
	s, me := contact.NewService(w), w.asPerson("kim")
	_, listed := s.List(context.Background(), acme, me)
	_, searched := s.Search(context.Background(), acme, me, words("Kim"))
	_, looked := s.Lookup(context.Background(), acme, me, []string{person("lee")})
	for _, err := range []error{listed, searched, looked} {
		assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
	}
}

// TestSearch_AnswersTheRowsThereAreNow has a bot go and another renamed
// after what is matched was prepared.
func TestSearch_AnswersTheRowsThereAreNow(t *testing.T) {
	w := small()
	s := contact.NewService(w)
	_, err := s.Search(context.Background(), acme, w.asPerson("kim"), words("Refunds"))
	require.NoError(t, err)
	w.entries = slices.DeleteFunc(w.entries, func(e contact.Entry) bool { return e.ID == bot("refund") })
	for i := range w.entries {
		if w.entries[i].ID == bot("deploy") {
			w.entries[i].Name = "Releases"
		}
	}

	found, err := s.Search(context.Background(), acme, w.asPerson("kim"), words("Refunds"))
	require.NoError(t, err)
	assert.Empty(t, found.Contacts)
	found, err = s.Search(context.Background(), acme, w.asPerson("kim"), words("Deploys"))
	require.NoError(t, err)
	require.Len(t, found.Contacts, 1)
	assert.Equal(t, "Releases", found.Contacts[0].Name)
}

func TestNames_AreMaterial(t *testing.T) {
	t.Parallel()
	assert.Empty(t, contact.NewPerson(person("a"), "ada@example.com", "", false).Name)
	e := contact.NewSeat(contact.Seat{Address: seat("a"), Name: "He\u200blper", Job: "Reads\npulls", ByMember: true, AnsweredForName: "ada@example.com"})
	assert.Equal(t, "Helper", e.Name)
	assert.Empty(t, e.OwnerName)
	assert.Equal(t, "Reads pulls", e.About, "a job introduces a seat until somebody does")
	assert.True(t, e.AboutByMember)
	assert.False(t, contact.NewSeat(contact.Seat{Job: "Reads", ByMember: true, Intro: "Ask it."}).AboutByMember, "an introduction is an administrator's")

	role := contact.NewDeclaredBot(bot("d"), "D", "Answers\n  refunds\u202e "+string(slices.Repeat([]rune{'x'}, 300)), "", false).About
	assert.Equal(t, "Answers refunds ", role[:16])
	assert.Len(t, []rune(role), contact.MaxAbout)
}

// TestSearch_FindsBothATeamAndAPersonByTheirIntroductions has what
// somebody wrote matched and answered, a bot's in place of its role.
func TestSearch_FindsBothATeamAndAPersonByTheirIntroductions(t *testing.T) {
	t.Parallel()
	w := &world{}
	w.groups = []contact.Group{{ID: team("a"), Name: "Alpha", About: "Refunds over a thousand"}, {ID: team("b"), Name: "Beta"}}
	w.entries = []contact.Entry{
		contact.NewPerson(person("me"), "Me", "", false),
		contact.NewPerson(person("ada"), "Ada", "Answers for refunds", false),
		contact.NewDeclaredBot(bot("keeper"), "Keeper", "Writes invoices", "Sends refunds out", false),
	}
	find := func(words string) map[string]string {
		found, err := contact.NewService(w).Search(context.Background(), acme, w.asPerson("me"), contact.Search{Wordings: []string{words}})
		require.NoError(t, err)
		about := map[string]string{}
		for _, c := range found.Contacts {
			about[c.ID] = c.About
		}
		return about
	}
	assert.Equal(t, map[string]string{
		team("a"): "Refunds over a thousand", person("ada"): "Answers for refunds", bot("keeper"): "Sends refunds out",
	}, find("refunds"))
	assert.Empty(t, find("invoices"))
}
