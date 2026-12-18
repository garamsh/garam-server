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

// ModelUsage is a bot's month of calls to one model through one model
// route, as its cluster's egress gateway counted them (garam#3103):
// display data, on which garam sets no limit.
type ModelUsage struct {
	Bot          grn.GRN
	Route        string
	Model        string
	Requests     int64
	InputTokens  int64
	OutputTokens int64
	Refused      int64
	// Limits counts the limits of the route the gateway reported the
	// bot's calls reached, and LastLimitAt is the latest, zero where none.
	Limits      int64
	LastLimitAt time.Time
}

// ModelUsageMonth is an organization's month of its bots' model usage.
type ModelUsageMonth struct {
	Organization grn.GRN
	// Period is the first day of the month, UTC.
	Period time.Time
	// Models are by bot, then route and model.
	Models []ModelUsage
}

// UsageStore reads what the organization was told.
type UsageStore interface {
	// Usage reads the organization's month: the notices kept.
	Usage(ctx context.Context, organization grn.GRN) (Usage, error)
	// ModelUsage reads the organization's month of its bots' model usage.
	ModelUsage(ctx context.Context, organization grn.GRN) (ModelUsageMonth, error)
}
