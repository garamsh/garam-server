package integration_test

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// talk is a PC and a phone of ada, both listed.
type talk struct {
	pool      *pgxpool.Pool
	service   *device.Service
	ada, bob  grn.GRN
	list      *remote.List
	pc, phone remoteDevice
}

func newTalk(t *testing.T) talk {
	t.Helper()
	p, store, ada, bob := deviceOwners(t)
	w := talk{pool: p, service: device.NewService(store), ada: ada, bob: bob,
		pc:    newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth),
		phone: newRemoteDevice(t, ada, remote.KindPhone, remote.RoleViewer)}
	list, first := beganBy(t, w.pc)
	require.NoError(t, w.service.BeginList(t.Context(), ada, first, nil))
	adds, err := list.SignAdd(w.phone.object, 1_800_000_000_001, w.pc.object.ID(), w.pc.approval)
	require.NoError(t, err)
	require.NoError(t, w.service.Append(t.Context(), ada, list.ID(), adds))
	require.NoError(t, list.Take(adds))
	w.list = list
	return w
}

// seal is an envelope of from for to, signed as it is after edit.
func (w talk) seal(
	t *testing.T, from, to remoteDevice, class remote.Class, number int64, edit ...func(*remote.Head),
) remote.Envelope {
	t.Helper()
	now := time.Now().UnixMilli()
	last, _ := w.list.Newest()
	head := remote.Head{Account: from.owner.String(), At: now, Class: class, From: from.object.ID(), Key: 1,
		List: last, Number: number, Suite: remote.SuiteChaCha, To: to.object.ID(),
		Until: now + time.Minute.Milliseconds()}
	for _, change := range edit {
		change(&head)
	}
	sealed, err := remote.Seal(head, []byte("a word"), to.receiving.PublicKey().Bytes(), from.identity)
	require.NoError(t, err)
	return sealed
}

func (w talk) send(t *testing.T, from remoteDevice, envelope remote.Envelope) error {
	t.Helper()
	return w.service.Send(t.Context(), w.ada, from.object.ID(), envelope)
}

func (w talk) waiting(t *testing.T, id remote.Hash) []device.Waiting {
	t.Helper()
	found, err := w.service.Waiting(t.Context(), w.ada, id)
	require.NoError(t, err)
	return found
}

func taken(from remoteDevice, class remote.Class, number int64, e remote.Envelope) device.Taken {
	return device.Taken{From: from.object.ID(), Class: class, Number: number,
		CiphertextHash: remote.Hash(sha256.Sum256(e.Ciphertext))}
}

