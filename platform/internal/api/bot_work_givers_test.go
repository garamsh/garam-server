package api

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

func TestBearsOnChat(t *testing.T) {
	acme := grn.New(grn.RootOwner, "org", "acme")
	bot := grn.New("acme", "bot", "b-1")
	entity := func(kind, id string) policyrelay.Target {
		return policyrelay.Target{Entity: &policyrelay.Entity{Type: kind, ID: id}}
	}
	choices := func(c policyrelay.Choices) policyrelay.Policy {
		return policyrelay.Policy{Status: policyrelay.StatusActive, Choices: &c}
	}
	written := func(text string) policyrelay.Policy {
		return policyrelay.Policy{Status: policyrelay.StatusActive,
			Body: &policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: text}}
	}
	chat := []string{org.ActionBotChat}
	for name, c := range map[string]struct {
		policy policyrelay.Policy
		bears  bool
	}{
		"any action":          {choices(policyrelay.Choices{}), true},
		"chat":                {choices(policyrelay.Choices{Actions: chat}), true},
		"another action":      {choices(policyrelay.Choices{Actions: []string{org.ActionBotRead}}), false},
		"this bot":            {choices(policyrelay.Choices{Where: []policyrelay.Target{entity("Iam::Bot", bot.String())}}), true},
		"another bot":         {choices(policyrelay.Choices{Where: []policyrelay.Target{entity("Iam::Bot", "x")}}), false},
		"bots":                {choices(policyrelay.Choices{Where: []policyrelay.Target{{Kind: "Iam::Bot"}}}), true},
		"another kind":        {choices(policyrelay.Choices{Where: []policyrelay.Target{{Kind: "Iam::Project"}}}), false},
		"the organization":    {choices(policyrelay.Choices{Where: []policyrelay.Target{{Within: &policyrelay.Entity{Type: "Iam::Org", ID: acme.String()}}}}), true},
		"another org":         {choices(policyrelay.Choices{Where: []policyrelay.Target{{Within: &policyrelay.Entity{Type: "Iam::Org", ID: "x"}}}}), false},
		"a team":              {choices(policyrelay.Choices{Where: []policyrelay.Target{{Within: &policyrelay.Entity{Type: "Iam::Team", ID: "t"}}}}), true},
		"on bots only":        {choices(policyrelay.Choices{Who: []policyrelay.Target{{Kind: "Iam::Bot"}}}), false},
		"on a bot only":       {choices(policyrelay.Choices{Who: []policyrelay.Target{entity("Iam::Bot", "x")}}), false},
		"on a person":         {choices(policyrelay.Choices{Who: []policyrelay.Target{entity("Iam::User", "u")}}), true},
		"code naming chat":    {written(`forbid (principal, action == Iam::Action::"bot.chat", resource);`), true},
		"code naming a role":  {written(`forbid (principal, action in Iam::Action::"role-admin", resource);`), true},
		"code naming no one":  {written(`forbid (principal, action, resource);`), true},
		"code naming another": {written(`forbid (principal, action == Iam::Action::"project.delete", resource);`), false},
		"code barring by what is asked": {written(`forbid (principal, action, resource)
  unless { action == Iam::Action::"bot.read" };`), true},
		"code after a comment":       {written("// why\n" + `forbid (principal, action == Iam::Action::"bot.chat", resource);`), true},
		"code of a list with a role": {written(`forbid (principal, action in [Iam::Action::"bot.read", Iam::Action::"role-admin"], resource);`), true},
		"code of a list without one": {written(`forbid (principal, action in [Iam::Action::"bot.read"], resource);`), false},
		"code of another service":    {written(`forbid (principal, action == Codehub::Action::"repo.delete", resource) unless { principal has x };`), false},
		"code on bots":               {written(`forbid (principal is Iam::Bot, action, resource);`), false},
		"code on a bot":              {written(`forbid (principal == Iam::Bot::"x", action == Iam::Action::"bot.chat", resource);`), false},
		"code on people":             {written(`forbid (principal is Iam::User, action, resource);`), true},
		"code with a head not read": {written(`forbid (principal, // of anyone
  action == Iam::Action::"project.delete", resource);`), true},
		"code of another service's chat": {written(`forbid (principal, action == Codehub::Action::"bot.chat", resource);`), false},
		"a rule of a team": {policyrelay.Policy{Status: policyrelay.StatusActive, Resource: "grn:acme/iam/group/ops",
			Choices: &policyrelay.Choices{}}, true},
		"of another bot": {policyrelay.Policy{Status: policyrelay.StatusActive, Resource: "grn:acme/iam/bot/b-2",
			Choices: &policyrelay.Choices{}}, false},
		"a draft": {policyrelay.Policy{Status: "draft", Choices: &policyrelay.Choices{}}, false},
		"the platform's own": {policyrelay.Policy{Status: policyrelay.StatusActive, ManagedBy: "x",
			Choices: &policyrelay.Choices{}}, false},
		"attached to the bot": {policyrelay.Policy{Status: policyrelay.StatusActive, Resource: bot.String(),
			Choices: &policyrelay.Choices{}}, true},
	} {
		assert.Equal(t, c.bears, bearsOnChat(c.policy, acme, bot), name)
	}
}
