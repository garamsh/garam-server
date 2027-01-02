package contact_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
)

func TestRecipients_ArePeopleASendIsAcceptedBy(t *testing.T) {
	w := small()
	w.entries = append(w.entries,
		contact.Entry{ID: team("pay"), Kind: contact.Team, GRN: team("pay"), Name: "Payments"},
		contact.NewPerson(person("away"), "Away", "", true),
	)

	found, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"), contact.Recipients{Limit: 10})
	require.NoError(t, err)

	var got []string
	for _, r := range found.Recipients {
		got = append(got, r.ID)
	}
	// By name: no team, no bot, nobody suspended and not the caller.
	assert.Equal(t, []string{person("lee"), person("park")}, got)
}

func TestRecipients_AreNobodyToOneWhoMayNotSeePeople(t *testing.T) {
	w := small()
	w.refuse("iam:org.member-list", acme.String())

	found, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"), contact.Recipients{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, found.Recipients)
}

func TestRecipients_ReadNoBots(t *testing.T) {
	w := small()

	_, err := contact.NewService(w).Recipients(context.Background(), acme, w.asPerson("kim"), contact.Recipients{Limit: 10})
	require.NoError(t, err)

	assert.Equal(t, []contact.Selection{{Every: true, PeopleOnly: true}}, w.selected)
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
			ids = append(ids, r.ID)
		}
		return ids
	}

	assert.Equal(t, []string{person("park")}, list(&contact.Place{ID: person("lee")}))
	assert.Equal(t, []string{person("lee"), person("park")}, list(&contact.Place{ID: person("gone")}))
}
