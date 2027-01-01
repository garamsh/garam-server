// Package botswitch is the switches over what an organization's
// clusters' bots start by themselves (garam ADR-0481 decisions 12 and
// 15): one of each bot, and one of the organization.
package botswitch

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Hold is which switch keeps given work from starting a bot.
type Hold string

// The switches, the first that holds being the one answered.
const (
	HeldNone  Hold = ""
	HeldByOrg Hold = "org_stopped"
	HeldByBot Hold = "bot_off"
	// HeldUnknown is what stands beside an error: it lets nothing start.
	HeldUnknown Hold = "unknown"
)

// Setting is how a switch stands.
type Setting struct {
	// On is that work starts: the bot's switch is on, or the
	// organization did not stop it.
	On bool
	// ChangedAt is zero where nobody changed it.
	ChangedAt time.Time
	// ChangedBy is zero where nobody changed it, and ChangedByName
	// empty where their account is gone.
	ChangedBy     grn.GRN
	ChangedByName string
}

// ErrChoosing answers a change of who may give a bot work while
// another is being made.
var ErrChoosing = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot.work_changed",
	"who may give this bot work is being changed: read it again", nil)

// Store keeps the switches.
type Store interface {
	// Bot answers the bot's switch.
	Bot(ctx context.Context, org, bot grn.GRN) (Setting, error)
	// Org answers the organization's.
	Org(ctx context.Context, org grn.GRN) (Setting, error)
	// SetBot turns the bot's switch, and off tells the runs of the bot
	// that nobody's turn began to stop, in one transaction. Saying what
	// already holds changes nothing.
	SetBot(ctx context.Context, org, bot grn.GRN, on bool, by grn.GRN) error
	// SetOrg turns the organization's likewise, over every bot of it.
	SetOrg(ctx context.Context, org grn.GRN, on bool, by grn.GRN) error
	// Guardrail answers the GRN of the guardrail kept for who may give
	// the bot work, empty where none is kept.
	Guardrail(ctx context.Context, org, bot grn.GRN) (string, error)
	// KeepGuardrail keeps it, and with an empty one keeps none.
	KeepGuardrail(ctx context.Context, org, bot grn.GRN, guardrail string) error
	// Choosing runs change as the only change of who may give the bot
	// work, and answers ErrChoosing while another runs, or while too many
	// of other bots do.
	Choosing(ctx context.Context, bot grn.GRN, change func() error) error
	// Running counts the open runs that turning a switch off would stop:
	// the bot's, or with a zero bot the organization's.
	Running(ctx context.Context, org, bot grn.GRN) (int, error)
}
