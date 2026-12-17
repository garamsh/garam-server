package bot

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrUsageLimitReached answers a bot-token exchange for a bot on the
// default bot cluster after its organization used the month's bot-hours
// (ADR-0237 decision 4).
var ErrUsageLimitReached = errorx.New(errorx.KindResourceExhausted,
	"the organization used its bot-hours on the default bot cluster this month")

// UsageNotice kinds, each recorded once an organization and month.
const (
	// NoticeWarning is told when usage first reaches the warning share
	// of the limit.
	NoticeWarning = "warning"
	// NoticeLimit is told when usage first reaches the limit: the
	// hours are all granted and the next exchange is refused.
	NoticeLimit = "limit"
	// NoticeStopped is told when the first exchange of the month is
	// refused and the organization's tokens on the cluster are revoked.
	NoticeStopped = "stopped"
	// NoticeEgressLimit is told once for each stop of a bot's workspace
	// that its place made on its own for the workspace's egress: the bot
	// reports interface 1's STA-2 reason EgressLimit, and its workspace
	// stays stopped until an administrator starts it (garam#2902).
	NoticeEgressLimit = "egress-limit"
	// NoticeConcurrentBotCap is told once for each refusal of a bot's
	// declaration past the cap of concurrent bots the organization's
	// plan admits: the place reports it refused for interface 4's
	// concurrentBotCap, and the bot does not run (garam#2744).
	NoticeConcurrentBotCap = "concurrent-bot-cap"
	// NoticeDiskFull is told once for each stop of a bot's workspace
	// that its place made because the workspace's data volume, the disk
	// the organization's plan gives it, was full: the bot reports
	// interface 1's STA-2 reason DiskFull, and its workspace stays
	// stopped until an administrator starts it (garam#2747).
	NoticeDiskFull = "disk-full"
)

// UsageState is where an organization stands against its limit.
type UsageState string

// The states a month's usage is in.
const (
	UsageOK      UsageState = "ok"
	UsageWarning UsageState = "warning"
	UsageLimit   UsageState = "limit"
)

// UsagePolicy is what a deployment configures: the limit an
// organization has unless it has its own, and the percentage of the
// limit at which it is warned. Neither has a value in code
// (ADR-0237 decision 3).
type UsagePolicy struct {
	// DefaultHours is the bot-hours a calendar month of the default
	// cluster allows an organization with no limit of its own.
	DefaultHours int
	// WarnPercent is the share of the limit, 1 to 99, at which the
	// organization is warned.
	WarnPercent int
}

// Valid reports whether the policy meters at all: a policy with no
// limit configured meters nothing.
func (p UsagePolicy) Valid() bool {
	return p.DefaultHours > 0 && p.WarnPercent > 0 && p.WarnPercent < 100
}

// warnAt is the hour count at which the warning is told, never the
// limit itself, so that the warning comes before the limit does.
func (p UsagePolicy) warnAt(limit int) int {
	at := (limit*p.WarnPercent + 99) / 100
	return min(at, max(limit-1, 1))
}

// Admission is what the store answers of one bot-hour asked for.
type Admission struct {
	// Metered is whether the instance is on the default cluster; where
	// it is not, nothing was counted and the rest is zero.
	Metered bool
	// Organization is the instance's.
	Organization grn.GRN
	// Granted is whether the hour was counted, Hours the month's count
	// after the call and Limit the month's limit.
	Granted bool
	Hours   int
	Limit   int
}

// UsageNoticeRecord is a notice as it was kept.
type UsageNoticeRecord struct {
	Kind string
	At   time.Time
	// Bot is the bot the notice names, on a NoticeEgressLimit, a
	// NoticeConcurrentBotCap or a NoticeDiskFull, and zero otherwise.
	Bot grn.GRN
}

// Usage is an organization's month of the default bot cluster.
type Usage struct {
	Organization grn.GRN
	// Period is the first day of the month, UTC.
	Period  time.Time
	Hours   int
	Limit   int
	State   UsageState
	Notices []UsageNoticeRecord
}

// UsageStore counts bot-hours and keeps what the organization was told.
type UsageStore interface {
	// Admit counts one bot-hour for the organization of the instance
	// where the instance is metered, unless the month already holds the
	// limit, which is the organization's own or defaultHours. Counting
	// and the check are one statement.
	Admit(ctx context.Context, instance grn.GRN, defaultHours int) (Admission, error)
	// Notice keeps the notice of kind for the organization's month and
	// answers whether it is new.
	Notice(ctx context.Context, organization grn.GRN, kind string) (bool, error)
	// RevokeMeteredBotTokens deletes the bot tokens of the
	// organization's metered instances, and no other organization's.
	RevokeMeteredBotTokens(ctx context.Context, organization grn.GRN) error
	// Usage reads the organization's month: its count, its limit and the
	// notices kept.
	Usage(ctx context.Context, organization grn.GRN, defaultHours int) (Usage, error)
}

// meter counts the hour a token exchange for a bot on instance asks
// for, tells the organization what the count crossed, and refuses the
// exchange once the month's hours are all granted, revoking the
// organization's tokens on the cluster.
func (s *service) meter(ctx context.Context, instance grn.GRN) error {
	if s.cfg.Usage == nil || !s.cfg.UsagePolicy.Valid() {
		return nil
	}
	a, err := s.cfg.Usage.Admit(ctx, instance, s.cfg.UsagePolicy.DefaultHours)
	if err != nil || !a.Metered {
		return err
	}
	if !a.Granted {
		if _, err := s.cfg.Usage.Notice(ctx, a.Organization, NoticeStopped); err != nil {
			return err
		}
		if err := s.cfg.Usage.RevokeMeteredBotTokens(ctx, a.Organization); err != nil {
			return err
		}
		return ErrUsageLimitReached
	}
	if a.Hours >= s.cfg.UsagePolicy.warnAt(a.Limit) {
		if _, err := s.cfg.Usage.Notice(ctx, a.Organization, NoticeWarning); err != nil {
			return err
		}
	}
	if a.Hours >= a.Limit {
		if _, err := s.cfg.Usage.Notice(ctx, a.Organization, NoticeLimit); err != nil {
			return err
		}
	}
	return nil
}

// State is where hours stand against limit under the policy.
func (p UsagePolicy) State(hours, limit int) UsageState {
	switch {
	case hours >= limit:
		return UsageLimit
	case hours >= p.warnAt(limit):
		return UsageWarning
	}
	return UsageOK
}