func TestDeviceEnvelope_IsKeptOnlyFromItsSenderToAListedDevice(t *testing.T) {
	w := newTalk(t)
	stranger := newRemoteDevice(t, w.ada, remote.KindPhone, remote.RoleViewer)
	good := w.seal(t, w.phone, w.pc, remote.ClassKept, 1)
	forged := good
	forged.Signature = w.seal(t, w.phone, w.pc, remote.ClassKept, 2).Signature
	swapped := good
	swapped.Ciphertext = w.seal(t, w.phone, w.pc, remote.ClassKept, 2).Ciphertext

	assert.ErrorIs(t, w.send(t, w.pc, good), remote.ErrSender, "from another device's session")
	assert.ErrorIs(t, w.send(t, w.phone, forged), remote.ErrSignature)
	assert.ErrorIs(t, w.send(t, w.phone, swapped), remote.ErrCiphertext)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, stranger, remote.ClassKept, 1)), device.ErrUnknownDevice)
	assert.ErrorIs(t, w.send(t, stranger, w.seal(t, stranger, w.pc, remote.ClassKept, 1)), device.ErrUnknownDevice)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1,
		func(h *remote.Head) { h.Until = h.At + time.Hour.Milliseconds() })), remote.ErrClass)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1,
		func(h *remote.Head) { h.Account = w.bob.String() })), remote.ErrAccount)
	assert.ErrorIs(t, w.service.Send(t.Context(), w.bob, w.phone.object.ID(), good), remote.ErrAccount)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`))

	require.NoError(t, w.send(t, w.phone, good))
	waiting := w.waiting(t, w.pc.object.ID())
	require.Len(t, waiting, 1)
	assert.Equal(t, good, waiting[0].Envelope)
	others, err := w.service.Waiting(t.Context(), w.bob, w.pc.object.ID())
	require.NoError(t, err)
	assert.Empty(t, others)
}

func TestDeviceEnvelope_IsDeletedOnlyByWhatItIs(t *testing.T) {
	w := newTalk(t)
	pc := w.pc.object.ID()
	first := w.seal(t, w.phone, w.pc, remote.ClassKept, 1)
	again := w.seal(t, w.phone, w.pc, remote.ClassKept, 1)
	require.NoError(t, w.send(t, w.phone, first))
	require.NoError(t, w.send(t, w.phone, again))
	require.Len(t, w.waiting(t, pc), 1, "the same number takes its place")

	name := taken(w.phone, remote.ClassKept, 1, first)
	require.NoError(t, w.service.Take(t.Context(), w.ada, pc, []device.Taken{name}))
	require.Len(t, w.waiting(t, pc), 1, "the replaced one was named")
	name = taken(w.phone, remote.ClassKept, 1, again)
	require.NoError(t, w.service.Take(t.Context(), w.ada, w.phone.object.ID(), []device.Taken{name}))
	assert.ErrorIs(t, w.service.Take(t.Context(), w.bob, pc, []device.Taken{name}), device.ErrNoList)
	require.Len(t, w.waiting(t, pc), 1, "named by another than the recipient")
	require.NoError(t, w.service.Take(t.Context(), w.ada, pc, []device.Taken{name}))
	assert.Empty(t, w.waiting(t, pc))

	// Of the latest the highest number alone is held.
	for _, number := range []int64{2, 3, 1} {
		require.NoError(t, w.send(t, w.pc, w.seal(t, w.pc, w.phone, remote.ClassLatest, number)))
	}
	waiting := w.waiting(t, w.phone.object.ID())
	require.Len(t, waiting, 1)
	head, err := remote.ReadHead(waiting[0].Envelope)
	require.NoError(t, err)
	assert.EqualValues(t, 3, head.Number)
}

func TestDeviceEnvelope_WhatEndedIsNotSentAndIsSwept(t *testing.T) {
	w := newTalk(t)
	pc := w.pc.object.ID()
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1)))
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ends_at = now()`)

	waiting := w.waiting(t, pc)
	require.Len(t, waiting, 1, "the head of the kept one")
	assert.Nil(t, waiting[0].Ciphertext)
	require.NoError(t, w.service.Sweep(t.Context()))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes WHERE ciphertext IS NULL`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`))
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ends_at = now() - interval '30 days'`)
	require.NoError(t, w.service.Sweep(t.Context()))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`))
}

func TestDeviceEnvelope_NoMoreIsKeptThanTheLimits(t *testing.T) {
	w := newTalk(t)
	pc, phone := w.pc.object.ID(), w.phone.object.ID()
	fill := func(recipient, sender remote.Hash, count, size int) {
		execSQL(t, w.pool, `TRUNCATE remote_envelopes`)
		execSQL(t, w.pool, `INSERT INTO remote_envelopes
			(owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext)
			SELECT $1, $2, $3, 'kept', n, now() + interval '1 day', 'h', decode(repeat('01', 64), 'hex'),
				decode(repeat('01', $5), 'hex') FROM generate_series(1001, 1000 + $4) n`,
			w.ada.String(), recipient[:], sender[:], count, size)
	}

	fill(pc, phone, 200, 1040)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)), device.ErrBoxFull)
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1001)), "one that takes a place")
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1)), "kept ones alone count")

	// The bytes are the account's, whoever they wait for.
	fill(phone, pc, 512, 65552)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)), device.ErrBoxFull)
}
