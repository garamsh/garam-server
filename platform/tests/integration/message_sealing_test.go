package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/message"
	messagepg "github.com/garamsh/garam-server/platform/internal/message/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// sealedQueue is the message queue of two organizations, with the store
// that seals and unseals its rows.
type sealedQueue struct {
	outbox
	t    *testing.T
	docs *documentpg.Store
	to   grn.GRN
	ada  grn.GRN
}

func newSealedQueue(t *testing.T) sealedQueue {
	t.Helper()
	p := acmePool(t)
	w := sealedQueue{outbox: newOutbox(t, p), t: t, to: grnOf("bot", "bot"), ada: grnOf("bot", "ada")}
	createOrgs(t, p, "globex")
	w.docs = documentpg.New(p, yjsEngine(t), spaceKeys(t))
	return w
}

func (w sealedQueue) post(to grn.GRN, key, body string) *message.Message {
	w.t.Helper()
	m, err := message.New(to, w.ada, key, body)
	require.NoError(w.t, err)
	stored, err := w.s.Enqueue(context.Background(), m, nil)
	require.NoError(w.t, err)
	return stored
}

func (w sealedQueue) claim() (*message.Claim, error) {
	return w.s.Claim(context.Background(), w.to, time.Minute, 2, nil, nil)
}

// breakRow changes a byte of a sealed body.
func (w sealedQueue) breakRow(id message.ID) {
	w.t.Helper()
	execSQL(w.t, w.p, `UPDATE messages SET body_sealed = set_byte(body_sealed, 20, get_byte(body_sealed, 20) # 1) WHERE id = $1`, string(id))
}

// TestMessageSealing_AMessageIsKeptUnderItsRecipientsKeyUntilItIsCompleted
// follows messages within an organization and across two: each is sealed
// under the key of the organization that receives it, is claimed and
// renewed as it was sent, and leaves nothing of its body once completed.
func TestMessageSealing_AMessageIsKeptUnderItsRecipientsKeyUntilItIsCompleted(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	far := grn.New("globex", "bot", "far")
	for _, to := range []grn.GRN{w.to, far} {
		assert.Equal(t, secret, w.post(to, "key-"+to.Organization, secret).Body)
		assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, grn.Org(to.Organization).String()))
	}
	assert.Zero(t, underVersion(t, w.p, "messages", 0))
	assert.Empty(t, found(t, w.p, secret))

	for _, to := range []grn.GRN{w.to, far} {
		claim, err := w.s.Claim(ctx, to, time.Minute, 2, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, secret, claim.Message.Body)
		renewed, err := w.s.Renew(ctx, to, claim.ID, time.Minute, time.Hour, nil)
		require.NoError(t, err)
		assert.Equal(t, secret, renewed.Message.Body)
		require.NoError(t, w.s.Complete(ctx, to, claim.ID, nil))
	}
	assert.Equal(t, 2, countRows(t, w.p, `SELECT count(*) FROM messages WHERE body IS NULL AND body_sealed IS NULL AND key_version = 0`))
	left, err := w.docs.Unsealed(ctx)
	require.NoError(t, err)
	assert.Zero(t, left["messages"], "a completed message is not one in plaintext")
}

// TestMessageSealing_AReplyWithinTheBudgetIsKeptSealed reads the row a
// submission the budget gates is stored as.
func TestMessageSealing_AReplyWithinTheBudgetIsKeptSealed(t *testing.T) {
	w := newSealedQueue(t)
	stored, err := w.submit(t, w.ada, w.to, "key-1", secret, w.clock(t), nil)
	require.NoError(t, err)
	assert.Equal(t, secret, stored.Body)
	assert.Equal(t, 1, countRows(t, w.p, `SELECT count(*) FROM messages
		WHERE id = $1 AND body = '' AND body_sealed IS NOT NULL AND key_version > 0`, string(stored.ID)))
	assert.Empty(t, found(t, w.p, secret))
	claim, err := w.claim()
	require.NoError(t, err)
	assert.Equal(t, secret, claim.Message.Body)
}

