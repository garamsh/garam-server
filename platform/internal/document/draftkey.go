package document

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrDraftKeyNoMember refuses a key to a person who is no member of the
// organization, as one removed while they asked.
var ErrDraftKeyNoMember = errorx.New(errorx.KindPermissionDenied,
	"a draft key is answered to a member of the organization alone")

// DraftKeys holds the key each person's browser seals unsaved writing
// with in each organization (ADR-0440).
type DraftKeys interface {
	// DraftKey answers the 32 bytes of person's key in org, made at first
	// asking and the same ever after.
	DraftKey(ctx context.Context, org, person grn.GRN) ([]byte, error)
}
