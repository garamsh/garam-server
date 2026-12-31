package machineapi

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/grn"
)

// BotReader reads a bot garam holds by its GRN, and answers
// [bot.ErrBotNotFound] for one it does not. A send reads it inside
// the sender's organization to tell a recipient that names no bot
// from one the policy service can decide, and across the boundary for
// whether the recipient's contact is public (ADR-0321).
type BotReader interface {
	Get(ctx context.Context, g grn.GRN) (*bot.Bot, error)
}

// MailedBots says whether g is a bot that may have mail now: an active
// registered bot, or a declared one. A send inside the sender's
// organization asks the policy service for such a recipient as for one
// [BotReader] answers.
type MailedBots interface {
	HoldsMail(ctx context.Context, g grn.GRN) (bool, error)
}