// TestMessageSealing_AKeySentAgainIsJudgedByWhatTheRowSays sends a key
// again while its row is in plaintext, sealed, broken and completed.
func TestMessageSealing_AKeySentAgainIsJudgedByWhatTheRowSays(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	created := w.clock(t)
	first, err := w.submit(t, w.ada, w.to, "key-1", "hello", created, nil)
	require.NoError(t, err)
	again := func(body string) error {
		t.Helper()
		m, err := w.submit(t, w.ada, w.to, "key-1", body, created, nil)
		if err == nil {
			assert.Equal(t, first.ID, m.ID)
		}
		return err
	}
	judged := func(state string) {
		t.Helper()
		require.NoError(t, again("hello"), state)
		require.ErrorIs(t, again("other"), message.ErrKeyHoldsAnotherMessage, state)
		assert.Equal(t, "hello", w.post(w.to, "key-1", "other").Body, state)
	}
	judged("sealed")
	require.NoError(t, w.docs.Unseal(ctx))
	require.Equal(t, 1, underVersion(t, w.p, "messages", 0))
	judged("plaintext")
	require.NoError(t, w.docs.Seal(ctx))
	require.Zero(t, underVersion(t, w.p, "messages", 0))
	judged("sealed by the pass")

	claim, err := w.claim()
	require.NoError(t, err)
	require.Equal(t, "hello", claim.Message.Body)
	w.breakRow(first.ID)
	require.NoError(t, again("other"), "the key binds a body that does not open")
	require.NoError(t, w.s.Complete(ctx, w.to, claim.ID, nil))
	require.NoError(t, again("other"), "and one that was dropped")
	assert.Equal(t, 1, w.stored(t, w.ada, "key-1"))
}

// TestMessageSealing_ABrokenMessageHoldsBackNoOther claims past a message
// whose body does not open, which ends as one nobody could handle.
func TestMessageSealing_ABrokenMessageHoldsBackNoOther(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	broken := w.post(w.to, "key-1", "broken")
	whole := w.post(w.to, "key-2", "whole")
	w.breakRow(broken.ID)

	claim, err := w.claim()
	require.NoError(t, err)
	assert.Equal(t, whole.ID, claim.Message.ID)
	assert.Equal(t, "whole", claim.Message.Body)
	for range 2 {
		execSQL(t, w.p, `UPDATE messages SET claim_expires_at = now() - interval '1 second' WHERE id = $1`, string(broken.ID))
		_, err = w.claim()
		require.ErrorIs(t, err, message.ErrNoMessageReady)
	}
	var attempts int
	require.NoError(t, w.p.QueryRow(ctx, `SELECT attempts FROM messages WHERE id = $1`, string(broken.ID)).Scan(&attempts))
	assert.Equal(t, 2, attempts, "it is handed out no more")
}

// TestMessageSealing_AKeyThatIsNotThereSpendsNoAttempt claims under a
// root key that opens nothing, and then under the right one.
func TestMessageSealing_AKeyThatIsNotThereSpendsNoAttempt(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	w.post(w.to, "key-1", "hello")
	const swap = `UPDATE cowork_space_keys SET wrapped = $1`
	var good string
	require.NoError(t, w.p.QueryRow(ctx, `SELECT wrapped FROM cowork_space_keys`).Scan(&good))
	execSQL(t, w.p, swap, good[:len(good)-8]+"AAAAAAA=")
	elsewhere := messagepg.New(w.p, keySpace(t, w.p))
	_, err := elsewhere.Claim(ctx, w.to, time.Minute, 2, nil, nil)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	m, err := message.New(w.to, w.ada, "key-2", "hello")
	require.NoError(t, err)
	_, err = elsewhere.Enqueue(ctx, m, nil)
	assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	assert.Zero(t, w.stored(t, w.ada, "key-2"))

	execSQL(t, w.p, swap, good)
	claim, err := w.claim()
	require.NoError(t, err)
	assert.Equal(t, "hello", claim.Message.Body)
	assert.Equal(t, 1, claim.Message.Attempts)
}

// TestMessageSealing_AMessageOfNoOrganizationIsRefusedAndCounted sends to
// a recipient whose organization is not there, and counts a row one was
// stored for: it can be sealed under no key, so the check says so.
func TestMessageSealing_AMessageOfNoOrganizationIsRefusedAndCounted(t *testing.T) {
	ctx := context.Background()
	w := newSealedQueue(t)
	nobody := grn.New("nowhere", "bot", "nobody")
	m, err := message.New(nobody, w.ada, "key-1", "hello")
	require.NoError(t, err)
	_, err = w.s.Enqueue(ctx, m, nil)
	require.Error(t, err)
	assert.NotEqual(t, errorx.KindInternal, errorx.KindOf(err), "%v", err)
	assert.Zero(t, w.stored(t, w.ada, "key-1"))

	kept := w.post(w.to, "key-2", "hello")
	require.NoError(t, w.docs.Unseal(ctx))
	execSQL(t, w.p, `UPDATE messages SET recipient_grn = $1 WHERE id = $2`, nobody.String(), string(kept.ID))
	left, err := w.docs.Unsealed(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, left["messages"])
}
