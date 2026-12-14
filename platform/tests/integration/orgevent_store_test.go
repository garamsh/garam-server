package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/orgevent"
	orgeventpg "github.com/garamsh/garam/platform/internal/orgevent/postgres"
	"github.com/garamsh/garam/platform/internal/user"
)

// TestOrgEventStore_EventsAndMailHoldAgainstTheSchema holds ADR-0282
// against the schema: the events are read off the tables that hold them,
// newest first and a page at a time; a mail reaches the members the
// organization has when it is sent and no member who joins later; and one
// organization's events and mail are none of another's.
func TestOrgEventStore_EventsAndMailHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "orgevent")
	store := orgeventpg.New(w.pool)

	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, 1)
	require.NoError(t, err)
	require.NoError(t, w.store.End(ctx, b.GRN))

	sent, err := store.SendMail(ctx, w.org, w.owner, "Freeze", "Nothing ships on Friday.")
	require.NoError(t, err)
	assert.Equal(t, 2, sent.Recipients, "the two members the organization has")
	assert.Equal(t, "Freeze", sent.Subject)

	events, err := store.Events(ctx, w.org, time.Now().Add(time.Minute), "", 100)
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

	page, err := store.Events(ctx, w.org, time.Now().Add(time.Minute), "", 2)
	require.NoError(t, err)
	require.Len(t, page, 2)
	older, err := store.Events(ctx, w.org, page[1].At, page[1].ID, 100)
	require.NoError(t, err)
	for _, e := range older {
		assert.True(t, e.At.Before(page[1].At) || (e.At.Equal(page[1].At) && e.ID < page[1].ID),
			"an older page holds only what is older than its cursor")
	}

	late := grnOf("user", "orgevent-late")
	require.NoError(t, w.users.Create(ctx, user.New(late, "Late")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(w.org, late, org.RoleMember)))
	got, err := store.MailOf(ctx, late, time.Now().Add(time.Minute), "", 100)
	require.NoError(t, err)
	assert.Empty(t, got, "a member who joins later reads nothing sent before")
	mine, err := store.MailOf(ctx, w.sender, time.Now().Add(time.Minute), "", 100)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, "Nothing ships on Friday.", mine[0].Body)
	assert.Equal(t, "orgevent", mine[0].OrgName)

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
	cursor, cursorID := time.Now().Add(time.Minute), ""
	for range 6 {
		batch, err := store.MailOf(ctx, w.sender, cursor, cursorID, 1)
		require.NoError(t, err)
		if len(batch) == 0 {
			break
		}
		subjects = append(subjects, batch[0].Subject)
		cursor, cursorID = batch[0].SentAt, batch[0].ID
	}
	assert.ElementsMatch(t, []string{"Freeze", "one", "two", "three"}, subjects, "each mail once across pages of one")

	other := newRegistrationWorld(t, "orgother")
	_, err = other.store.Request(ctx, other.org, other.owner, offer)
	require.NoError(t, err)
	foreign, err := store.Events(ctx, other.org, time.Now().Add(time.Minute), "", 100)
	require.NoError(t, err)
	for _, e := range foreign {
		assert.NotEqual(t, orgevent.MailSent, e.Kind, "another organization sees none of this one's mail")
		assert.NotEqual(t, orgevent.BotRegistered, e.Kind)
	}
	theirs, err := store.MailOf(ctx, other.owner, time.Now().Add(time.Minute), "", 100)
	require.NoError(t, err)
	assert.Empty(t, theirs)
}
