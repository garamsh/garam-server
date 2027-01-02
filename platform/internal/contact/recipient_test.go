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
	for _, r := range found {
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
