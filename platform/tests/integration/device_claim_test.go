package integration_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// signedIn is a new session of owner's.
func signedIn(t *testing.T, p *pgxpool.Pool, owner grn.GRN) string {
	t.Helper()
	var id string
	require.NoError(t, p.QueryRow(t.Context(), `INSERT INTO sessions (token_hash, user_grn, created_at, expires_at)
		VALUES ($1, $2, now(), now() + interval '1 day') RETURNING id::text`,
		uuid.NewString(), owner.String()).Scan(&id))
	return id
}

// claim signs that session is d's.
func (d remoteDevice) claim(t *testing.T, session string) remote.Signed {
	t.Helper()
	id := d.object.ID()
	signed, err := remote.Claim{
		Account: d.owner.String(), At: 1_800_000_000_000, Device: id, Session: session,
	}.Sign(d.identity)
	require.NoError(t, err)
	return signed
}

// claimed is the sessions that hold the device id.
func claimed(t *testing.T, p *pgxpool.Pool, id remote.Hash) []string {
	t.Helper()
	var sessions []string
	require.NoError(t, p.QueryRow(t.Context(), `SELECT COALESCE(array_agg(session_id::text), '{}')
		FROM remote_devices WHERE device_id = $1 AND session_id IS NOT NULL`, id[:]).Scan(&sessions))
	return sessions
}

func TestDeviceClaim_ASessionIsOneDevicesByItsOwnSignature(t *testing.T) {
	p, store, ada, bob := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	pc := newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth)
	phone := newRemoteDevice(t, ada, remote.KindPhone, remote.RoleViewer)
	list, first := beganBy(t, pc)
	require.NoError(t, service.BeginList(ctx, ada, first, nil, ""))
	adds := addedBy(t, list, pc, phone)
	require.NoError(t, service.Append(ctx, ada, list.ID(), adds))
	require.NoError(t, list.Take(adds))
	one, other := signedIn(t, p, ada), signedIn(t, p, ada)
	bobs := signedIn(t, p, bob)
	phoneID, pcID := phone.object.ID(), pc.object.ID()

	refused := func(session string, claim remote.Signed, want error) {
		t.Helper()
		_, err := service.Claim(ctx, ada, device.Claimant{Session: session, App: true}, claim)
		assert.ErrorIs(t, err, want)
	}
	refused(other, phone.claim(t, one), remote.ErrClaim)
	forged := phone.claim(t, one)
	forged.Signature = pc.claim(t, one).Signature
	refused(one, forged, remote.ErrSignature)
	refused(bobs, phone.claim(t, bobs), remote.ErrClaim)
	refused("not-a-session", phone.claim(t, "not-a-session"), remote.ErrClaim)
	_, err := service.Claim(ctx, bob, device.Claimant{Session: bobs, App: true}, phone.claim(t, bobs))
	assert.ErrorIs(t, err, device.ErrNoList, "another person")
	assert.Empty(t, claimed(t, p, phoneID))

	id, err := service.Claim(ctx, ada, device.Claimant{Session: one, App: true}, phone.claim(t, one))
	require.NoError(t, err)
	assert.Equal(t, phoneID, id)
	assert.Equal(t, []string{one}, claimed(t, p, phoneID))

	_, err = service.Claim(ctx, ada, device.Claimant{Session: other, App: true}, phone.claim(t, other))
	require.NoError(t, err)
	assert.Equal(t, []string{other}, claimed(t, p, phoneID), "the newest claim holds")
	refused(other, pc.claim(t, other), device.ErrOtherDevice)
	refused(one, pc.claim(t, one), device.ErrOtherDevice)
	assert.Empty(t, claimed(t, p, pcID), "a session is one device's")

	_, err = service.Claim(ctx, ada, device.Claimant{Session: one, App: true}, phone.claim(t, one))
	require.NoError(t, err)
	removes, err := list.SignRemove(phoneID, 1_800_000_000_002, pcID, pc.approval)
	require.NoError(t, err)
	require.NoError(t, service.Append(ctx, ada, list.ID(), removes), "a claimed device")
	assert.Empty(t, claimed(t, p, phoneID))
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM sessions WHERE id IN ($1, $2)`, one, other),
		"every session that claimed it, not the last alone")
	refused(one, phone.claim(t, one), remote.ErrDeviceUnknown)
}
