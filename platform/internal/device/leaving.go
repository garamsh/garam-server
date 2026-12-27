package device

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/json"
	"errors"
	"math/big"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// ErrLeaving refuses a leaving that does not hold for the browser it is
// given for.
var ErrLeaving = errorx.NewWithReason(errorx.KindInvalidArgument,
	errorx.Reason{Code: "remote.leaving"}, "that is not the leaving of a listed browser")

// KeepLeaving keeps the leaving a browser signed as it was approved. It
// is handed to nobody until the browser is signed out.
func (s *Service) KeepLeaving(
	ctx context.Context, owner grn.GRN, session string, id remote.Hash, leaving remote.Signed,
) error {
	return s.store.PutLeaving(ctx, owner, session, id, false, judgeLeaving(owner, id, leaving))
}

// Leave takes a browser out by its signed leaving alone, whoever hands
// it in, and answers whose it was. One that does not hold is passed
// over without an error, so that the answer tells nothing: taken is
// then false.
func (s *Service) Leave(ctx context.Context, leaving remote.Signed) (owner grn.GRN, id remote.Hash, taken bool, err error) {
	// Anyone may call this, so the signature is checked against the key
	// the device was listed with before its list is held and read.
	var said remote.Leaving
	if len(leaving.Document) > maxDocument || json.Unmarshal(leaving.Document, &said) != nil {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	owner, err = grn.Parse(said.Account)
	if err != nil {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	listed, err := s.store.ListedDevice(ctx, owner, said.Device)
	if errors.Is(err, ErrUnknownDevice) {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	if err != nil {
		return grn.GRN{}, remote.Hash{}, false, err
	}
	if !signedBy(leaving, listed.IdentityKey) {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	err = s.store.PutLeaving(ctx, owner, "", said.Device, true, judgeLeaving(owner, said.Device, leaving))
	if errors.Is(err, ErrLeaving) || errors.Is(err, ErrNoList) {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	if err != nil {
		return grn.GRN{}, remote.Hash{}, false, err
	}
	return owner, said.Device, true, nil
}

// Leavings answers the leavings of owner's listed browsers that are
// signed out.
func (s *Service) Leavings(ctx context.Context, owner grn.GRN) ([]remote.Signed, error) {
	return s.store.Leavings(ctx, owner)
}

// judgeLeaving answers leaving where it is that of the listed browser
// id.
func judgeLeaving(
	owner grn.GRN, id remote.Hash, leaving remote.Signed,
) func([]remote.Signed) (remote.Signed, error) {
	return func(entries []remote.Signed) (remote.Signed, error) {
		list, err := remote.ReadList(owner.String(), entries, nil)
		if err != nil {
			return remote.Signed{}, err
		}
		if list.Leave(leaving) != nil || !list.Left(id) {
			return remote.Signed{}, ErrLeaving
		}
		return leaving, nil
	}
}

// signedBy says whether leaving has the signature of key. lib/remote
// checks it again with the whole leaving, against the whole list.
func signedBy(leaving remote.Signed, key []byte) bool {
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), key)
	if err != nil || len(leaving.Signature) != signatureBytes {
		return false
	}
	digest := remote.PurposeLeaving.Hash(leaving.Document)
	half := signatureBytes / 2
	r, t := new(big.Int).SetBytes(leaving.Signature[:half]), new(big.Int).SetBytes(leaving.Signature[half:])
	return ecdsa.Verify(public, digest[:], r, t)
}
