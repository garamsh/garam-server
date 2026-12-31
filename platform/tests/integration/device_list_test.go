package integration_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// The store keeps what was judged and judges nothing, so these
// documents are bytes of the lengths the tables ask for and say
// nothing.

func signedBytes(of byte) remote.Signed {
	return remote.Signed{Document: []byte{of}, Signature: bytes.Repeat([]byte{of}, 64)}
}

func adding(of byte) device.Entry {
	return device.Entry{Signed: signedBytes(of), Hash: remote.Hash(bytes.Repeat([]byte{of}, 32)),
		Adds: &device.Listed{
			Device: device.Device{ID: remote.Hash(bytes.Repeat([]byte{of}, 32)), Kind: remote.KindPC, Role: remote.RoleBoth,
				IdentityKey: bytes.Repeat([]byte{of}, 65), ApprovalKey: bytes.Repeat([]byte{of}, 65)},
			Keys: device.KeyDocument{Signed: signedBytes(of), Sequence: 1},
		}}
}

func removing(of, what byte) device.Entry {
	id := remote.Hash(bytes.Repeat([]byte{what}, 32))
	return device.Entry{Signed: signedBytes(of), Hash: remote.Hash(bytes.Repeat([]byte{of}, 32)), Removes: &id}
}

func judged(entry device.Entry) func([]remote.Signed) (device.Entry, error) {
	return func([]remote.Signed) (device.Entry, error) { return entry, nil }
}

func deviceOwners(t *testing.T) (*pgxpool.Pool, *devicepg.Store, grn.GRN, grn.GRN) {
	t.Helper()
	p := pool(t)
	ada, bob := grnOf("user", "ada"), grnOf("user", "bob")
	for _, who := range []grn.GRN{ada, bob} {
		require.NoError(t, userpg.New(p).Create(t.Context(), user.New(who, who.Identifier)))
	}
	return p, devicepg.New(p), ada, bob
}

func TestDeviceList_AListTakesAnotherPlaceOnlyByNamingItsLastEntry(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	first, second := adding(1), adding(2)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))
	wrong := remote.Hash{9}

	assert.ErrorIs(t, store.Begin(ctx, ada, second, nil, ""), device.ErrListMoved)
	assert.ErrorIs(t, store.Begin(ctx, ada, second, &wrong, ""), device.ErrListMoved)
	require.NoError(t, store.Begin(ctx, ada, second, &first.Hash, ""))

	head, err := store.Head(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, device.Head{List: second.Hash, Sequence: 1, Last: second.Hash}, head)
	listed, err := store.Devices(ctx, ada)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, second.Adds.ID, listed[0].ID)
}

// The second of two writes reads the list only once the first has kept
// its entry.
func TestDeviceList_TwoEntriesAreJudgedOneAfterTheOther(t *testing.T) {
	p, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	first := adding(1)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))

	reading, held := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(held) })
	// A failed check lets the first write go, so that the test ends.
	defer release()
	slow := make(chan error, 1)
	go func() {
		slow <- store.Append(context.Background(), ada, first.Hash, func([]remote.Signed) (device.Entry, error) {
			close(reading)
			<-held
			return adding(2), nil
		})
	}()
	<-reading
	saw := make(chan int, 1)
	quick := make(chan error, 1)
	go func() {
		quick <- store.Append(context.Background(), ada, first.Hash, func(entries []remote.Signed) (device.Entry, error) {
			saw <- len(entries)
			return adding(3), nil
		})
	}()
	require.Eventually(t, func() bool {
		return countRows(t, p, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%LockHead %'`) > 0
	}, 10*time.Second, 10*time.Millisecond)
	release()

	require.NoError(t, <-slow)
	require.NoError(t, <-quick)
	assert.Equal(t, 2, <-saw)
	entries, err := store.Entries(ctx, ada, first.Hash, 1, 10)
	require.NoError(t, err)
	assert.Equal(t, []remote.Signed{signedBytes(2), signedBytes(3)}, entries)
}

func TestDeviceList_ARemovalTakesTheDevicesKeysAndWhatWaitsForIt(t *testing.T) {
	p, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	first := adding(1)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))
	require.NoError(t, store.Append(ctx, ada, first.Hash, judged(adding(2))))
	execSQL(t, p, `INSERT INTO remote_envelopes (owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext)
		VALUES ($1, $2, $3, 'live', 1, now(), 'h', decode(repeat('01', 64), 'hex'), decode(repeat('01', 1040), 'hex'))`,
		ada.String(), bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{1}, 32))

	require.NoError(t, store.Append(ctx, ada, first.Hash, judged(removing(3, 2))))

	listed, err := store.Devices(ctx, ada)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM remote_envelopes`))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM remote_key_documents`))
	assert.ErrorIs(t, store.Append(ctx, ada, first.Hash, judged(removing(4, 2))), device.ErrUnknownDevice)
}

func TestDeviceList_ARefusedEntryChangesNothing(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	first := adding(1)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))
	refused := errors.New("refused")

	err := store.Append(ctx, ada, first.Hash, func([]remote.Signed) (device.Entry, error) {
		return adding(2), refused
	})

	assert.ErrorIs(t, err, refused)
	head, err := store.Head(ctx, ada)
	require.NoError(t, err)
	assert.EqualValues(t, 1, head.Sequence)
}

func TestDeviceList_APersonReachesNoOtherPersonsList(t *testing.T) {
	_, store, ada, bob := deviceOwners(t)
	ctx := t.Context()
	first := adding(1)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))
	_, err := store.Head(ctx, bob)
	assert.ErrorIs(t, err, device.ErrNoList)
	_, err = store.Entries(ctx, bob, first.Hash, 0, 10)
	assert.ErrorIs(t, err, device.ErrNoList)
	require.NoError(t, store.Begin(ctx, bob, adding(2), nil, ""))

	_, err = store.Entries(ctx, bob, first.Hash, 0, 10)
	assert.ErrorIs(t, err, device.ErrOtherList)
	assert.ErrorIs(t, store.Append(ctx, bob, first.Hash, judged(adding(3))), device.ErrOtherList)
	err = store.PutKeyDocument(ctx, bob, first.Adds.ID, func([]remote.Signed, device.KeyDocument) (device.KeyDocument, error) {
		return device.KeyDocument{Signed: signedBytes(4), Sequence: 2}, nil
	})
	assert.ErrorIs(t, err, device.ErrUnknownDevice)
	listed, err := store.Devices(ctx, bob)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, remote.Hash(bytes.Repeat([]byte{2}, 32)), listed[0].ID)
}

func TestDeviceList_AKeyDocumentIsKeptAsJudged(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	first := adding(1)
	require.NoError(t, store.Begin(ctx, ada, first, nil, ""))

	require.NoError(t, store.PutKeyDocument(ctx, ada, first.Adds.ID, func(entries []remote.Signed, held device.KeyDocument) (device.KeyDocument, error) {
		assert.Len(t, entries, 1)
		assert.Equal(t, first.Adds.Keys, held)
		return device.KeyDocument{Signed: signedBytes(5), Sequence: 2}, nil
	}))

	listed, err := store.Devices(ctx, ada)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, device.KeyDocument{Signed: signedBytes(5), Sequence: 2}, listed[0].Keys)
}
