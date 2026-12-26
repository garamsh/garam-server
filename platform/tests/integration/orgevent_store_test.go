package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam-server/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestOrgEventStore_EventsAndMailHoldAgainstTheSchema holds ADR-0282
// against the schema: the events are read off the tables that hold them,
// newest first and a page at a time; a mail reaches the members the
// organization has when it is sent and no member who joins later; and one
// organization's events and mail are none of another's.
func TestOrgEventStore_EventsAndMailHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "orgevent")
	store := orgeventpg.New(w.pool, keySpace(t, w.pool))

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, 1)
	require.NoError(t, err)
	require.NoError(t, w.store.End(ctx, b.GRN))

	sent, err := store.SendMail(ctx, w.org, w.owner, "Freeze", "Nothing ships on Friday.")
	require.NoError(t, err)
	assert.Equal(t, 2, sent.Recipients, "the two members the organization has")
	assert.Equal(t, "Freeze", sent.Subject)

	events, err := store.Events(ctx, w.org, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	kinds := map[orgevent.Kind]int{}
	for i, e := range events {
		kinds[e.Kind]++
		if i > 0 {
			assert.False(t, e.At.After(events[i-1].At), "newest first")
		}
	}
	assert.Equal(t, 2, kinds[orgevent.MemberJoined], "each member who came in without an invitation")
	assert.Equal(t, 1, kinds[orgevent.BotRegistered])
	assert.Equal(t, 1, kinds[orgevent.BotEnded])
	assert.Equal(t, 1, kinds[orgevent.MailSent])

	walked := pagesOf(t, 2, func(f listfilter.Filter) ([]orgevent.Event, error) { return store.Events(ctx, w.org, f) },
		func(e orgevent.Event) listfilter.Cursor { return listfilter.At(e.At, e.ID) })
	require.Len(t, walked, len(events))
	for i := range events {
		assert.Equal(t, events[i].ID, walked[i].ID, "pages of two hold each event once, newest first")
	}

	late := grnOf("user", "orgevent-late")
	require.NoError(t, w.users.Create(ctx, user.New(late, "Late")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, late, org.RoleMember)))
	got, err := store.MailOf(ctx, late, orgevent.From{}, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	assert.Empty(t, got, "a member who joins later reads nothing sent before")
	mine, err := store.MailOf(ctx, w.sender, orgevent.From{}, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, "Nothing ships on Friday.", mine[0].Body)
	assert.Equal(t, "orgevent", mine[0].OrgName)

	_, err = w.orgs.SuspendMember(ctx, w.org, late, org.RoleMember)
	require.NoError(t, err)
	after, err := store.SendMail(ctx, w.org, w.owner, "Later", "Not for the suspended.")
	require.NoError(t, err)
	assert.Equal(t, 2, after.Recipients, "a suspended member is sent nothing")
	got, err = store.MailOf(ctx, late, orgevent.From{}, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = w.pool.Exec(ctx, `DELETE FROM org_mail WHERE id = $1`, after.ID)
	require.NoError(t, err)

	// Mails of one instant fall on one page or the next, none twice.
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	for _, subject := range []string{"one", "two", "three"} {
		var id string
		require.NoError(t, w.pool.QueryRow(ctx,
			`INSERT INTO org_mail (org_grn, sender_grn, subject, body, sent_at) VALUES ($1, $2, $3, 'x', $4) RETURNING id::text`,
			w.org.String(), w.owner.String(), subject, at).Scan(&id))
		_, err := w.pool.Exec(ctx, `INSERT INTO org_mail_recipients (mail_id, user_grn, sent_at) VALUES ($1, $2, $3)`, id, w.sender.String(), at)
		require.NoError(t, err)
	}
	var subjects []string
	for _, m := range pagesOf(t, 1, func(f listfilter.Filter) ([]orgevent.Mail, error) {
		return store.MailOf(ctx, w.sender, orgevent.From{}, f)
	},
		func(m orgevent.Mail) listfilter.Cursor { return listfilter.At(m.SentAt, m.ID) }) {
		subjects = append(subjects, m.Subject)
	}
	assert.ElementsMatch(t, []string{"Freeze", "one", "two", "three"}, subjects, "each mail once across pages of one")

	other := newRegistrationWorld(t, "orgother")
	_, err = other.store.Request(ctx, other.org, other.owner, offer)
	require.NoError(t, err)
	foreign, err := store.Events(ctx, other.org, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	for _, e := range foreign {
		assert.NotEqual(t, orgevent.MailSent, e.Kind, "another organization sees none of this one's mail")
		assert.NotEqual(t, orgevent.BotRegistered, e.Kind)
	}
	theirs, err := store.MailOf(ctx, other.owner, orgevent.From{}, listfilter.Filter{Limit: 100})
	require.NoError(t, err)
	assert.Empty(t, theirs)

	second := grnOf("org", "orgsecond")
	require.NoError(t, other.orgs.CreateOrg(ctx, org.NewOrganization(second, "orgsecond")))
	require.NoError(t, other.orgs.AddMember(ctx, org.NewMembership(second, other.owner, org.RoleMember)))
	for _, of := range []struct{ org, sender grn.GRN }{{other.org, other.owner}, {second, other.owner}} {
		_, err = store.SendMail(ctx, of.org, of.sender, "To "+of.org.Identifier, "body")
		require.NoError(t, err)
	}
	of := func(from orgevent.From) []string {
		mail, err := store.MailOf(ctx, other.owner, from, listfilter.Filter{Limit: 100})
		require.NoError(t, err)
		out := []string{}
		for _, m := range mail {
			out = append(out, m.Subject)
		}
		return out
	}
	assert.Equal(t, []string{"To " + second.Identifier}, of(orgevent.From{Org: second}), "one organization's alone")
	assert.Equal(t, []string{"To " + second.Identifier}, of(orgevent.From{Except: []grn.GRN{other.org}}), "every one but those named")
	assert.Len(t, of(orgevent.From{}), 2)
}
