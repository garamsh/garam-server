package integration_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/remote"
)

// listed adds d to w's list, by its PC.
func (w talk) listed(t *testing.T, d remoteDevice) remoteDevice {
	t.Helper()
	adds := addedBy(t, w.list, w.pc, d)
	if d.object.Kind == remote.KindBrowser {
		keepBrowser(t, w.pool, w.list, adds, d)
		return d
	}
	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), adds))
	require.NoError(t, w.list.Take(adds))
	return d
}

// removal is the entry by which w's PC removes d.
func (w talk) removal(t *testing.T, d remoteDevice) remote.Signed {
	t.Helper()
	removes, err := w.list.SignRemove(d.object.ID(), 1_800_000_000_002, w.pc.object.ID(), w.pc.approval)
	require.NoError(t, err)
	return removes
}

// held locks what statement does until the answer is called.
func held(t *testing.T, p *pgxpool.Pool, statement string) func() {
	t.Helper()
	holder, err := p.Begin(t.Context())
	require.NoError(t, err)
	release := sync.OnceFunc(func() { _ = holder.Rollback(context.Background()) })
	t.Cleanup(release)
	_, err = holder.Exec(t.Context(), statement)
	require.NoError(t, err)
	return release
}

// lockWaiters is how many wait for a lock.
func lockWaiters(t *testing.T, p *pgxpool.Pool) int {
	t.Helper()
	return countRows(t, p, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`)
}

func TestDeviceBox_IsOneAccounts(t *testing.T) {
	w := newTalk(t)
	other := newRemoteDevice(t, w.bob, remote.KindPC, remote.RoleBoth)
	_, first := beganBy(t, other)
	require.NoError(t, w.service.BeginList(t.Context(), w.bob, first, nil, ""))
	id := other.object.ID()
	execSQL(t, w.pool, `INSERT INTO remote_envelopes
		(owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext)
		SELECT $1, $2, $2, c, n, now() + interval '1 day', 'h', decode(repeat('01', 64), 'hex'),
			decode(repeat('01', 65552), 'hex')
		FROM generate_series(1, 512) n, unnest(ARRAY['kept', 'live']) c`, w.bob.String(), id[:])

	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1)))
}

func TestDeviceBox_TheBytesOfEveryHostCountTogether(t *testing.T) {
	w := newTalk(t)
	second := w.listed(t, newRemoteDevice(t, w.ada, remote.KindPC, remote.RoleBoth))
	phone := w.phone.object.ID()
	w.fill(t, remote.ClassKept, w.pc.object.ID(), phone, 199, 65552)
	w.fill(t, remote.ClassKept, second.object.ID(), phone, 199, 65552)
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, second, remote.ClassKept, 1)), "room is left")
	w.fill(t, remote.ClassKept, second.object.ID(), w.pc.object.ID(), 114, 65552)
	err := w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1))
	assert.ErrorIs(t, err, device.ErrBoxFull, "neither host holds 32 MiB alone")
}

func TestDeviceBox_WhatEndedIsNotHeld(t *testing.T) {
	w := newTalk(t)
	pc := w.pc.object.ID()
	for i, class := range []remote.Class{remote.ClassKept, remote.ClassLive} {
		require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, class, int64(i+1))))
	}
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ends_at = now()`)
	require.NoError(t, w.send(t, w.pc, w.seal(t, w.pc, w.phone, remote.ClassKept, 1)))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes WHERE ciphertext IS NOT NULL`),
		"the next one deletes what ended before it")

	// One that ended a minute ago is still taken, without its body, also
	// where the box is full.
	execSQL(t, w.pool, `TRUNCATE remote_envelopes`)
	w.fill(t, remote.ClassKept, pc, w.phone.object.ID(), 200, 1040)
	ended := func(h *remote.Head) {
		h.At -= (2 * time.Minute).Milliseconds()
		h.Until = h.At + time.Minute.Milliseconds()
	}
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1, ended)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1, ended)))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes WHERE number = 1`))
	assert.Equal(t, 1, countRows(t, w.pool,
		`SELECT count(*) FROM remote_envelopes WHERE number = 1 AND class = 'kept' AND ciphertext IS NULL`))
}

func TestDeviceBox_IsReadInPages(t *testing.T) {
	w := newTalk(t)
	phone, pc := w.phone.object.ID(), w.pc.object.ID()
	w.fill(t, remote.ClassKept, phone, pc, 250, 1040)
	w.fill(t, remote.ClassLive, phone, pc, 150, 1040)

	seen, pages := map[string]bool{}, 0
	for after := (device.Place{}); ; {
		found, next, err := w.service.Waiting(t.Context(), w.ada, phone, after)
		require.NoError(t, err)
		require.LessOrEqual(t, len(found), 200)
		pages++
		for _, one := range found {
			seen[fmt.Sprint(one.Class, one.Number)] = true
		}
		if next == nil {
			break
		}
		after = *next
	}
	assert.Len(t, seen, 400)
	assert.Equal(t, 3, pages)
}

