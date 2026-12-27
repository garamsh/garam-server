package integration_test

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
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
