package integration_test

import (
	"context"
	"crypto/sha256"
	"sync"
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
	w := talk{pool: p, service: device.NewService(store, time.Now), ada: ada, bob: bob,
		pc:    newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth),
		phone: newRemoteDevice(t, ada, remote.KindPhone, remote.RoleViewer)}
	list, first := beganBy(t, w.pc)
	require.NoError(t, w.service.BeginList(t.Context(), ada, first, nil, ""))
	adds := addedBy(t, list, w.pc, w.phone)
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
	return w.service.Send(t.Context(), w.ada, "", from.object.ID(), envelope, false)
}

func (w talk) waiting(t *testing.T, id remote.Hash) []device.Waiting {
	t.Helper()
	found, next, err := w.service.Waiting(t.Context(), w.ada, id, device.Place{})
	require.NoError(t, err)
	require.Nil(t, next)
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
	assert.ErrorIs(t, w.service.Send(t.Context(), w.bob, "", w.phone.object.ID(), good, false), remote.ErrAccount)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`))

	require.NoError(t, w.send(t, w.phone, good))
	waiting := w.waiting(t, w.pc.object.ID())
	require.Len(t, waiting, 1)
	assert.Equal(t, good, waiting[0].Envelope)
	others, _, err := w.service.Waiting(t.Context(), w.bob, w.pc.object.ID(), device.Place{})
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

// fill leaves count waiting envelopes of class from sender for
// recipient, each with size bytes of ciphertext.
func (w talk) fill(t *testing.T, class remote.Class, recipient, sender remote.Hash, count, size int) {
	t.Helper()
	execSQL(t, w.pool, `INSERT INTO remote_envelopes
		(owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext)
		SELECT $1, $2, $3, $4, n, now() + interval '1 day', 'h', decode(repeat('01', 64), 'hex'),
			decode(repeat('01', $6), 'hex') FROM generate_series(1001, 1000 + $5) n`,
		w.ada.String(), recipient[:], sender[:], string(class), count, size)
}

func TestDeviceEnvelope_NoMoreWaitsThanTheLimits(t *testing.T) {
	w := newTalk(t)
	pc, phone := w.pc.object.ID(), w.phone.object.ID()
	empty := func() { execSQL(t, w.pool, `TRUNCATE remote_envelopes`) }
	toPC := func(class remote.Class, number int64) error {
		return w.send(t, w.phone, w.seal(t, w.phone, w.pc, class, number))
	}
	toPhone := func(class remote.Class, number int64) error {
		return w.send(t, w.pc, w.seal(t, w.pc, w.phone, class, number))
	}

	// Kept ones are counted for each recipient, a host's 200.
	w.fill(t, remote.ClassKept, pc, phone, 200, 1040)
	assert.ErrorIs(t, toPC(remote.ClassKept, 1), device.ErrBoxFull)
	require.NoError(t, toPC(remote.ClassKept, 1001), "one that takes a place")
	require.NoError(t, toPC(remote.ClassLive, 1), "kept ones bound no live one")
	require.NoError(t, toPhone(remote.ClassKept, 1), "what waits for another device")

	// A viewer's are 1,000.
	empty()
	w.fill(t, remote.ClassKept, phone, pc, 999, 1040)
	require.NoError(t, toPhone(remote.ClassKept, 1))
	assert.ErrorIs(t, toPhone(remote.ClassKept, 2), device.ErrBoxFull)
	require.NoError(t, toPC(remote.ClassKept, 1))

	// The bytes of the viewers do not block the hosts, nor the other way.
	empty()
	w.fill(t, remote.ClassKept, phone, pc, 512, 65552)
	assert.ErrorIs(t, toPhone(remote.ClassKept, 1), device.ErrBoxFull)
	require.NoError(t, toPC(remote.ClassKept, 1))
	empty()
	w.fill(t, remote.ClassKept, pc, phone, 199, 65552)
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ciphertext = NULL`)
	w.fill(t, remote.ClassKept, pc, pc, 512, 65552)
	require.NoError(t, toPhone(remote.ClassKept, 1))

	// A head whose body is gone counts for nothing.
	empty()
	w.fill(t, remote.ClassKept, pc, phone, 200, 1040)
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ciphertext = NULL`)
	require.NoError(t, toPC(remote.ClassKept, 1))

	// Live ones: 256 for a sender and a recipient, and the account's
	// bytes.
	empty()
	w.fill(t, remote.ClassLive, pc, phone, 256, 1040)
	assert.ErrorIs(t, toPC(remote.ClassLive, 1), device.ErrBoxFull)
	require.NoError(t, toPhone(remote.ClassLive, 1), "another pair")
	second := newRemoteDevice(t, w.ada, remote.KindPhone, remote.RoleViewer)
	adds := addedBy(t, w.list, w.pc, second)
	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), adds))
	require.NoError(t, w.list.Take(adds))
	require.NoError(t, w.send(t, second, w.seal(t, second, w.pc, remote.ClassLive, 1)), "another sender")
	require.NoError(t, toPC(remote.ClassKept, 1), "live ones bound no kept one")
	empty()
	w.fill(t, remote.ClassLive, phone, pc, 512, 65552)
	assert.ErrorIs(t, toPC(remote.ClassLive, 1), device.ErrBoxFull)
}

// endedHeads puts count heads of ended kept envelopes, size bytes each,
// into what owner holds of sender's to recipient, numbered from first.
func (w talk) endedHeads(
	t *testing.T, owner grn.GRN, recipient, sender remote.Hash, first, count, size int,
) {
	t.Helper()
	execSQL(t, w.pool, `INSERT INTO remote_envelopes
		(owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature)
		SELECT $1, $2, $3, 'kept', n, now() - interval '1 minute', decode(repeat('01', $6), 'hex'),
			decode(repeat('01', 64), 'hex') FROM generate_series($4::int, $4::int + $5 - 1) n`,
		owner.String(), recipient[:], sender[:], first, count, size)
}

// The heads of ended kept ones are held for 30 days, so their bytes are
// bounded by what is refused: a sender's own, and an account's.
func TestDeviceEnvelope_NoKeptOneIsTakenPastTheEndedHeads(t *testing.T) {
	w := newTalk(t)
	pc, phone := w.pc.object.ID(), w.phone.object.ID()
	ended := func(h *remote.Head) { h.Until = h.At - 1; h.At -= 2 }
	others := make([]remoteDevice, 4)
	for i := range others {
		others[i] = newRemoteDevice(t, w.ada, remote.KindPhone, remote.RoleViewer)
		adds := addedBy(t, w.list, w.pc, others[i])
		require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), adds))
		require.NoError(t, w.list.Take(adds))
	}
	// Another account's heads are not counted here.
	other := newRemoteDevice(t, w.bob, remote.KindPC, remote.RoleBoth)
	_, first := beganBy(t, other)
	require.NoError(t, w.service.BeginList(t.Context(), w.bob, first, nil, ""))
	w.endedHeads(t, w.bob, other.object.ID(), other.object.ID(), 1001, 1, 1)

	// 2,048 heads of 16 KiB are 32 MiB, one sender's bound. The head of
	// one that still waits is not an ended one.
	w.endedHeads(t, w.ada, pc, phone, 1001, 2048, 16384)
	for _, number := range []int64{4, 1} {
		require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, number)), "at the bound")
	}
	w.endedHeads(t, w.ada, pc, phone, 5001, 1, 1)
	kept := w.seal(t, w.phone, w.pc, remote.ClassKept, 2)
	assert.ErrorIs(t, w.send(t, w.phone, kept), device.ErrBoxFull)
	assert.ErrorIs(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 3, ended)),
		device.ErrBoxFull, "one that ended already leaves a head too")
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLatest, 1)))
	require.NoError(t, w.send(t, w.pc, w.seal(t, w.pc, w.phone, remote.ClassKept, 1)),
		"one sender's bound is not another's")
	execSQL(t, w.pool, `DELETE FROM remote_envelopes WHERE number = 5001`)
	require.NoError(t, w.send(t, w.phone, kept))

	// Four senders at their own bound are the account's, 128 MiB.
	execSQL(t, w.pool, `DELETE FROM remote_envelopes WHERE owner_grn = $1`, w.ada.String())
	for _, d := range others {
		w.endedHeads(t, w.ada, pc, d.object.ID(), 1001, 2048, 16384)
	}
	require.NoError(t, w.send(t, w.phone, kept), "at the account's bound")
	w.endedHeads(t, w.ada, pc, others[0].object.ID(), 5001, 1, 1)
	past := w.seal(t, w.phone, w.pc, remote.ClassKept, 5)
	assert.ErrorIs(t, w.send(t, w.phone, past), device.ErrBoxFull)

	// A removed device's heads go with it.
	removes, err := w.list.SignRemove(others[0].object.ID(), 1_800_000_000_002, pc, w.pc.approval)
	require.NoError(t, err)
	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), removes))
	require.NoError(t, w.send(t, w.phone, past))
}

// Two that send at once are counted one after the other. The table is
// held so that neither can put its envelope in before both have begun.
func TestDeviceEnvelope_TwoAtOnceDoNotPassALimit(t *testing.T) {
	for _, class := range []remote.Class{remote.ClassKept, remote.ClassLive} {
		t.Run(string(class), func(t *testing.T) {
			w := newTalk(t)
			ctx := t.Context()
			most := map[remote.Class]int{remote.ClassKept: 200, remote.ClassLive: 256}[class]
			w.fill(t, class, w.pc.object.ID(), w.phone.object.ID(), most-1, 1040)
			envelopes := []remote.Envelope{
				w.seal(t, w.phone, w.pc, class, 1), w.seal(t, w.phone, w.pc, class, 2),
			}
			holder, err := w.pool.Begin(ctx)
			require.NoError(t, err)
			release := sync.OnceFunc(func() { _ = holder.Rollback(context.Background()) })
			defer release()
			_, err = holder.Exec(ctx, `LOCK TABLE remote_envelopes IN SHARE MODE`)
			require.NoError(t, err)

			sent := make(chan error, len(envelopes))
			for _, envelope := range envelopes {
				go func() { sent <- w.service.Send(ctx, w.ada, "", w.phone.object.ID(), envelope, false) }()
			}
			require.Eventually(t, func() bool {
				return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'`) == len(envelopes)
			}, 10*time.Second, 20*time.Millisecond)
			release()

			first, second := <-sent, <-sent
			if first == nil {
				first, second = second, first
			}
			assert.ErrorIs(t, first, device.ErrBoxFull)
			assert.NoError(t, second)
			assert.Equal(t, most, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`))
		})
	}
}
