package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
)

// sendWorld is an address world whose bot support@ may send.
type sendWorld struct {
	*addressWorld
	sends *agentemailpg.Sends
	from  uuid.UUID
	clock time.Time
}

func newSendWorld(t *testing.T, limits agentemail.SendLimits) *sendWorld {
	t.Helper()
	w := &sendWorld{addressWorld: newAddressWorld(t), clock: time.Now()}
	got, err := w.set(w.cluster, agentemail.Request{
		On: true, Value: agentemail.PolicyAllow, Address: w.address("support"), Responsible: w.ada,
	})
	require.NoError(t, err)
	require.Len(t, got.Addresses, 1)
	w.from = got.Addresses[0].ID
	// The connection was looked at on the world's clock, which is a fixed
	// day; a send goes only from a domain looked at lately.
	execSQL(t, w.pool, `UPDATE email_domains SET looked_at = $1`, w.clock)
	w.sends = agentemailpg.NewSends(w.pool, keySpace(t, w.pool), limits, stopAt, func() time.Time { return w.clock })
	return w
}

// stopAt is the counts an organization is stopped at.
var stopAt = agentemail.StopThresholds{Returns: 5, Reports: 2}

// roomy is limits no test of another thing meets.
var roomy = agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}

func (w *sendWorld) making(to ...string) agentemail.Making {
	return agentemail.Making{
		Asked:  agentemail.Asked{ID: uuid.New(), From: w.from, To: to, Subject: "The secret plans", Text: "in plain words"},
		Asking: agentemail.Asking{PersonBegan: true},
	}
}

func (w *sendWorld) ask(m agentemail.Making) (agentemail.Send, bool, error) {
	return w.sends.Ask(context.Background(), w.a, w.cluster, m)
}

func (w *sendWorld) sent(m agentemail.Making) agentemail.Send {
	w.t.Helper()
	got, created, err := w.ask(m)
	require.NoError(w.t, err)
	require.True(w.t, created)
	return got
}

func (w *sendWorld) count(where string) int {
	w.t.Helper()
	return countRows(w.t, w.pool, "SELECT count(*) FROM "+where)
}

func TestAgentEmailSend_KeepsWhatGoesSealedAndMakesItsAddressesPartiesOfItsThread(t *testing.T) {
	w := newSendWorld(t, roomy)
	got := w.sent(w.making("Kim@Elsewhere.test"))

	assert.Equal(t, agentemail.SendSending, got.State)
	assert.Empty(t, got.Why)
	assert.Equal(t, "support@acme.example", got.From)
	assert.Equal(t, []string{"kim@elsewhere.test"}, got.Content.To)
	assert.Contains(t, got.Content.Text, "written by an AI of ")
	assert.Equal(t, 1, w.count(`email_send_addresses WHERE counted_at IS NOT NULL`))
	assert.Equal(t, 1, w.count(`email_thread_parties`))
	assert.Equal(t, 1, w.count(`email_thread_ids`))
	assert.Zero(t, w.count(`inbox_rows`))
	assert.Zero(t, w.count(`email_sends WHERE position('plain words'::bytea IN content_sealed) > 0
		OR position('elsewhere'::bytea IN content_sealed) > 0`))

	require.NoError(t, w.sends.Settle(context.Background(), w.a, got.Key, agentemail.SendSent, "service-1"))
	require.NoError(t, w.sends.Settle(context.Background(), w.a, got.Key, agentemail.SendUnclear, ""))
	assert.Equal(t, 1, w.count(`email_sends WHERE state = 'sent' AND service_id = 'service-1'`),
		"only one that is still going is settled")
}

func TestAgentEmailSend_AsksTheResponsiblePersonForWhatWaits(t *testing.T) {
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{}
	got := w.sent(m)

	assert.Equal(t, agentemail.SendWaiting, got.State)
	assert.NotEmpty(t, got.Why)
	assert.Equal(t, 1, w.count(`inbox_rows WHERE kind = 'request' AND of_type = 'email_send' AND owner_grn = '`+w.ada.String()+`'`))
	assert.Equal(t, 1, w.count(`inbox_rows`), "the bot has nothing to press")
	assert.Zero(t, w.count(`email_send_addresses WHERE counted_at IS NOT NULL`), "what waits counts when it is pressed")
	assert.Zero(t, w.count(`email_thread_parties`))
}

func TestAgentEmailSend_AnswersTheSameRequestWithTheSameSend(t *testing.T) {
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	first := w.sent(m)

	again, created, err := w.ask(m)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.Key, again.Key)
	assert.Equal(t, first.Content, again.Content)
	assert.Equal(t, 1, w.count(`email_sends`))

	m.Asked.Text = "other words"
	_, _, err = w.ask(m)
	assert.ErrorIs(t, err, agentemail.ErrSendReused)
}

