package bot

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// UsageNotice kinds, each kept once for each stop of a bot's workspace.
// garam counts no bot run time and keeps no limit on it (ADR-0326).
const (
	// NoticeEgressLimit is told once for each stop of a bot's workspace
	// that its place made on its own for the workspace's egress: the bot
	// reports interface 1's STA-2 reason EgressLimit, and its workspace
	// stays stopped until an administrator starts it (garam#2902).
	NoticeEgressLimit = "egress-limit"
	// NoticeDiskFull is told once for each stop of a bot's workspace
	// that its place made because the workspace's data volume was full:
	// the bot reports interface 1's STA-2 reason DiskFull, and its
	// workspace stays stopped until an administrator starts it
	// (garam#2747).
	NoticeDiskFull = "disk-full"
)

// UsageNoticeRecord is a notice as it was kept.
type UsageNoticeRecord struct {
	Kind string
	At   time.Time
	// Bot is the bot the notice names.
	Bot grn.GRN
}

// Usage is an organization's month of stops of its bots' workspaces.
type Usage struct {
	Organization grn.GRN
	// Period is the first day of the month, UTC.
	Period  time.Time
	Notices []UsageNoticeRecord
}

// UsageStore reads what the organization was told.
type UsageStore interface {
	// Usage reads the organization's month: the notices kept.
	Usage(ctx context.Context, organization grn.GRN) (Usage, error)
}
