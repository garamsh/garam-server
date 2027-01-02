package integration_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func (w mailWorld) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), query, args...)
	require.NoError(t, err)
}

func byID(entries []contact.Entry) map[string]contact.Entry {
	out := map[string]contact.Entry{}
	for _, e := range entries {
		out[e.ID] = e
	}
	return out
}

// TestContactStore_ReadsTheOrganizationsRows holds what an entry is
// read from: each of the organization's own and none of another's, a
// bot by what stops it, and an ended or a deleted one not at all.
func TestContactStore_ReadsTheOrganizationsRows(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contacts")
	s := contactpg.New(w.pool, keySpace(t, w.pool))
	mailed := grnOf("user", "contacts-mailed")
	require.NoError(t, w.users.Create(ctx, user.New(mailed, "Cy")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, mailed, org.RoleMember)))
	w.exec(t, `UPDATE users SET nickname = 'cy@example.com' WHERE grn = $1`, mailed.String())
	w.exec(t, `UPDATE bot_declarations SET object = $2 WHERE id = $1`, w.declared.Identifier,
		json.RawMessage(`{"spec":{"persona":{"role":"Answers questions\nabout refunds"}}}`))

	entries, err := s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	all := byID(entries)
	seat := w.seatOf(w.registered).String()
	assert.Len(t, all, 6)
	assert.Equal(t, contact.Entry{ID: w.owner.String(), Kind: contact.Person, GRN: w.owner.String(), Name: "Ada", ByMember: true, AboutByMember: true}, all[w.owner.String()])
	assert.Empty(t, all[mailed.String()].Name)
	assert.Equal(t, contact.Entry{
		ID: seat, Kind: contact.Bot, GRN: w.registered.String(), Name: "Reviewer", Owner: w.owner.String(), OwnerName: "Ada",
		ByMember: true, AboutByMember: true,
	}, all[seat])
	assert.Equal(t, "Answers questions about refunds", all[w.declared.String()].About)
	assert.NotContains(t, all, w.foreign.String())

	people, err := s.Entries(ctx, w.org, contact.Selection{Every: true, PeopleOnly: true})
	require.NoError(t, err)
	require.NotEmpty(t, people)
	for _, e := range people {
		assert.Equal(t, contact.Person, e.Kind, e.ID)
		assert.Equal(t, all[e.ID], e)
	}
	for _, e := range all {
		if e.Kind == contact.Person {
			assert.Contains(t, byID(people), e.ID)
		}
	}

	some, err := s.Entries(ctx, w.org, contact.Selection{Addresses: []string{w.declared.String(), w.foreign.String()}, Owner: w.owner.String()})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{w.declared.String(), seat}, []string{some[0].ID, some[1].ID})
	assert.Len(t, some, 2)

	w.exec(t, `INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2)`, w.declared.String(), w.org.String())
	w.exec(t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	entries, err = s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	stopped := []string{}
	for _, e := range entries {
		if e.Stopped {
			stopped = append(stopped, e.ID)
		}
	}
	assert.ElementsMatch(t, []string{w.declared.String(), w.owner.String(), seat}, stopped)

	require.NoError(t, w.store.End(ctx, w.registered))
	w.exec(t, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.second.Identifier)
	entries, err = s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	all = byID(entries)
	require.Contains(t, all, seat, "a seat stands with no bot in it")
	assert.True(t, all[seat].Vacant())
	assert.NotContains(t, all, w.second.String())

	w.exec(t, `DELETE FROM bot_seats WHERE grn = $1`, seat)
	entries, err = s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	assert.NotContains(t, byID(entries), seat)
}

