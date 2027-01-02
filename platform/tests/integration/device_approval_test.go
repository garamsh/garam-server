package integration_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/remote"
)

func partValue(of byte) device.PartValue {
	return device.PartValue{Value: bytes.Repeat([]byte{of}, 32)}
}

func partOffer(of byte) device.PartValue {
	signed := signedBytes(of)
	return device.PartValue{Offer: &signed}
}

func TestDeviceApproval_APartIsGivenOnceAndInTheOrderOfItsWay(t *testing.T) {
	_, store, ada, _ := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	id := remote.RandomID{1}
	_, err := service.BeginApproval(ctx, ada, id, remote.WayNumbers, "", "")
	require.NoError(t, err)
	give := func(part device.Part, v device.PartValue) error {
		_, err := service.GivePart(ctx, ada, id, part, v, "")
		return err
	}

	assert.ErrorIs(t, give(device.PartListedOffer, partOffer(2)), device.ErrPartOrder)
	require.NoError(t, give(device.PartCommitment, partValue(1)))
	assert.ErrorIs(t, give(device.PartNewOffer, partOffer(3)), device.ErrPartOrder)
	require.NoError(t, give(device.PartListedOffer, partOffer(2)))
	require.NoError(t, give(device.PartNewOffer, partOffer(3)))

	require.NoError(t, give(device.PartCommitment, partValue(1)), "the same bytes again")
	require.NoError(t, give(device.PartNewOffer, partOffer(3)), "the same bytes again")
	assert.ErrorIs(t, give(device.PartCommitment, partValue(9)), device.ErrPartGiven)
	assert.ErrorIs(t, give(device.PartListedOffer, partOffer(9)), device.ErrPartGiven)
	assert.ErrorIs(t, give(device.PartNewOffer, partOffer(9)), device.ErrPartGiven)
	assert.ErrorIs(t, give(device.PartProof, partOffer(9)), device.ErrPartForm, "a proof is no offer")

	held, err := service.OpenApproval(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, partValue(1).Value, held.Commitment, "nothing refused was kept")
	assert.Equal(t, partOffer(2).Offer, held.ListedOffer)
	assert.Equal(t, partOffer(3).Offer, held.NewOffer)
	assert.Nil(t, held.Proof)

	// By QR code the offers need no commitment.
	id = remote.RandomID{2}
	_, err = service.BeginApproval(ctx, ada, id, remote.WayQR, "", "")
	require.NoError(t, err)
	require.NoError(t, give(device.PartNewOffer, partOffer(3)))
}

func TestDeviceApproval_AnAccountHasOneWhichEnds(t *testing.T) {
	p, store, ada, bob := deviceOwners(t)
	ctx := t.Context()
	service := device.NewService(store, time.Now)
	first, second := remote.RandomID{1}, remote.RandomID{2}
	begun, err := service.BeginApproval(ctx, ada, first, remote.WayQR, "", "")
	require.NoError(t, err)
	assert.Equal(t, 1, countRows(t, p,
		`SELECT count(*) FROM remote_approvals WHERE expires_at = now() + interval '2 minutes'
			OR expires_at BETWEEN now() + interval '110 seconds' AND now() + interval '2 minutes'`))
	assert.False(t, begun.Ends.IsZero())
	_, err = service.GivePart(ctx, ada, first, device.PartProof, partValue(1), "")
	require.NoError(t, err)

	// Another person neither reads it, gives to it nor ends it.
	_, err = service.OpenApproval(ctx, bob)
	assert.ErrorIs(t, err, device.ErrNoApproval)
	_, err = service.GivePart(ctx, bob, first, device.PartProof, partValue(1), "")
	assert.ErrorIs(t, err, device.ErrApprovalOver)
	require.NoError(t, service.EndApproval(ctx, bob, first))
	held, err := service.OpenApproval(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, first, held.ID)

	// A new one ends the one before, with its parts.
	_, err = service.BeginApproval(ctx, ada, second, remote.WayQR, "", "")
	require.NoError(t, err)
	_, err = service.GivePart(ctx, ada, first, device.PartProof, partValue(1), "")
	assert.ErrorIs(t, err, device.ErrApprovalOver)
	require.NoError(t, service.EndApproval(ctx, ada, first))
	held, err = service.OpenApproval(ctx, ada)
	require.NoError(t, err)
	assert.Equal(t, second, held.ID)
	assert.Nil(t, held.Proof)

	// After its 2 minutes it is neither read nor given to.
	execSQL(t, p, `UPDATE remote_approvals SET expires_at = now()`)
	_, err = service.OpenApproval(ctx, ada)
	assert.ErrorIs(t, err, device.ErrNoApproval)
	_, err = service.GivePart(ctx, ada, second, device.PartProof, partValue(1), "")
	assert.ErrorIs(t, err, device.ErrApprovalOver)

	require.NoError(t, service.EndApproval(ctx, ada, second))
	require.NoError(t, service.EndApproval(ctx, ada, second), "one that is over")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM remote_approvals`))
}
