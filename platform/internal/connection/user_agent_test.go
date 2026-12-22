package connection_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam/lib/grn"
)

func TestUserAgentComment_NamesTheBotAndTheOwnerItActsFor(t *testing.T) {
	bot := grn.New("acme", "bot", "decl-a")
	assert.Equal(t, "garam-bot=grn:acme/iam/bot/decl-a; owner=grn:root/iam/org/acme", connection.UserAgentComment(bot, grn.Org("acme")))
	assert.Equal(t, "garam-bot=grn:acme/iam/bot/decl-a", connection.UserAgentComment(bot, grn.GRN{}),
		"no owner is named where garam has none")
	assert.Equal(t, "Bearer", connection.TokenKind)
}
