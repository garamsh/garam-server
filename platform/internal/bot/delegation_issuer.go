package bot

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/identity"
)

// DelegationIssuer signs a bot's token for its owner (ADR-0362
// decision 2). identity.Issuer implements it.
type DelegationIssuer interface {
	IssueDelegation(ctx context.Context, d identity.Delegation) (identity.Exchanged, error)
}
