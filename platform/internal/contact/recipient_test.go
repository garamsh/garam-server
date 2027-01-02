package contact_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
)

func TestRecipients_ArePeopleAndBotsASendIsAcceptedBy(t *testing.T) {
	w := small()
	w.entries = append(w.entries,
		contact.Entry{ID: team("pay"), Kind: contact.Team, GRN: team("pay"), Name: "Payments"},
		contact.NewSeat(contact.Seat{Address: seat("empty"), Name: "Nobody", AnsweredFor: person("kim")}),
		contact.NewPerson(person("away"), "Away", "", true),
	)
	w.refuse("iam:bot.read", bot("deploy"))

	found, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"), contact.Recipients{Limit: 10})
	require.NoError(t, err)

	var got []string
	for _, r := range found.Recipients {
		got = append(got, r.ID)
	}
	// By name: no team, no empty seat, nobody suspended, no bot the
	// caller may not read and not the caller.
	assert.Equal(t, []string{seat("one"), person("lee"), person("park"), bot("refund")}, got)
	for _, asked := range w.asked {
		for _, q := range asked {
			assert.NotEmpty(t, q.On, "an empty seat is asked about nowhere")
		}
	}
}

func TestRecipients_ArePeopleOnlyToOneWhoMaySeeThem(t *testing.T) {
	w := small()
	w.refuse("iam:org.member-list", acme.String())

	found, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"), contact.Recipients{Limit: 10})
	require.NoError(t, err)
	var got []string
	for _, r := range found.Recipients {
		got = append(got, r.ID)
	}
	assert.Equal(t, []string{bot("deploy"), seat("one"), bot("refund")}, got)
}

// A page goes on from where the last one ended, by the name its last
// entry has now, and repeats rather than drops where that entry is gone.
func TestRecipients_GoOnFromWhereThePageBeforeEnded(t *testing.T) {
	w := small()
	list := func(after *contact.Place) []string {
		found, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"),
			contact.Recipients{After: after, Limit: 10})
		require.NoError(t, err)
		ids := []string{}
		for _, r := range found.Recipients {
			if r.Kind == contact.Person {
				ids = append(ids, r.ID)
			}
		}
		return ids
	}

	assert.Equal(t, []string{person("park")}, list(&contact.Place{ID: person("lee")}))
	assert.Equal(t, []string{person("lee"), person("park")}, list(&contact.Place{ID: person("gone")}))
}
