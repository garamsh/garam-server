package device

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Claim keeps which of owner's devices the session is, by the claim
// that device signed, and answers the device. A session is one
// device's, and a device one session's: the newest claim holds.
func (s *Service) Claim(
	ctx context.Context, owner grn.GRN, session string, claim remote.Signed,
) (remote.Hash, error) {
	return s.store.ClaimDevice(ctx, owner, session,
		func(entries, leavings []remote.Signed) (remote.Hash, error) {
			list, err := remote.ReadList(owner.String(), entries, leavings)
			if err != nil {
				return remote.Hash{}, err
			}
			return list.ReadClaim(claim, session)
		})
}