func TestContactStore_ReadsTheTeamsAndWhoIsInThem(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contactteams")
	s := contactpg.New(w.pool, keySpace(t, w.pool))
	person := grn.New("root", "user", "contactteams-dee")
	require.NoError(t, w.users.Create(ctx, user.New(person, "Dee")))
	team := func(o grn.GRN, id string, parent grn.GRN) grn.GRN {
		g := &org.Group{GRN: grn.New(o.Identifier, "group", id), Organization: o, Name: "Team " + id, Parent: parent,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		require.NoError(t, w.orgs.CreateGroup(ctx, g))
		return g.GRN
	}
	top := team(w.org, "contact-top", grn.GRN{})
	under := team(w.org, "contact-under", top)
	other := team(grnOf("org", "contactteams-other"), "contact-other", grn.GRN{})
	for member, g := range map[grn.GRN]grn.GRN{person: top, w.registered: under, w.declared: under} {
		require.NoError(t, w.orgs.AddGroupMember(ctx, g, member))
	}
	require.NoError(t, w.orgs.AddGroupMember(ctx, other, person))

	groups, err := s.Groups(ctx, w.org)
	require.NoError(t, err)
	assert.ElementsMatch(t, []contact.Group{
		{ID: top.String(), Name: "Team contact-top"},
		{ID: under.String(), Name: "Team contact-under", Parent: top.String()},
	}, groups)
	every, err := s.EveryMembership(ctx, w.org)
	require.NoError(t, err)
	assert.Len(t, every, 3, "and none of another organization's")
	some, err := s.Memberships(ctx, w.org, []string{under.String()}, []string{person.String()})
	require.NoError(t, err)
	assert.ElementsMatch(t, every, some)
	some, err = s.Memberships(ctx, w.org, nil, []string{w.declared.String()})
	require.NoError(t, err)
	assert.Equal(t, []contact.Membership{{Team: under.String(), Address: w.declared.String()}}, some)

	// A seat's address is stored by none of the routes that look up whom
	// they are given.
	seat := w.seatOf(w.registered)
	resolves, err := productpg.New(w.pool, keySpace(t, w.pool)).Resolves(ctx, w.org, seat.String())
	require.NoError(t, err)
	assert.False(t, resolves, "as a product's manager or a process's owner")
	err = w.orgs.PutGroupGrant(ctx, &org.GroupGrant{Group: top, Resource: seat, Role: org.RoleMember, GrantedBy: w.owner, GrantedAt: time.Now().UTC()})
	assert.ErrorIs(t, err, org.ErrGrantResource)
}

// TestContactStore_ReadsWhomOneExchangedSomethingWith holds both ways
// of mail and the people of one task, each by its latest, and nothing
// past the time asked for.
func TestContactStore_ReadsWhomOneExchangedSomethingWith(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contactrecent")
	s := contactpg.New(w.pool, keySpace(t, w.pool))
	since := time.Now().Add(-time.Hour)
	send := func(to, from grn.GRN) string {
		m, err := w.store.Send(audit.OnBehalfOf(ctx, w.org), to, from, "hi")
		require.NoError(t, err)
		return m.ID
	}
	send(w.registered, w.declared)
	send(w.declared, w.sender)
	old := send(w.second, w.sender)
	w.exec(t, `UPDATE registered_bot_mail SET created_at = now() - interval '2 hours' WHERE id = $1`, old)
	task := uuid.New()
	w.exec(t, `INSERT INTO cowork_nodes (id, org_grn, title, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 't', 'page', $3, $3, 0, 'a')`, task, w.org.String(), w.owner.String())
	w.exec(t, `INSERT INTO cowork_tasks (node_id, moved_at) VALUES ($1, now())`, task)
	w.exec(t, `INSERT INTO cowork_task_people (node_id, who_grn, moved_at) VALUES ($1, $2, now()), ($1, $3, now())`,
		task, w.owner.String(), w.declared.String())

	for who, want := range map[grn.GRN][]string{
		w.declared:   {w.seatOf(w.registered).String(), w.sender.String(), w.owner.String()},
		w.registered: {w.declared.String()},
		w.sender:     {w.declared.String()},
		w.owner:      {w.declared.String()},
		w.second:     {},
	} {
		at, err := s.Exchanged(ctx, w.org, who.String(), since)
		require.NoError(t, err)
		got := []string{}
		for other, when := range at {
			got = append(got, other)
			assert.WithinDuration(t, time.Now(), when, time.Minute)
		}
		slices.Sort(got)
		slices.Sort(want)
		assert.Equal(t, want, got, who)
	}
}

// TestContactStore_AnIntroductionGoesWithWhatItIsOf writes one of each
// kind of entry, and ends each.
func TestContactStore_AnIntroductionGoesWithWhatItIsOf(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "intros")
	s := contactpg.New(w.pool, keySpace(t, w.pool))
	person := grn.New("root", "user", "intros-dee")
	require.NoError(t, w.users.Create(ctx, user.New(person, "Dee")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, person, org.RoleMember)))
	team := &org.Group{GRN: grn.New(w.org.Identifier, "group", "intros-team"), Organization: w.org, Name: "Payments",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	require.NoError(t, w.orgs.CreateGroup(ctx, team))
	w.exec(t, `UPDATE bot_declarations SET object = '{"spec":{"persona":{"role":"Its role"}}}' WHERE id = $1`, w.declared.Identifier)

	about := func() map[string]string {
		entries, err := s.Entries(ctx, w.org, contact.Selection{Every: true})
		require.NoError(t, err)
		out := map[string]string{}
		for _, e := range entries {
			if e.About != "" {
				out[e.ID] = e.About
			}
		}
		groups, err := s.Groups(ctx, w.org)
		require.NoError(t, err)
		for _, g := range groups {
			if g.About != "" {
				out[g.ID] = g.About
			}
		}
		return out
	}
	entries, err := s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	all := byID(entries)
	seat := w.seatOf(w.registered).String()
	require.Equal(t, map[string]string{w.declared.String(): "Its role"}, about())
	for _, id := range []string{person.String(), seat, w.declared.String()} {
		require.NoError(t, s.Introduce(ctx, w.org, all[id], "First", w.owner.String()))
		require.NoError(t, s.Introduce(ctx, w.org, all[id], "Refunds", w.owner.String()))
	}
	_, err = w.orgs.UpdateGroup(ctx, team.GRN, org.GroupPatch{About: ptrTo("Refunds"), By: w.owner})
	require.NoError(t, err)
	want := map[string]string{
		person.String(): "Refunds", seat: "Refunds", w.declared.String(): "Refunds", team.GRN.String(): "Refunds",
	}
	assert.Equal(t, want, about())

	require.NoError(t, s.Introduce(ctx, w.org, all[w.declared.String()], "", w.owner.String()))
	want[w.declared.String()] = "Its role"
	assert.Equal(t, want, about(), "its role again, once nothing is written")
	require.NoError(t, s.Introduce(ctx, w.org, all[w.declared.String()], "Refunds", w.owner.String()))

	w.exec(t, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.declared.Identifier)
	require.NoError(t, w.store.End(ctx, w.registered))
	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, person, org.RoleMember))
	require.NoError(t, w.orgs.DeleteGroup(ctx, team.GRN))
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM contact_intros WHERE org_grn = $1`, w.org.String()),
		"a seat keeps its own while no bot is in it (ADR-0393)")
	w.exec(t, `DELETE FROM bot_seats WHERE grn = $1`, seat)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM contact_intros WHERE org_grn = $1`, w.org.String()))
	for _, id := range []string{person.String(), seat, w.declared.String()} {
		assert.ErrorIs(t, s.Introduce(ctx, w.org, all[id], "Late", w.owner.String()), contact.ErrEntryNotFound, id)
	}
}

