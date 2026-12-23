package contact

import (
	"context"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/contacts"
	"github.com/garamsh/garam/lib/grn"
)

// view is one request's reading of an organization: the rows it read
// and what the caller was allowed. Nothing of it is kept past the
// request.
type view struct {
	service *Service
	org     grn.GRN
	caller  Caller
	// tree has every team, whether or not the caller may read it.
	tree *tree
	rows map[string]Entry
	// allowed has the answer to each question asked.
	allowed map[Question]bool
	// alikes are the look-alikes asked about.
	alikes map[string]bool
}

func (s *Service) view(ctx context.Context, orgGRN grn.GRN, c Caller) (*view, error) {
	groups, err := s.store.Groups(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	v := &view{service: s, org: orgGRN, caller: c, rows: map[string]Entry{}, allowed: map[Question]bool{}, alikes: map[string]bool{}}
	for i := range groups {
		groups[i].Name = naming.Shown(groups[i].Name)
		v.rows[groups[i].ID] = Entry{ID: groups[i].ID, Kind: Team, GRN: groups[i].ID, Name: groups[i].Name, About: groups[i].About}
	}
	v.tree = newTree(groups)
	return v, nil
}

// learn asks those of questions that were not asked yet.
func (v *view) learn(ctx context.Context, questions []Question) error {
	var asked []Question
	seen := map[Question]bool{}
	for _, q := range questions {
		if _, known := v.allowed[q]; !known && !seen[q] {
			seen[q] = true
			asked = append(asked, q)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	answers, err := v.caller.Ask(ctx, asked)
	if err != nil {
		return err
	}
	for i, q := range asked {
		v.allowed[q] = answers[i]
	}
	return nil
}

// may is what was answered to q, and false of one that was not asked.
func (v *view) may(q Question) bool { return v.allowed[q] }

func (v *view) mayReadTeam(id string) bool { return v.may(readTeam(id)) }

// mayLookIn says whether id is a team of the organization the caller
// may read.
func (v *view) mayLookIn(id string) bool {
	_, ok := v.tree.groups[id]
	return ok && v.mayReadTeam(id)
}

// mayReadMembers says whether the caller may see that somebody is in a
// team.
func (v *view) mayReadMembers(team string) bool {
	return v.mayReadTeam(team) && v.may(readMembers(team))
}

// atFirst are the questions about the organization itself.
func (v *view) atFirst() []Question { return []Question{readPeople(v.org), readPresence(v.org)} }

// visibly are the questions that decide whether e is among the caller's
// contacts (ADR-0394 decision 4).
func (v *view) visibly(e Entry) []Question {
	switch e.Kind {
	case Team:
		return []Question{readTeam(e.ID)}
	case Bot:
		if v.caller.Bot {
			return []Question{readBot(e.GRN), writeTo(e.GRN)}
		}
		return []Question{readBot(e.GRN)}
	}
	return []Question{readPeople(v.org)}
}

// visible says whether e is, once visibly was asked. An entry whose row
// is gone is not.
func (v *view) visible(id string) bool {
	e, ok := v.rows[id]
	return ok && !slices.ContainsFunc(v.visibly(e), func(q Question) bool { return !v.may(q) })
}

// kindOf is what the entry at an address is.
func (v *view) kindOf(id string) Kind {
	if _, ok := v.tree.groups[id]; ok {
		return Team
	}
	if g, err := grn.Parse(id); err == nil && g.ServiceType == user.ServiceType {
		return Person
	}
	return Bot
}

// read reads the members and bots sel names, and answers them.
func (v *view) read(ctx context.Context, sel Selection) ([]Entry, error) {
	if len(sel.GRNs) == 0 && sel.Owner == "" {
		return nil, nil
	}
	rows, err := v.service.store.Entries(ctx, v.org, sel)
	if err != nil {
		return nil, err
	}
	for _, e := range rows {
		v.rows[e.ID] = e
	}
	return rows, nil
}

func (v *view) memberships(ctx context.Context, teams, members []string) ([]Membership, error) {
	if len(teams) == 0 && len(members) == 0 {
		return nil, nil
	}
	return v.service.store.Memberships(ctx, v.org, teams, members)
}

// ownTeams are those of the caller's teams it may see it is in.
func (v *view) ownTeams(own []Membership) []string {
	var teams []string
	for _, m := range own {
		if m.Member == v.caller.GRN && v.mayReadMembers(m.Team) {
			teams = append(teams, m.Team)
		}
	}
	return teams
}

// recent answers the addresses the caller exchanged mail or a task with
// lately, and when last.
func (v *view) recent(ctx context.Context) (map[string]time.Time, error) {
	exchanged, err := v.service.store.Exchanged(ctx, v.org, v.caller.GRN, v.service.now().Add(-recentFor))
	if err != nil {
		return nil, err
	}
	at := make(map[string]time.Time, len(exchanged))
	for who, when := range exchanged {
		at[AddressOf(who)] = when
	}
	return at, nil
}

// answer is the first n of found that the caller may see, and whether
// another is. It asks about the best first, askedAtOnce in a round and
// askedInAll before it stops looking, so that what is refused is as if
// it had not been found (ADR-0394 decision 5).
func (v *view) answer(ctx context.Context, found []contacts.Found, n int) ([]Contact, bool, error) {
	asked := 0
	// known are those asked about. What was refused leaves found, so one
	// that is known and still there is one the caller may see.
	known := map[string]bool{}
	for {
		page := contacts.Page(found, n)
		unknown := func(f contacts.Found) bool { return !known[f.ID] }
		seen := 0
		for _, f := range found {
			if known[f.ID] {
				seen++
			}
		}
		if !slices.ContainsFunc(page, unknown) && (seen > n || seen == len(found)) {
			return v.detail(ctx, page, seen > n)
		}
		if asked == askedInAll {
			found = slices.DeleteFunc(found, unknown)
			return v.detail(ctx, contacts.Page(found, n), len(found) > n)
		}
		var round []string
		for _, f := range slices.Concat(page, found) {
			if !known[f.ID] && len(round) < min(askedAtOnce, askedInAll-asked) {
				known[f.ID] = true
				round = append(round, f.ID)
			}
		}
		asked += len(round)
		if err := v.askAbout(ctx, round, nil); err != nil {
			return nil, false, err
		}
		found = slices.DeleteFunc(found, func(f contacts.Found) bool { return known[f.ID] && !v.visible(f.ID) })
	}
}

// askAbout reads the rows at ids as they are now and asks who of them
// the caller may see, together with asked.
func (v *view) askAbout(ctx context.Context, ids []string, asked []Question) error {
	sel := Selection{}
	for _, id := range ids {
		if _, have := v.rows[id]; have {
			continue
		}
		g, err := grn.Parse(id)
		if err != nil {
			continue
		}
		if IsSeat(g) {
			g = BotIn(v.org, g.Identifier)
		}
		sel.GRNs = append(sel.GRNs, g.String())
	}
	if _, err := v.read(ctx, sel); err != nil {
		return err
	}
	for _, id := range ids {
		if e, ok := v.rows[id]; ok {
			asked = append(asked, v.visibly(e)...)
		}
	}
	return v.learn(ctx, asked)
}

// detail is what else the caller may be told of the entries answered.
func (v *view) detail(ctx context.Context, page []contacts.Found, more bool) ([]Contact, bool, error) {
	out := make([]Contact, len(page))
	if len(page) == 0 {
		return out, more, nil
	}
	index, err := v.service.index(ctx, v.org)
	if err != nil {
		return nil, false, err
	}
	var members []string
	for _, f := range page {
		if e := v.rows[f.ID]; e.Kind != Team {
			members = append(members, e.GRN)
		}
	}
	memberships, err := v.memberships(ctx, nil, members)
	if err != nil {
		return nil, false, err
	}
	in := map[string][]string{}
	asked := []Question{}
	named := func(team string) {
		asked = append(asked, readTeam(team))
		for _, up := range v.tree.above(team) {
			asked = append(asked, readTeam(up))
		}
	}
	for _, m := range memberships {
		if _, ok := v.tree.groups[m.Team]; ok {
			in[m.Member] = append(in[m.Member], m.Team)
			asked = append(asked, readMembers(m.Team))
			named(m.Team)
		}
	}
	for _, f := range page {
		e := v.rows[f.ID]
		if e.Kind == Team {
			named(e.ID)
			if v.caller.Bot {
				asked = append(asked, writeTo(e.ID))
			}
		}
		if e.Kind == Bot && e.Owner == "" && !v.caller.Bot {
			asked = append(asked, chatBot(e.GRN))
		}
	}
	alike, err := v.alike(ctx, index, page, asked)
	if err != nil {
		return nil, false, err
	}
	for i, f := range page {
		e := v.rows[f.ID]
		out[i] = Contact{
			Entry: e, Match: string(f.Match), Teams: []Placed{}, Accepts: v.accepts(e),
			Alike:      alike[e.ID],
			AnswersFor: e.Owner != "" && v.may(readPeople(v.org)),
		}
		if e.Kind == Team {
			out[i].Path = v.tree.path(e.ID, v.mayReadTeam)
		}
		for _, team := range in[e.GRN] {
			if v.mayReadMembers(team) {
				out[i].Teams = append(out[i].Teams, Placed{
					ID: team, Name: v.tree.groups[team].Name, Path: v.tree.path(team, v.mayReadTeam),
				})
			}
		}
	}
	return out, more, nil
}

// alike says of which of page another the caller may see has a name
// that looks the same, and asks asked with its first round. It asks
// about alikeAsked of each at once until one is seen, and about no more
// than alikeInAll in a request: past that none is said to be, as where
// none is seen, so it tells nothing of how many are hidden.
func (v *view) alike(
	ctx context.Context, index *contacts.Index, page []contacts.Found, asked []Question,
) (map[string]bool, error) {
	seen, left := map[string]bool{}, map[string][]string{}
	for _, f := range page {
		left[f.ID] = index.LookAlikes(f.ID)
	}
	for {
		var round []string
		asking := map[string]int{}
		for _, f := range page {
			n := v.takeAlikes(left[f.ID])
			asking[f.ID] = n
			round = append(round, left[f.ID][:n]...)
		}
		if err := v.askAbout(ctx, round, asked); err != nil {
			return nil, err
		}
		if len(round) == 0 {
			return seen, nil
		}
		asked = nil
		for id, n := range asking {
			looks := left[id]
			left[id] = looks[n:]
			if slices.ContainsFunc(looks[:n], v.visible) {
				seen[id], left[id] = true, nil
			}
		}
	}
}

// takeAlikes is how many of looks the next round asks about. One that
// was asked about before counts once.
func (v *view) takeAlikes(looks []string) int {
	for i, id := range looks[:min(len(looks), alikeAsked)] {
		if !v.alikes[id] && len(v.alikes) == alikeInAll {
			return i
		}
		v.alikes[id] = true
	}
	return min(len(looks), alikeAsked)
}

// accepts is what the caller may send e. A person who may read a team
// may write to it, and one person is told of no way to another.
func (v *view) accepts(e Entry) []Accepts {
	out := []Accepts{}
	if e.Stopped || e.GRN == v.caller.GRN {
		return out
	}
	switch {
	case e.Kind == Person && v.caller.Bot:
		out = append(out, Chat)
	case e.Kind == Team && (!v.caller.Bot || v.may(writeTo(e.ID))):
		out = append(out, Mail)
	case e.Kind == Bot:
		out = append(out, Mail)
		if v.may(chatBot(e.GRN)) {
			out = append(out, Chat)
		}
	}
	return out
}
