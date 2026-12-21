package mail

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// SendBound counts the invitations each organization mails.
type SendBound interface {
	// TakeSend counts one send for org and reports true where fewer
	// than limit were counted in the window before now; at the bound it
	// counts nothing and reports false.
	TakeSend(ctx context.Context, org grn.GRN, limit int, window time.Duration) (bool, error)
}
