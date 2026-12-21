package mail

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// SignInAddressStore keeps, for each user, the Hash of the address the
// user's provider verified at the last sign-in (ADR-0359). An
// invitation mailed to another address refuses that user.
type SignInAddressStore interface {
	// RecordSignInAddress keeps h as user's verified address, replacing
	// an earlier one; a nil h forgets it, for a sign-in whose provider
	// verified none.
	RecordSignInAddress(ctx context.Context, user grn.GRN, h *Hash) error
}
