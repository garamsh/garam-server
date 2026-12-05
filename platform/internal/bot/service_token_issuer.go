package bot

import (
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// ServiceTokenIssuer signs a token of subject for audience that actor
// holds, living lifetime and bound to no key (ADR-0209).
type ServiceTokenIssuer interface {
	IssueDelegated(subject, actor grn.GRN, audience string, lifetime time.Duration) (string, error)
}
