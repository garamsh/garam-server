package device

import (
	"context"
	"encoding/json"
	"errors"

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
func (s *Service) KeepLeaving(ctx context.Context, owner grn.GRN, id remote.Hash, leaving remote.Signed) error {
	return s.store.PutLeaving(ctx, owner, id, false, judgeLeaving(owner, id, leaving))
}

// Leave takes a browser out by its signed leaving alone, whoever hands
// it in, and answers whose it was. One that does not hold is passed
// over without an error, so that the answer tells nothing: taken is
// then false.
func (s *Service) Leave(ctx context.Context, leaving remote.Signed) (owner grn.GRN, id remote.Hash, taken bool, err error) {
	// Read only to find the list the signature is checked against.
	var said remote.Leaving
	if json.Unmarshal(leaving.Document, &said) != nil {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	owner, err = grn.Parse(said.Account)
	if err != nil {
		return grn.GRN{}, remote.Hash{}, false, nil
	}
	err = s.store.PutLeaving(ctx, owner, said.Device, true, judgeLeaving(owner, said.Device, leaving))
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
		list, err := remote.ReadList(owner.String(), entries)
		if err != nil {
			return remote.Signed{}, err
		}
		if len(leaving.Document) > maxDocument || list.Leave(leaving) != nil || !list.Left(id) {
			return remote.Signed{}, ErrLeaving
		}
		return leaving, nil
	}
}
