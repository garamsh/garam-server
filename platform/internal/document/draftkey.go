package document

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// DraftKeys holds the key each person's browser seals unsaved writing
// with in each organization (ADR-0440).
type DraftKeys interface {
	// DraftKey answers the 32 bytes of person's key in org, made at first
	// asking and the same ever after.
	DraftKey(ctx context.Context, org, person grn.GRN) ([]byte, error)
}
