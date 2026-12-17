package operator

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// AssignmentReader answers where a bot currently runs. The bots
// domain owns assignments; this package reads them through this seam.
// It answers a not-found error for a bot that does not exist or is
// not assigned.
type AssignmentReader interface {
	CurrentAssignment(ctx context.Context, bot grn.GRN) (Assignment, error)
}
