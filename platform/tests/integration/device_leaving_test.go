package integration_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/remote"
)

// leaving signs the leaving of d, which the entry of that hash added.
func (d remoteDevice) leaving(t *testing.T, entry remote.Hash) remote.Signed {
	t.Helper()
	signed, err := remote.Leaving{Account: d.owner.String(), Device: d.object.ID(), Entry: entry}.Sign(d.identity)
	require.NoError(t, err)
	return signed
}

func TestDeviceLeaving_IsHandedOutOnceTheBrowserIsOut(t *testing.T) {
	p, store, ada, bob := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	pc := newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth)
	browser := newRemoteDevice(t, ada, remote.KindBrowser, remote.RoleViewer)
	browser.object.ApprovalKey = nil
	list, first := beganBy(t, pc)
	require.NoError(t, service.BeginList(ctx, ada, first, nil, ""))
	adds := addedBy(t, list, pc, browser)
	require.NoError(t, service.Append(ctx, ada, list.ID(), adds))
	require.NoError(t, list.Take(adds))
	added, _ := list.Newest()
	own := browser.leaving(t, added)
	browserID, pcID := browser.object.ID(), pc.object.ID()
	execSQL(t, p, `INSERT INTO remote_envelopes (owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext)
		VALUES ($1, $2, $3, 'live', 1, now(), 'h', decode(repeat('01', 64), 'hex'), decode(repeat('01', 1040), 'hex'))`,
		ada.String(), browserID[:], pcID[:])

	// What is no leaving of a listed browser is refused, and nothing kept.
	assert.ErrorIs(t, service.KeepLeaving(ctx, ada, "", pcID, pc.leaving(t, added)), device.ErrLeaving, "a PC")
	forged := pc.leaving(t, added)
	forged.Document = own.Document
	assert.ErrorIs(t, service.KeepLeaving(ctx, ada, "", browserID, forged), device.ErrLeaving, "another's signature")
	assert.ErrorIs(t, service.KeepLeaving(ctx, ada, "", pcID, own), device.ErrLeaving, "given for another device")
	assert.ErrorIs(t, service.KeepLeaving(ctx, bob, "", browserID, own), device.ErrNoList, "another person")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM remote_leavings`))

	require.NoError(t, service.KeepLeaving(ctx, ada, "", browserID, own))
	kept, err := service.Leavings(ctx, ada)
	require.NoError(t, err)
	assert.Empty(t, kept, "the browser is signed in")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM remote_envelopes`))

	// Handed in without a session: it takes the browser out.
	for name, passed := range map[string]remote.Signed{
		"not a document":      signedBytes(7),
		"another's signature": forged,
		"a PC's":              pc.leaving(t, added),
	} {
		_, _, taken, err := service.Leave(ctx, passed)
		require.NoError(t, err, name)
		assert.False(t, taken, name)
	}
	owner, id, taken, err := service.Leave(ctx, own)
	require.NoError(t, err)
	assert.True(t, taken)
	assert.Equal(t, ada, owner)
	assert.Equal(t, browserID, id)
	kept, err = service.Leavings(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, []remote.Signed{own}, kept)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM remote_envelopes`), "what waited for it")
	session := signedIn(t, p, ada)
	_, err = service.Claim(ctx, ada,
		device.Claimant{Session: session, Chat: true}, browser.claim(t, session))
	assert.ErrorIs(t, err, remote.ErrDeviceUnknown, "a browser that left")
	others, err := service.Leavings(ctx, bob)
	require.NoError(t, err)
	assert.Empty(t, others)

	// It stays released when it is given again.
	require.NoError(t, service.KeepLeaving(ctx, ada, "", browserID, own))
	kept, err = service.Leavings(ctx, ada)
	require.NoError(t, err)
	assert.Len(t, kept, 1)

	// Once an entry removed the browser, the entry says it.
	removes, err := list.SignRemove(browserID, 1_800_000_000_002, pcID, pc.approval)
	require.NoError(t, err)
	require.NoError(t, service.Append(ctx, ada, list.ID(), removes))
	kept, err = service.Leavings(ctx, ada)
	require.NoError(t, err)
	assert.Empty(t, kept)
	_, _, taken, err = service.Leave(ctx, own)
	require.NoError(t, err)
	assert.False(t, taken, "not listed any more")
}
