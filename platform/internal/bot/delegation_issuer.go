package bot

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam/lib/grn"
)

// DelegationIssuer reads a declared bot's owner and signs its token
// for them (ADR-0362 decisions 1 and 2). identity.Issuer implements it.
type DelegationIssuer interface {
	DeclaredOwner(ctx context.Context, device, bot grn.GRN) (grn.GRN, error)
	IssueDelegation(ctx context.Context, d identity.Delegation) (identity.Exchanged, error)
}
