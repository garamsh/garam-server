package integration_test

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// remoteDevice is a device of a person with its private keys.
type remoteDevice struct {
	owner              grn.GRN
	identity, approval *ecdsa.PrivateKey
	receiving          *ecdh.PrivateKey
	receivingAES       *ecdh.PrivateKey
	object             remote.Device
}

func newRemoteDevice(t *testing.T, owner grn.GRN, kind remote.Kind, role remote.Role) remoteDevice {
	t.Helper()
	d := remoteDevice{owner: owner}
	var err error
	d.identity, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	d.approval, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	d.receiving, err = ecdh.X25519().GenerateKey(rand.Reader)
	require.NoError(t, err)
	d.receivingAES, err = ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	identity, err := d.identity.PublicKey.Bytes()
	require.NoError(t, err)
	approval, err := d.approval.PublicKey.Bytes()
	require.NoError(t, err)
	d.object = remote.Device{
		ApprovalKey: &remote.ApprovalKey{Alg: remote.AlgorithmP256, Key: approval},
		IdentityKey: identity, Kind: kind, Name: "A device", Role: role,
		Suites: []int64{remote.SuiteChaCha, remote.SuiteAES},
	}
	d.object.KeyDocument = d.keys(t, 1)
	return d
}

// keys signs the key document of d under sequence.
func (d remoteDevice) keys(t *testing.T, sequence int64) remote.Signed {
	t.Helper()
	signed, err := remote.KeyDocument{
		Account: d.owner.String(), At: 1_800_000_000_000, Device: d.object.ID(), Sequence: sequence,
		// A key has one curve, so each suite has a key of its own.
		Keys: []remote.ReceivingKey{
			{Key: d.receiving.PublicKey().Bytes(), Number: 1, Suites: []int64{remote.SuiteChaCha}},
			{Key: d.receivingAES.PublicKey().Bytes(), Number: 2, Suites: []int64{remote.SuiteAES}},
		},
	}.Sign(d.identity)
	require.NoError(t, err)
	return signed
}

// beganBy is the list d begins, and its first entry.
func beganBy(t *testing.T, d remoteDevice) (*remote.List, remote.Signed) {
	t.Helper()
	list, err := remote.Begin(d.owner.String(), 1_800_000_000_000, d.object, d.approval)
	require.NoError(t, err)
	return list, list.Entries()[0]
}

// addedBy is the entry by which listed adds d to list, after the two
// went through an approval by a code that listed shows.
func addedBy(t *testing.T, list *remote.List, listed, d remoteDevice) remote.Signed {
	t.Helper()
	now := time.UnixMilli(1_800_000_000_001)
	sponsor := remote.AsListed{List: list, Device: listed.object, Identity: listed.identity, Adds: d.object.Kind}
	newcomer := remote.AsNew{Account: d.owner.String(), Device: d.object, Identity: d.identity}
	offered, showing, err := sponsor.ShowCode(now)
	require.NoError(t, err)
	scan, err := newcomer.Scan(showing.Code(), now)
	require.NoError(t, err)
	own, proof, _, err := scan.Offer(offered, now)
	require.NoError(t, err)
	checked, err := showing.Offer(own, proof, now)
	require.NoError(t, err)
	entry, err := list.SignAdd(checked, now, listed.approval)
	require.NoError(t, err)
	return entry
}

// keepBrowser stores the entry adds, which adds the browser d, as a
// release before ADR-0468 did: the service takes no such entry now,
// and what it does for a browser already listed stays. list takes the
// entry.
func keepBrowser(t *testing.T, p *pgxpool.Pool, list *remote.List, adds remote.Signed, d remoteDevice) {
	t.Helper()
	require.NoError(t, list.Take(adds))
	hash, _ := list.Newest()
	require.NoError(t, devicepg.New(p).Append(t.Context(), d.owner, list.ID(), judged(device.Entry{
		Signed: adds, Hash: hash,
		Adds: &device.Listed{
			Device: device.Device{ID: d.object.ID(), Kind: d.object.Kind, Role: d.object.Role,
				IdentityKey: d.object.IdentityKey},
			Keys: device.KeyDocument{Signed: d.object.KeyDocument, Sequence: 1},
		},
	})))
}