// The lines of what a run read go with the text, and are no part of what
// was asked.
func TestAgentEmailSend_HoldsTheLinesItIsToName(t *testing.T) {
	const line = "Content from Mail (https://mail.example)"
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	m.Named = []string{line}
	first := w.sent(m)
	assert.Contains(t, first.Content.Text, "\n\n"+line+"\n\nThis email was written by an AI of ",
		"the line that says an AI wrote it is the last")

	m.Named = nil
	again, created, err := w.ask(m)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, first.Content, again.Content)
}

func TestAgentEmailSend_HoldsEachLimitUntilItsOldestLeavesTheDay(t *testing.T) {
	for name, limits := range map[string]agentemail.SendLimits{
		"the bot's":          {Bot: 2, Org: 100, Deployment: 100},
		"the organization's": {Bot: 100, Org: 2, Deployment: 100},
		"the deployment's":   {Bot: 100, Org: 100, Deployment: 2},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSendWorld(t, limits)
			w.sent(w.making("one@elsewhere.test"))
			w.clock = w.clock.Add(time.Hour)
			w.sent(w.making("two@elsewhere.test"))
			w.clock = w.clock.Add(time.Hour)

			_, _, err := w.ask(w.making("three@elsewhere.test"))
			var limited *agentemail.SendLimited
			require.ErrorAs(t, err, &limited)
			assert.InDelta(t, (22 * time.Hour).Seconds(), limited.RetryAfter.Seconds(), 1)
			assert.Equal(t, 2, w.count(`email_sends`))

			w.clock = w.clock.Add(22*time.Hour + time.Second)
			w.sent(w.making("three@elsewhere.test"))
		})
	}
}

func TestAgentEmailSend_RefusesWhereItMayNotSend(t *testing.T) {
	for name, of := range map[string]struct {
		change string
		want   error
	}{
		"an organization that is stopped": {
			`INSERT INTO email_sending_states (org_grn, stopped_at) VALUES ((SELECT org_grn FROM email_settings LIMIT 1), now())`, agentemail.ErrSendingStopped,
		},
		"email turned off": {`UPDATE email_settings SET enabled = false`, agentemail.ErrOff},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSendWorld(t, roomy)
			execSQL(t, w.pool, of.change)
			_, _, err := w.ask(w.making("kim@elsewhere.test"))
			assert.ErrorIs(t, err, of.want)
			assert.Zero(t, w.count(`email_sends`))
		})
	}
}

func TestAgentEmailSend_CountsSendsByTheStateEachStandsIn(t *testing.T) {
	w := newSendWorld(t, roomy)
	w.sent(w.making("kim@elsewhere.test"))
	w.sent(w.making("lee@elsewhere.test"))
	settled := w.sent(w.making("sam@elsewhere.test"))
	require.NoError(t, w.sends.Settle(t.Context(), w.a, settled.Key, agentemail.SendSent, "service-1"))

	got, err := w.sends.CountByState(t.Context())

	require.NoError(t, err)
	assert.Equal(t, map[agentemail.SendState]int64{agentemail.SendSending: 2}, got)
}

func TestAgentEmailSend_SendsNoMoreToAnAddressThatReturned(t *testing.T) {
	w := newSendWorld(t, roomy)
	w.sent(w.making("kim@elsewhere.test"))
	execSQL(t, w.pool, `INSERT INTO email_returns (org_grn, address_digest, kind, at)
		SELECT org_grn, address_digest, 'bounce', now() FROM email_send_addresses`)

	_, _, err := w.ask(w.making("Kim@elsewhere.test"))
	assert.ErrorIs(t, err, agentemail.ErrRecipientReturned)
}

func TestAgentEmailSend_AnswersAnEmailInItsThread(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("question", "A question", "is it open?", "Reply-To: other@elsewhere.test"))
	w.take()
	var from uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT address_id FROM email_address_holders WHERE held_until IS NULL`).Scan(&from))
	sends := agentemailpg.NewSends(w.pool, keySpace(t, w.pool), roomy, stopAt, time.Now)
	var email, thread uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id, thread_id FROM emails`).Scan(&email, &thread))
	m := agentemail.Making{Asked: agentemail.Asked{
		ID: uuid.New(), From: from, To: []string{"kim@elsewhere.test"}, Text: "it is", Answers: email,
	}}

	got, _, err := sends.Ask(t.Context(), w.a, w.cluster, m)
	require.NoError(t, err)
	assert.Equal(t, thread, got.Thread)
	assert.Equal(t, "<question@elsewhere.test>", got.Content.InReplyTo)
	assert.Equal(t, agentemail.SendWaiting, got.State)
	assert.Contains(t, got.Why, agentemail.WaitSenderUnknown)
	assert.Contains(t, got.Why, agentemail.WaitReplyToDiffers)
	assert.Equal(t, 1, w.count(`email_threads`))

	execSQL(t, w.pool, `UPDATE emails SET held = true, thread_id = NULL`)
	m.Asked.ID = uuid.New()
	_, _, err = sends.Ask(t.Context(), w.a, w.cluster, m)
	assert.ErrorIs(t, err, agentemail.ErrNotFound)
}
