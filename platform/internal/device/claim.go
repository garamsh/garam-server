package device

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Claimant is a session that claims a device.
type Claimant struct {
	Session string
	// App is a session an app holds, and Chat one of the chat's origin.
	App, Chat bool
}

// Claim keeps which of owner's devices the session is, by the claim
// that device signed, and answers the device. A session is one
// device's, and a device one session's: the newest claim holds. A
// browser's device is claimed by a session of the chat's alone, and any
// other by an app's (ADR-0460).
func (s *Service) Claim(
	ctx context.Context, owner grn.GRN, by Claimant, claim remote.Signed,
) (remote.Hash, error) {
	return s.store.ClaimDevice(ctx, owner, by.Session,
		func(entries, leavings []remote.Signed) (remote.Hash, error) {
			list, err := remote.ReadList(owner.String(), entries, leavings)
			if err != nil {
				return remote.Hash{}, err
			}
			id, err := list.ReadClaim(claim, by.Session)
			if err != nil {
				return remote.Hash{}, err
			}
			// Asked of the list the store holds, so that a device listed
			// while the request waited is asked too. A claim that is read
			// names a listed one.
			switch listed, _ := list.Device(id); {
			case listed.Kind == remote.KindBrowser && !by.Chat:
				return remote.Hash{}, ErrNotTheChats
			case listed.Kind != remote.KindBrowser && !by.App:
				return remote.Hash{}, ErrNotAnApps
			}
			return id, nil
		})
}
