package connection

import "github.com/garamsh/garam/lib/grn"

// TokenKind is how a connection token is presented to the host it is
// for. Every token garam hands a gateway is the provider's own access
// token, which the host reads as a bearer token (ADR-0374 decision 5).
const TokenKind = "Bearer"

// UserAgentComment is the text a gateway appends to a request it puts a
// connection token in, as a User-Agent comment, so the host can tell
// whose bot is calling: the bot and the owner it acts for, as their
// GRNs, which carry no name or address (ADR-0374 decision 5). owner is
// zero where garam has no owner to name, and the comment names the bot
// alone.
func UserAgentComment(bot, owner grn.GRN) string {
	comment := "garam-bot=" + bot.String()
	if !owner.IsZero() {
		comment += "; owner=" + owner.String()
	}
	return comment
}