// appendAsBefore is Service.Append of the last of entries, but that one
// which adds a browser is stored as a release before ADR-0468 did.
func appendAsBefore(t *testing.T, service *device.Service, store *devicepg.Store,
	owner grn.GRN, id remote.Hash, entries []remote.Signed) error {
	t.Helper()
	next := entries[len(entries)-1]
	err := service.Append(t.Context(), owner, id, next)
	if !errors.Is(err, device.ErrBrowser) {
		return err
	}
	list, err := remote.ReadList(owner.String(), entries, nil)
	require.NoError(t, err)
	devices := list.Devices()
	added := devices[len(devices)-1]
	listed, _ := list.Device(added)
	keys, err := remote.NextKeyDocument(listed.KeyDocument, listed.KeyDocument, owner.String(), listed)
	require.NoError(t, err)
	hash, _ := list.Newest()
	return store.Append(t.Context(), owner, id, judged(device.Entry{Signed: next, Hash: hash,
		Adds: &device.Listed{
			Device: device.Device{ID: added, Kind: listed.Kind, Role: listed.Role, IdentityKey: listed.IdentityKey},
			Keys:   device.KeyDocument{Signed: listed.KeyDocument, Sequence: keys.Sequence},
		}}))
}

// No entry and no approval adds a browser (ADR-0468).
func TestDeviceService_TakesNoBrowser(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	pc := newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth)
	browser := newRemoteDevice(t, ada, remote.KindBrowser, remote.RoleViewer)
	browser.object.ApprovalKey = nil
	list, first := beganBy(t, pc)
	require.NoError(t, service.BeginList(ctx, ada, first, nil, ""))

	assert.ErrorIs(t, service.Append(ctx, ada, list.ID(), addedBy(t, list, pc, browser)), device.ErrBrowser)
	listed, err := service.Devices(ctx, ada)
	require.NoError(t, err)
	assert.Len(t, listed, 1)
	_, err = service.BeginApproval(ctx, ada, remote.RandomID{1}, remote.WayQR, remote.KindBrowser, "")
	assert.ErrorIs(t, err, device.ErrBrowser)
	_, err = service.OpenApproval(ctx, ada)
	assert.ErrorIs(t, err, device.ErrNoApproval)
}

func TestDeviceService_KeepsWhatKeepsTheListsRules(t *testing.T) {
	_, store, ada, bob := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	pc := newRemoteDevice(t, ada, remote.KindPC, remote.RoleBoth)
	phone := newRemoteDevice(t, ada, remote.KindPhone, remote.RoleViewer)
	list, first := beganBy(t, pc)

	assert.ErrorIs(t, service.BeginList(ctx, bob, first, nil, ""), remote.ErrAccount, "another account's document")
	require.NoError(t, service.BeginList(ctx, ada, first, nil, ""))
	adds := addedBy(t, list, pc, phone)
	unlisted, err := list.SignRemove(pc.object.ID(), 1_800_000_000_001, phone.object.ID(), phone.approval)
	require.NoError(t, err)
	assert.ErrorIs(t, service.Append(ctx, ada, list.ID(), unlisted), remote.ErrSigner)
	require.NoError(t, service.Append(ctx, ada, list.ID(), adds))
	assert.ErrorIs(t, service.Append(ctx, ada, list.ID(), adds), remote.ErrPrevious, "the list moved on")
	require.NoError(t, list.Take(adds))

	listed, err := store.Devices(ctx, ada)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	assert.Equal(t, phone.object.ID(), listed[1].ID)
	assert.Equal(t, remote.KindPhone, listed[1].Kind)
	assert.EqualValues(t, phone.object.ApprovalKey.Key, listed[1].ApprovalKey)

	require.NoError(t, service.PutKeyDocument(ctx, ada, phone.object.ID(), phone.keys(t, 3)))
	assert.ErrorIs(t, service.PutKeyDocument(ctx, ada, phone.object.ID(), phone.keys(t, 2)), remote.ErrSequenceLow)
	stolen := phone.keys(t, 4)
	assert.ErrorIs(t, service.PutKeyDocument(ctx, ada, pc.object.ID(), stolen), remote.ErrSignature)

	removes, err := list.SignRemove(phone.object.ID(), 1_800_000_000_002, pc.object.ID(), pc.approval)
	require.NoError(t, err)
	require.NoError(t, service.Append(ctx, ada, list.ID(), removes))
	listed, err = store.Devices(ctx, ada)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, pc.object.ID(), listed[0].ID)
	head, err := store.Head(ctx, ada)
	require.NoError(t, err)
	assert.EqualValues(t, 3, head.Sequence)
}
