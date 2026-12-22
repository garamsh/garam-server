package bot

import (
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// BotServiceType is the GRN type of a bot garam declared,
	// grn:<org>/iam/bot/<declaration id>.
	BotServiceType = "bot"
	// BotKind is the declared kind that places a bot; no other kind
	// does (ADR-0189 decision 1).
	BotKind = "Bot"
)

var (
	// ErrBotNotPlaced answers a bot no live Bot declaration places on
	// the exchanging record (AUTH-5): one never declared, declared as
	// another kind, placed on another record, tombstoned, or of
	// another organization.
	ErrBotNotPlaced = errorx.New(errorx.KindPermissionDenied, "no live declaration places the bot on this instance")
	// ErrDeclarationIDHeldByBot answers a declaration whose identifier
	// names a bot record of the organization: declared bots and the
	// bot records ADR-0179 renames share one identifier space.
	ErrDeclarationIDHeldByBot = errorx.New(errorx.KindAlreadyExists, "the identifier names a bot the organization already holds")
)

// BotGRN is the GRN of the bot declaration id places in organization.
func BotGRN(organization, id string) grn.GRN {
	return grn.New(organization, BotServiceType, id)
}