// TestGroupContact_ReceivesWhileItCan holds who a team may name, and
// that whoever it named goes on or stops with what they are and where.
func TestGroupContact_ReceivesWhileItCan(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "receives")
	g := grn.New(w.org.Identifier, "group", "receives-team")
	require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(g, "Payments", w.org)))
	seat := w.seatOf(w.registered).String()
	name := func(who string, readers error) error {
		_, err := w.orgs.UpdateGroup(ctx, g, org.GroupPatch{Contact: &who, Readers: readers})
		return err
	}
	named := func() org.GroupContact {
		faces, err := w.orgs.GroupFaces(ctx, g)
		require.NoError(t, err)
		if faces[g].Contact == nil {
			return org.GroupContact{}
		}
		return *faces[g].Contact
	}

	for _, who := range []string{w.owner.String(), seat, w.declared.String()} {
		assert.ErrorIs(t, name(who, nil), org.ErrGroupContact, "%s is not in it", who)
	}
	for _, member := range []grn.GRN{w.registered, w.declared} {
		require.NoError(t, w.orgs.AddGroupMember(ctx, g, member))
	}
	assert.ErrorIs(t, name(seat, nil), org.ErrGroupContact, "its owner is not in it")
	w.exec(t, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, g.String(), w.owner.String())
	assert.ErrorIs(t, name(w.registered.String(), nil), org.ErrGroupContact, "a member's bot is named by its seat")
	assert.ErrorIs(t, name(g.String(), nil), org.ErrGroupContact)

	may := `UPDATE org_members SET suspended_at = NULL WHERE user_grn = $1`
	mayNot := `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`
	on, off := `DELETE FROM bot_switch_offs WHERE bot_grn = $1`, `INSERT INTO bot_switch_offs (bot_grn, org_grn) SELECT $1, '`+w.org.String()+`'`
	in := `INSERT INTO group_members (group_grn, member_grn) VALUES ('` + g.String() + `', $1)`
	out := `DELETE FROM group_members WHERE group_grn = '` + g.String() + `' AND member_grn = $1`
	for _, tt := range []struct {
		who, name string
		stops     [][3]string
	}{
		{w.owner.String(), "Ada", [][3]string{{mayNot, may, w.owner.String()}, {out, in, w.owner.String()}}},
		{w.declared.String(), w.declared.Identifier, [][3]string{{off, on, w.declared.String()}, {out, in, w.declared.String()}}},
		{seat, "Reviewer", [][3]string{
			{off, on, w.registered.String()}, {out, in, w.registered.String()},
			{mayNot, may, w.owner.String()}, {out, in, w.owner.String()},
		}},
	} {
		require.NoError(t, name(tt.who, nil))
		assert.Equal(t, org.GroupContact{ID: tt.who, Name: tt.name, Receives: true}, named())
		for _, s := range tt.stops {
			w.exec(t, s[0], s[2])
			assert.Equal(t, org.GroupContact{ID: tt.who, Name: tt.name}, named(), "%s: %s", tt.who, s[0])
			assert.ErrorIs(t, name(tt.who, nil), org.ErrGroupContact, "%s: %s", tt.who, s[0])
			w.exec(t, s[1], s[2])
			assert.True(t, named().Receives, "%s: %s", tt.who, s[1])
		}
	}
	require.NoError(t, name("", nil))
	assert.Equal(t, org.GroupContact{}, named())
}

