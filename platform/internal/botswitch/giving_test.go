package botswitch_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/botswitch"
	"github.com/garamsh/garam/lib/grn"
)

var (
	scout = grn.New("acme", "bot", "scout")
	ada   = grn.New(grn.RootOwner, "user", "ada")
	bob   = grn.New(grn.RootOwner, "user", "bob")
	ops   = grn.New("acme", "group", "ops")
)

func TestGuardrail_LeavesOutTheChosenAlone(t *testing.T) {
	got := botswitch.Guardrail(scout, botswitch.Chosen{People: []grn.GRN{bob, ada, bob}, Teams: []grn.GRN{ops}})

	assert.Equal(t, `forbid (principal, action == Iam::Action::"bot.chat", resource == Iam::Bot::"grn:acme/iam/bot/scout")
  unless { principal == Iam::User::"`+ada.String()+`" || principal == Iam::User::"`+bob.String()+
		`" || principal in Iam::Team::"grn:acme/iam/group/ops" };`, got)
}

func TestReadGuardrail_ReadsWhatItWrote(t *testing.T) {
	text := botswitch.Guardrail(scout, botswitch.Chosen{People: []grn.GRN{ada}, Teams: []grn.GRN{ops}})

	got, ok := botswitch.ReadGuardrail(scout, text)

	assert.True(t, ok)
	assert.Equal(t, botswitch.Chosen{People: []grn.GRN{ada}, Teams: []grn.GRN{ops}}, got)
}

func TestReadGuardrail_RefusesWhatItDidNotWrite(t *testing.T) {
	text := botswitch.Guardrail(scout, botswitch.Chosen{People: []grn.GRN{ada}})
	for name, edited := range map[string]string{
		"another action":    strings.Replace(text, "bot.chat", "bot.read", 1),
		"a further clause":  strings.Replace(text, " };", " || principal has name };", 1),
		"a permit":          strings.Replace(text, "forbid", "permit", 1),
		"nobody left out":   "forbid (principal, action == Iam::Action::\"bot.chat\", resource == Iam::Bot::\"grn:acme/iam/bot/scout\")\n  unless {  };",
		"another bot's":     botswitch.Guardrail(grn.New("acme", "bot", "other"), botswitch.Chosen{People: []grn.GRN{ada}}),
		"a name of no form": strings.Replace(text, ada.String(), "ada", 1),
	} {
		_, ok := botswitch.ReadGuardrail(scout, edited)
		assert.False(t, ok, name)
	}
}
