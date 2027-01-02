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
	for _, r := range found {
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
	assert.Empty(t, found)
}
