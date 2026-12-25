package contact

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/contacts"
	"github.com/garamsh/garam/lib/grn"
)

// Service answers the contacts of an organization's members and bots.
type Service struct {
	store Store
	now   func() time.Time

	building singleflight.Group
	mu       sync.Mutex
	indexes  map[grn.GRN]kept
}

// kept is what is prepared for matching, and until when.
type kept struct {
	index *contacts.Index
	until time.Time
}

// NewService constructs a Service over store.
func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now, indexes: map[grn.GRN]kept{}}
}

// index answers what is prepared to match the entries of an
// organization, at most indexFor old. It is the same for every caller
// and only finds: what is answered is read again (ADR-0394 decision 1).
func (s *Service) index(ctx context.Context, orgGRN grn.GRN) (*contacts.Index, error) {
	s.mu.Lock()
	have, ok := s.indexes[orgGRN]
	s.mu.Unlock()
	if ok && s.now().Before(have.until) {
		return have.index, nil
	}
	// The request that came first builds it for those that wait, so its
	// going away does not fail them.
	building := s.building.DoChan(orgGRN.String(), func() (any, error) {
		until := s.now().Add(indexFor)
		index, err := s.build(context.WithoutCancel(ctx), orgGRN)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		maps.DeleteFunc(s.indexes, func(_ grn.GRN, k kept) bool { return !s.now().Before(k.until) })
		s.indexes[orgGRN] = kept{index: index, until: until}
		return index, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case built := <-building:
		if built.Err != nil {
			return nil, built.Err
		}
		return built.Val.(*contacts.Index), nil
	}
}

func (s *Service) build(ctx context.Context, orgGRN grn.GRN) (*contacts.Index, error) {
	rows, err := s.store.Entries(ctx, orgGRN, Selection{Every: true})
	if err != nil {
		return nil, err
	}
	groups, err := s.store.Groups(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	memberships, err := s.store.EveryMembership(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	named := make(map[string]contacts.Team, len(groups))
	entries := make([]contacts.Entry, 0, len(rows)+len(groups))
	for _, g := range groups {
		named[g.ID] = contacts.Team{ID: g.ID, Name: naming.Shown(g.Name)}
		entries = append(entries, contacts.Entry{ID: g.ID, Name: naming.Shown(g.Name), About: g.About, Team: true, ByOrganization: true})
	}
	in := map[string][]contacts.Team{}
	for _, m := range memberships {
		if t, ok := named[m.Team]; ok {
			in[m.Address] = append(in[m.Address], t)
		}
	}
	for _, e := range rows {
		entries = append(entries, contacts.Entry{
			ID: e.ID, Name: e.Name, About: e.About, Teams: in[e.ID],
			ByOrganization: e.Kind == Bot && !e.ByMember,
		})
	}
	return contacts.NewIndex(entries), nil
}

// List answers what is near the caller.
func (s *Service) List(ctx context.Context, orgGRN grn.GRN, c Caller) (List, error) {
	v, err := s.view(ctx, orgGRN, c)
	if err != nil {
		return List{}, err
	}
	own, err := v.memberships(ctx, nil, []string{c.GRN})
	if err != nil {
		return List{}, err
	}
	asked := v.atFirst()
	for id := range v.tree.groups {
		asked = append(asked, readTeam(id))
	}
	for _, m := range own {
		asked = append(asked, readMembers(m.Team))
	}
	if err := v.learn(ctx, asked); err != nil {
		return List{}, err
	}
	teams := v.ownTeams(own)
	recent, err := v.recent(ctx)
	if err != nil {
		return List{}, err
	}
	out := List{Presence: v.may(readPresence(orgGRN))}
	if out.Own, out.MoreOwn, err = v.listOwn(ctx, teams, recent); err != nil {
		return List{}, err
	}
	if out.Teams, out.MoreTeams, err = v.listTeams(ctx, teams, recent); err != nil {
		return List{}, err
	}
	return out, nil
}

// listOwn answers the members of teams, whom the caller answers for and
// who answers for the caller.
func (v *view) listOwn(ctx context.Context, teams []string, recent map[string]time.Time) ([]Contact, bool, error) {
	members, err := v.memberships(ctx, teams, nil)
	if err != nil {
		return nil, false, err
	}
	sel := Selection{}
	for _, m := range members {
		sel.Addresses = append(sel.Addresses, m.Address)
	}
	if v.caller.Bot {
		sel.Addresses = append(sel.Addresses, v.caller.Owner)
	} else {
		sel.Owner = v.caller.GRN
	}
	rows, err := v.read(ctx, sel)
	if err != nil {
		return nil, false, err
	}
	rows = slices.DeleteFunc(rows, func(e Entry) bool { return e.GRN == v.caller.GRN })
	slices.SortFunc(rows, func(a, b Entry) int {
		return cmp.Or(recent[b.ID].Compare(recent[a.ID]), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return v.answer(ctx, inOrder(rows), MaxListed)
}

// listTeams answers the teams near teams, and those the caller
// exchanged something with.
func (v *view) listTeams(ctx context.Context, teams []string, recent map[string]time.Time) ([]Contact, bool, error) {
	read := v.tree.read(v.mayReadTeam)
	sides := read.near(teams)
	for id := range recent {
		if _, ok := read.groups[id]; ok {
			if _, near := sides[id]; !near {
				sides[id] = sideElsewhere
			}
		}
	}
	rows := make([]Entry, 0, len(sides))
	for id := range sides {
		rows = append(rows, v.rows[id])
	}
	slices.SortFunc(rows, func(a, b Entry) int {
		return cmp.Or(recent[b.ID].Compare(recent[a.ID]), cmp.Compare(sides[a.ID], sides[b.ID]),
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return v.answer(ctx, inOrder(rows), MaxListed)
}

// Search answers who fits what is looked for, the best first.
func (s *Service) Search(ctx context.Context, orgGRN grn.GRN, c Caller, search Search) (Found, error) {
	search, err := search.prepare()
	if err != nil {
		return Found{}, err
	}
	v, err := s.view(ctx, orgGRN, c)
	if err != nil {
		return Found{}, err
	}
	asked := v.atFirst()
	if search.Team != "" {
		// One that is not there is asked about too, so that nothing tells
		// it from one the caller may not read.
		asked = append(asked, readTeam(search.Team), readMembers(search.Team))
		for _, id := range v.tree.under(search.Team) {
			asked = append(asked, readTeam(id))
			if len(search.Wordings) > 0 {
				asked = append(asked, readMembers(id))
			}
		}
	}
	var found []contacts.Found
	if len(search.Wordings) == 0 {
		found, err = v.standing(ctx, search, asked)
	} else {
		found, err = v.matching(ctx, search, asked)
	}
	if err != nil {
		return Found{}, err
	}
	out := Found{Presence: v.may(readPresence(orgGRN))}
	out.Contacts, out.More, err = v.answer(ctx, found, search.Limit)
	return out, err
}

// standing answers the members of the team looked in and then the teams
// directly beneath it, each by name.
func (v *view) standing(ctx context.Context, search Search, asked []Question) ([]contacts.Found, error) {
	if err := v.learn(ctx, asked); err != nil {
		return nil, err
	}
	if !v.mayLookIn(search.Team) {
		return nil, ErrTeamNotFound
	}
	var rows []Entry
	if v.may(readMembers(search.Team)) && search.Kind != Team {
		members, err := v.memberships(ctx, []string{search.Team}, nil)
		if err != nil {
			return nil, err
		}
		sel := Selection{}
		for _, m := range members {
			sel.Addresses = append(sel.Addresses, m.Address)
		}
		if rows, err = v.read(ctx, sel); err != nil {
			return nil, err
		}
	}
	for _, id := range v.tree.read(v.mayReadTeam).beneath[search.Team] {
		rows = append(rows, v.rows[id])
	}
	rows = slices.DeleteFunc(rows, func(e Entry) bool { return search.Kind != "" && e.Kind != search.Kind })
	slices.SortFunc(rows, func(a, b Entry) int {
		return cmp.Or(compareBool(a.Kind == Team, b.Kind == Team), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return inOrder(rows), nil
}

// matching answers the entries that fit the wordings, by those of their
// teams alone that the caller may see they are in.
func (v *view) matching(ctx context.Context, search Search, asked []Question) ([]contacts.Found, error) {
	index, err := v.service.index(ctx, v.org)
	if err != nil {
		return nil, err
	}
	own, err := v.memberships(ctx, nil, []string{v.caller.GRN})
	if err != nil {
		return nil, err
	}
	named := index.TeamsNamed(search.Wordings...)
	for _, id := range named {
		asked = append(asked, readTeam(id), readMembers(id))
	}
	for _, m := range own {
		asked = append(asked, readTeam(m.Team), readMembers(m.Team))
	}
	if err := v.learn(ctx, asked); err != nil {
		return nil, err
	}
	among, err := v.among(ctx, search)
	if err != nil {
		return nil, err
	}
	q := contacts.Query{Wordings: search.Wordings, Teams: map[string]bool{}, Own: map[string]bool{}, Among: among}
	for _, id := range named {
		q.Teams[id] = v.mayReadMembers(id)
	}
	teams := v.ownTeams(own)
	members, err := v.memberships(ctx, teams, nil)
	if err != nil {
		return nil, err
	}
	for _, id := range teams {
		q.Own[id] = true
	}
	for _, m := range members {
		q.Own[m.Address] = true
	}
	if q.Recent, err = v.recent(ctx); err != nil {
		return nil, err
	}
	return index.Find(q), nil
}

// among says which entries a search is among: those of its kind and in
// its team, and no person where the caller may see none.
func (v *view) among(ctx context.Context, search Search) (func(id string) bool, error) {
	var in map[string]bool
	if search.Team != "" {
		if !v.mayLookIn(search.Team) {
			return nil, ErrTeamNotFound
		}
		in = map[string]bool{}
		beneath := v.tree.read(v.mayReadTeam).under(search.Team)
		for _, id := range beneath {
			in[id] = true
		}
		shown := slices.DeleteFunc(append(beneath, search.Team), func(id string) bool { return !v.mayReadMembers(id) })
		members, err := v.memberships(ctx, shown, nil)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			in[m.Address] = true
		}
	}
	return func(id string) bool {
		kind := v.kindOf(id)
		return (search.Kind == "" || kind == search.Kind) && (in == nil || in[id]) &&
			(kind != Person || v.may(readPeople(v.org)))
	}, nil
}

// Lookup answers the contacts at addresses, leaving out what names
// nothing and what the caller may not see alike.
func (s *Service) Lookup(ctx context.Context, orgGRN grn.GRN, c Caller, addresses []string) (Looked, error) {
	if len(addresses) == 0 || len(addresses) > MaxLookup {
		return Looked{}, ErrAddresses
	}
	v, err := s.view(ctx, orgGRN, c)
	if err != nil {
		return Looked{}, err
	}
	sel := Selection{}
	for _, a := range addresses {
		if _, err := grn.Parse(a); err == nil {
			sel.Addresses = append(sel.Addresses, a)
		}
	}
	read, err := v.read(ctx, sel)
	if err != nil {
		return Looked{}, err
	}
	// A member's bot may be named by its own GRN, and is at its seat.
	at := map[string]string{}
	for _, e := range read {
		if !e.Vacant() {
			at[e.GRN] = e.ID
		}
	}
	addressOf := func(a string) string { return cmp.Or(at[a], a) }
	var rows []Entry
	for _, a := range addresses {
		if e, ok := v.rows[addressOf(a)]; ok && !slices.ContainsFunc(rows, func(r Entry) bool { return r.ID == e.ID }) {
			rows = append(rows, e)
		}
	}
	if err := v.learn(ctx, v.atFirst()); err != nil {
		return Looked{}, err
	}
	answered, _, err := v.answer(ctx, inOrder(rows), len(rows))
	if err != nil {
		return Looked{}, err
	}
	out := Looked{At: map[string]Contact{}, Presence: v.may(readPresence(orgGRN))}
	for _, a := range addresses {
		for _, found := range answered {
			if found.ID == addressOf(a) {
				out.At[a] = found
			}
		}
	}
	return out, nil
}

// inOrder makes rows what answer takes.
func inOrder(rows []Entry) []contacts.Found {
	found := make([]contacts.Found, len(rows))
	for i, e := range rows {
		found[i].ID = e.ID
	}
	return found
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

func readPeople(orgGRN grn.GRN) Question   { return Question{org.ActionOrgMemberList, orgGRN.String()} }
func readPresence(orgGRN grn.GRN) Question { return Question{org.ActionPresenceRead, orgGRN.String()} }
func readTeam(id string) Question          { return Question{org.ActionGroupRead, id} }
func readMembers(team string) Question     { return Question{org.ActionGroupMemberList, team} }
func readBot(bot string) Question          { return Question{org.ActionBotRead, bot} }
func writeTo(id string) Question           { return Question{message.ActionSend, id} }
func chatBot(bot string) Question          { return Question{org.ActionBotChat, bot} }
