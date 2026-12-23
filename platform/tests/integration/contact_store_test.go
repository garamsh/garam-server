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

// TestContactStore_ReadsTheOrganizationsRows holds what an entry is read
// from: each of the organization's own and none of another's, a bot by
// what stops it, and an ended or a deleted one not at all.
func TestContactStore_ReadsTheOrganizationsRows(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contacts")
	s := contactpg.New(w.pool)
	mailed := grnOf("user", "contacts-mailed")
	require.NoError(t, w.users.Create(ctx, user.New(mailed, "Cy")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, mailed, org.RoleMember)))
	w.exec(t, `UPDATE users SET nickname = 'cy@example.com' WHERE grn = $1`, mailed.String())
	w.exec(t, `UPDATE bot_declarations SET object = $2 WHERE id = $1`, w.declared.Identifier,
		json.RawMessage(`{"spec":{"persona":{"role":"Answers questions\nabout refunds"}}}`))

	entries, err := s.Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	all := byID(entries)
	seat := contact.SeatOf(w.registered).String()
	assert.Len(t, all, 6)
	assert.Equal(t, contact.Entry{ID: w.owner.String(), Kind: contact.Person, GRN: w.owner.String(), Name: "Ada"}, all[w.owner.String()])
	assert.Empty(t, all[mailed.String()].Name)
	assert.Equal(t, contact.Entry{
		ID: seat, Kind: contact.Bot, GRN: w.registered.String(), Name: "Reviewer", Owner: w.owner.String(), OwnerName: "Ada",
	}, all[seat])
	assert.Equal(t, "Answers questions about refunds", all[w.declared.String()].About)
	assert.NotContains(t, all, w.foreign.String())

	some, err := s.Entries(ctx, w.org, contact.Selection{GRNs: []string{w.declared.String(), w.foreign.String()}, Owner: w.owner.String()})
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
	assert.NotContains(t, all, seat)
	assert.NotContains(t, all, w.second.String())
}

func TestContactStore_ReadsTheTeamsAndWhoIsInThem(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contactteams")
	s := contactpg.New(w.pool)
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
	assert.Equal(t, []contact.Membership{{Team: under.String(), Member: w.declared.String()}}, some)

	// A seat's address is stored by none of the routes that look up whom
	// they are given.
	seat := contact.SeatOf(w.registered)
	resolves, err := productpg.New(w.pool).Resolves(ctx, w.org, seat.String())
	require.NoError(t, err)
	assert.False(t, resolves, "as a product's manager or a process's owner")
	err = w.orgs.PutGroupGrant(ctx, &org.GroupGrant{Group: top, Resource: seat, Role: org.RoleMember, GrantedBy: w.owner, GrantedAt: time.Now().UTC()})
	assert.ErrorIs(t, err, org.ErrGrantResource)
}

// TestContactStore_ReadsWhomOneExchangedSomethingWith holds both ways of
// mail and the people of one task, each by its latest, and nothing past
// the time asked for.
func TestContactStore_ReadsWhomOneExchangedSomethingWith(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "contactrecent")
	s := contactpg.New(w.pool)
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
		w.declared:   {w.registered.String(), w.sender.String(), w.owner.String()},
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
