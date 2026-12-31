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
)

// TestMessageMailbox_IsReadWithoutAClaimAndTakenOnce reads the queue as
// `serve api` does, through the documents' keys: reading spends no
// attempt, one nobody may claim any more is read still, and taking one
// leaves nothing of its body.
func TestMessageMailbox_IsReadWithoutAClaimAndTakenOnce(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	box := messagepg.New(w.p, w.docs)
	first, second := w.post(w.to, "key-1", "first"), w.post(w.to, "key-2", "second")
	w.post(grnOf("bot", "other"), "key-3", "another's")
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
}
