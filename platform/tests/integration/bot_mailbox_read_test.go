package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TestMessageMailbox_IsReadWithoutAClaimAndTakenOnce reads the queue as
// `serve api` does, through the documents' keys: reading spends no
// attempt, one nobody may claim any more is read still, and taking one
// leaves nothing of its body.
func TestMessageMailbox_IsReadWithoutAClaimAndTakenOnce(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	box := messagepg.New(w.p, w.docs)
	placeBot(t, w.p, instancesOf(t, w.p, connectorIn(t, w.p, "acme"), 1)[0], w.to, false)
	first, second := w.post(w.to, "key-1", "first"), w.post(w.to, "key-2", "second")
	others := w.post(grnOf("bot", "other"), "key-3", "another's")
	broken := w.post(w.to, "key-4", "broken")
	w.breakRow(broken.ID)
	execSQL(t, w.p, `UPDATE messages SET attempts = 99 WHERE id = $1`, string(first.ID))

	waiting, err := box.Waiting(ctx, w.to, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, waiting, 3)
	assert.Equal(t, []message.ID{first.ID, second.ID, broken.ID}, []message.ID{waiting[0].ID, waiting[1].ID, waiting[2].ID})
	assert.Equal(t, []string{"first", "second", ""}, []string{waiting[0].Body, waiting[1].Body, waiting[2].Body})
	assert.Equal(t, w.ada, waiting[0].Sender)
	assert.Equal(t, message.StandingInOrg, waiting[0].Standing())
	assert.Zero(t, waiting[1].Attempts)
	next, err := box.Waiting(ctx, w.to, listfilter.Filter{Limit: 1, After: listfilter.At(first.CreatedAt, string(first.ID))})
	require.NoError(t, err)
	require.Len(t, next, 1)
	assert.Equal(t, second.ID, next[0].ID)

	claim, err := w.s.Claim(ctx, w.to, time.Minute, 2, nil, nil)
	require.NoError(t, err)
	require.Equal(t, second.ID, claim.Message.ID, "the control: the list held no claim of it")

	require.ErrorIs(t, box.Take(ctx, grnOf("bot", "other"), first.ID), message.ErrNoSuchMessage)
	for range 2 {
		require.NoError(t, box.Take(ctx, w.to, first.ID))
		require.NoError(t, box.Take(ctx, w.to, second.ID), "one another reader holds")
	}
	left, err := box.Waiting(ctx, w.to, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, broken.ID, left[0].ID)
	var kept int
	require.NoError(t, w.p.QueryRow(ctx,
		`SELECT count(*) FROM messages WHERE recipient_grn = $1 AND completed_at IS NOT NULL AND body IS NULL AND body_sealed IS NULL`,
		w.to.String()).Scan(&kept))
	assert.Equal(t, 2, kept)

	received, err := box.Received(ctx, w.to, first.ID)
	require.NoError(t, err)
	assert.Equal(t, w.ada, received.Sender, "who wrote it is known once it is taken")
	_, err = box.Received(ctx, grnOf("bot", "other"), first.ID)
	require.ErrorIs(t, err, message.ErrNoSuchMessage)

	// A bot that is not declared has no mailbox.
	none, err := box.Waiting(ctx, grnOf("bot", "other"), listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, none)
	_, err = box.Received(ctx, grnOf("bot", "other"), others.ID)
	require.ErrorIs(t, err, message.ErrNoSuchMessage)
	require.ErrorIs(t, box.Take(ctx, grnOf("bot", "other"), others.ID), message.ErrNoSuchMessage)
}

// TestMessageMailbox_HoldsAsManyMessagesAsMayWait fills a declared bot's
// mailbox by either way of posting: one more is refused, a retry of what
// is stored is answered with it, garam's own refusal is stored, taking
// one makes room, and a bot that is not declared has no such bound.
func TestMessageMailbox_HoldsAsManyMessagesAsMayWait(t *testing.T) {
	ctx := context.Background()
	o := newOutbox(t, acmePool(t))
	to, other, ada := grnOf("bot", "bot"), grnOf("bot", "other"), grnOf("bot", "ada")
	placeBot(t, o.p, instancesOf(t, o.p, connectorIn(t, o.p, "acme"), 1)[0], to, false)
	enqueue := func(to grn.GRN, key string, author message.Author) (*message.Message, error) {
		m, err := message.New(to, ada, key, "hello")
		require.NoError(t, err)
		m.Author = author
		return o.s.Enqueue(ctx, m, nil)
	}
	created := o.clock(t).Add(-time.Minute)
	first, err := o.submit(t, ada, to, "first", "hello", created, nil)
	require.NoError(t, err)
	execSQL(t, o.p, `INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, author, created_at)
		SELECT 'm' || r || '-' || n, r, $3, 'k' || r || '-' || n, 'hello', 'sender', now()
		FROM unnest(ARRAY[$1, $2]) r, generate_series(2, $4::integer) n`, to.String(), other.String(), ada.String(), message.MaxWaiting)

	_, err = enqueue(to, "more", message.AuthorSender)
	require.ErrorIs(t, err, message.ErrMailboxFull)
	assert.Equal(t, errorx.KindResourceExhausted, errorx.KindOf(err))
	_, err = o.submit(t, ada, to, "more", "hello", created, nil)
	require.ErrorIs(t, err, message.ErrMailboxFull)
	assert.Zero(t, o.stored(t, ada, "more"))

	again, err := enqueue(to, "first", message.AuthorSender)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	again, err = o.submit(t, ada, to, "first", "hello", created, nil)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	refusal, err := enqueue(to, "refusal", message.AuthorGaram)
	require.NoError(t, err)
	for _, key := range []string{"one", "two"} {
		_, err = enqueue(other, key, message.AuthorSender)
		require.NoError(t, err)
	}

	for _, id := range []message.ID{refusal.ID, first.ID} {
		require.NoError(t, o.s.Take(ctx, to, id))
	}
	_, err = enqueue(to, "more", message.AuthorSender)
	require.NoError(t, err)
}