func TestDeviceBox_ADeviceThatIsOutTakesWhatItSent(t *testing.T) {
	w := newTalk(t)
	browser := newRemoteDevice(t, w.ada, remote.KindBrowser, remote.RoleViewer)
	browser.object.ApprovalKey = nil
	w.listed(t, browser)
	entry, _ := w.list.Newest()
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)))
	require.NoError(t, w.send(t, browser, w.seal(t, browser, w.pc, remote.ClassKept, 1)))

	_, _, left, err := w.service.Leave(t.Context(), browser.leaving(t, entry))
	require.NoError(t, err)
	require.True(t, left)
	assert.Len(t, w.waiting(t, w.pc.object.ID()), 1, "what the browser that left sent")

	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), w.removal(t, w.phone)))
	assert.Empty(t, w.waiting(t, w.pc.object.ID()), "what the removed phone sent")
}

func TestDeviceList_IsNotBegunAnewWithItsOwnFirstEntry(t *testing.T) {
	w := newTalk(t)
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)))
	require.NoError(t, w.service.Append(t.Context(), w.ada, w.list.ID(), w.removal(t, w.phone)))
	removes := w.removal(t, w.phone)
	require.NoError(t, w.list.Take(removes))
	last, _ := w.list.Newest()

	err := w.service.BeginList(t.Context(), w.ada, w.list.Entries()[0], &last, "")
	assert.ErrorIs(t, err, device.ErrListMoved)
	assert.Equal(t, 3, countRows(t, w.pool, `SELECT count(*) FROM remote_list_entries`))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_devices WHERE removed_sequence IS NOT NULL`))
}

func TestDeviceApproval_BegunAgainKeepsItsParts(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	id := remote.RandomID{1}
	begun, err := service.BeginApproval(ctx, ada, id, remote.WayQR, "")
	require.NoError(t, err)
	_, err = service.GivePart(ctx, ada, id, device.PartProof, partValue(1))
	require.NoError(t, err)

	again, err := service.BeginApproval(ctx, ada, id, remote.WayQR, "")
	require.NoError(t, err)
	assert.Equal(t, partValue(1).Value, again.Proof)
	assert.Equal(t, begun.Ends, again.Ends, "its 2 minutes are not begun anew")
	_, err = service.BeginApproval(ctx, ada, id, remote.WayNumbers, "")
	assert.ErrorIs(t, err, device.ErrPartGiven)
	open, err := service.OpenApproval(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, partValue(1).Value, open.Proof)
	assert.Equal(t, remote.WayQR, open.Way)
}

// Both are held at the write, after each read the approval unless the
// read itself waits.
func TestDeviceApproval_OfTwoWhoGiveAPartAtOnceOneDoes(t *testing.T) {
	p, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	id := remote.RandomID{1}
	_, err := service.BeginApproval(ctx, ada, id, remote.WayQR, "")
	require.NoError(t, err)
	release := held(t, p, `LOCK TABLE remote_approvals IN SHARE MODE`)

	given := make(chan error, 2)
	for _, value := range []byte{1, 2} {
		go func() {
			_, err := service.GivePart(ctx, ada, id, device.PartProof, partValue(value))
			given <- err
		}()
	}
	require.Eventually(t, func() bool { return lockWaiters(t, p) == 2 }, 10*time.Second, 20*time.Millisecond)
	release()

	first, second := <-given, <-given
	if first == nil {
		first, second = second, first
	}
	assert.ErrorIs(t, first, device.ErrPartGiven)
	assert.NoError(t, second)
}

// Each begins while the phone's removal holds the list, and so sees the
// phone removed.
func TestDeviceRemoval_WhatComesMeanwhileWaitsForIt(t *testing.T) {
	for name, then := range map[string]func(t *testing.T, w talk, session string) func() error{
		"a session claim": func(t *testing.T, w talk, session string) func() error {
			claim := w.phone.claim(t, session)
			return func() error {
				_, err := w.service.Claim(context.Background(), w.ada, session, claim)
				assert.ErrorIs(t, err, remote.ErrDeviceUnknown)
				return nil
			}
		},
		"a key document": func(t *testing.T, w talk, _ string) func() error {
			next := w.phone.keys(t, 2)
			return func() error {
				err := w.service.PutKeyDocument(context.Background(), w.ada, w.phone.object.ID(), next)
				assert.ErrorIs(t, err, device.ErrUnknownDevice)
				return nil
			}
		},
		"a take": func(_ *testing.T, w talk, _ string) func() error {
			return func() error {
				return w.service.Take(context.Background(), w.ada, w.phone.object.ID(), nil)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTalk(t)
			op := then(t, w, signedIn(t, w.pool, w.ada))
			removal := w.removal(t, w.phone)
			during(t, w, removal, op)
		})
	}
	t.Run("a leaving", func(t *testing.T) {
		w := newTalk(t)
		browser := newRemoteDevice(t, w.ada, remote.KindBrowser, remote.RoleViewer)
		browser.object.ApprovalKey = nil
		w.listed(t, browser)
		entry, _ := w.list.Newest()
		leaving := browser.leaving(t, entry)
		during(t, w, w.removal(t, browser), func() error {
			_, _, left, err := w.service.Leave(context.Background(), leaving)
			assert.False(t, left)
			return err
		})
	})
}

// during runs op while the removal holds the list, stopped before its
// end, and requires that op waited for it.
func during(t *testing.T, w talk, removal remote.Signed, op func() error) {
	t.Helper()
	release := held(t, w.pool, `LOCK TABLE remote_key_documents IN SHARE MODE`)
	removed := make(chan error, 1)
	go func() { removed <- w.service.Append(context.Background(), w.ada, w.list.ID(), removal) }()
	require.Eventually(t, func() bool { return lockWaiters(t, w.pool) == 1 }, 10*time.Second, 20*time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- op() }()
	require.Eventually(t, func() bool { return len(done) == 1 || lockWaiters(t, w.pool) == 2 },
		10*time.Second, 20*time.Millisecond)
	assert.Empty(t, done, "it waits for the removal")
	release()
	require.NoError(t, <-removed)
	require.NoError(t, <-done)
}

func TestDeviceBox_AnotherWithAListOfTheirOwnTakesNothingOfIt(t *testing.T) {
	w := newTalk(t)
	other := newRemoteDevice(t, w.bob, remote.KindPC, remote.RoleBoth)
	_, first := beganBy(t, other)
	require.NoError(t, w.service.BeginList(t.Context(), w.bob, first, nil, ""))
	sent := w.seal(t, w.phone, w.pc, remote.ClassKept, 1)
	require.NoError(t, w.send(t, w.phone, sent))

	name := taken(w.phone, remote.ClassKept, 1, sent)
	require.NoError(t, w.service.Take(t.Context(), w.bob, w.pc.object.ID(), []device.Taken{name}))
	assert.Len(t, w.waiting(t, w.pc.object.ID()), 1)
}

// The sweep takes what it can have and waits for nothing, so it and a
// write never wait for each other.
func TestDeviceSweep_PassesOverWhatAnotherWriteHolds(t *testing.T) {
	w := newTalk(t)
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassKept, 1)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 1)))
	require.NoError(t, w.send(t, w.phone, w.seal(t, w.phone, w.pc, remote.ClassLive, 2)))
	_, err := w.service.BeginApproval(t.Context(), w.ada, remote.RandomID{1}, remote.WayQR, "")
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE remote_envelopes SET ends_at = now()`)
	execSQL(t, w.pool, `UPDATE remote_approvals SET expires_at = now()`)
	release := held(t, w.pool, `WITH e AS (SELECT 1 FROM remote_envelopes WHERE number = 1 FOR UPDATE),
		a AS (SELECT 1 FROM remote_approvals FOR UPDATE) SELECT count(*) FROM e, a`)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, w.service.Sweep(ctx))
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes`), "the two numbered 1 are held")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_approvals`))
	release()
	require.NoError(t, w.service.Sweep(t.Context()))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM remote_envelopes WHERE ciphertext IS NULL`))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM remote_approvals`))
}

// One that the device did not sign is passed over without waiting for
// the list it names.
func TestDeviceLeaving_AForgedOneHoldsNoList(t *testing.T) {
	w := newTalk(t)
	browser := newRemoteDevice(t, w.ada, remote.KindBrowser, remote.RoleViewer)
	browser.object.ApprovalKey = nil
	w.listed(t, browser)
	entry, _ := w.list.Newest()
	forged := browser.leaving(t, entry)
	forged.Signature = w.pc.leaving(t, entry).Signature
	held(t, w.pool, `SELECT 1 FROM remote_lists FOR UPDATE`)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, _, left, err := w.service.Leave(ctx, forged)
	require.NoError(t, err)
	assert.False(t, left)
}