// TestGroupReaders_AreChangedByWhoMayChangeThem holds garam ADR-0411
// decision 3: a move, and a contact that gives the mail to another, are
// answered with why the caller may not, and change nothing.
func TestGroupReaders_AreChangedByWhoMayChangeThem(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "readers")
	top, g := grn.New(w.org.Identifier, "group", "readers-top"), grn.New(w.org.Identifier, "group", "readers-team")
	for _, group := range []grn.GRN{top, g} {
		require.NoError(t, w.orgs.CreateGroup(ctx, org.NewGroup(group, "Payments", w.org)))
		w.exec(t, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, group.String(), w.owner.String())
		require.NoError(t, w.orgs.AddGroupMember(ctx, group, w.declared))
	}
	refused := errorx.New(errorx.KindPermissionDenied, "not this caller")
	patch := func(p org.GroupPatch, readers error) error {
		p.Readers = readers
		_, err := w.orgs.UpdateGroup(ctx, g, p)
		return err
	}
	stands := func() (string, string) {
		got, err := w.orgs.GetGroup(ctx, g)
		require.NoError(t, err)
		faces, err := w.orgs.GroupFaces(ctx, g)
		require.NoError(t, err)
		if faces[g].Contact == nil {
			return got.Parent.Identifier, ""
		}
		return got.Parent.Identifier, faces[g].Contact.ID
	}
	owner, declared, nobody := w.owner.String(), w.declared.String(), ""

	assert.ErrorIs(t, patch(org.GroupPatch{Name: ptrTo("Refunds"), Contact: &owner}, refused), refused, "naming one")
	assert.ErrorIs(t, patch(org.GroupPatch{Parent: &top}, refused), refused, "a move")
	require.NoError(t, patch(org.GroupPatch{Contact: &nobody, Parent: &grn.GRN{}}, refused), "nothing changes")
	require.NoError(t, patch(org.GroupPatch{Contact: &owner, Parent: &top}, nil))
	require.NoError(t, patch(org.GroupPatch{Contact: &owner, Parent: &top}, refused), "nothing changes")
	assert.ErrorIs(t, patch(org.GroupPatch{Contact: &declared}, refused), refused, "naming another")
	assert.ErrorIs(t, patch(org.GroupPatch{Contact: &nobody}, refused), refused, "taking one away")
	assert.ErrorIs(t, patch(org.GroupPatch{Parent: &grn.GRN{}}, refused), refused, "a move to the top, with a contact who receives")
	parent, contactID := stands()
	assert.Equal(t, []string{top.Identifier, owner}, []string{parent, contactID})
	got, err := w.orgs.GetGroup(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, "Payments", got.Name, "a refused change writes no part of it")

	w.exec(t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, owner)
	assert.ErrorIs(t, patch(org.GroupPatch{Contact: &nobody}, refused), refused, "taking away one who is suspended, who would come back to it")
	outside := w.second.String()
	assert.ErrorIs(t, patch(org.GroupPatch{Contact: &outside}, refused), refused, "and not whether that one can receive")
	assert.ErrorIs(t, patch(org.GroupPatch{Contact: &outside}, nil), org.ErrGroupContact)
}
