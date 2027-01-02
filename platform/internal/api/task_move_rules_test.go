package api

import (
	"testing"

	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
)

func TestForbidsDocumentsWidely(t *testing.T) {
	org := grn.New("acme", "organization", "acme")
	code := func(text string) policyrelay.Policy {
		return policyrelay.Policy{Kind: policyrelay.KindGuardrail, Body: &policyrelay.Body{Text: text}}
	}
	chosen := func(c policyrelay.Choices) policyrelay.Policy {
		return policyrelay.Policy{Kind: policyrelay.KindGuardrail, Choices: &c}
	}
	onPage := code(`forbid (principal, action == Iam::Action::"document.read", resource);`)
	onPage.Resource = docOf(org, "p1").String()
	for name, tc := range map[string]struct {
		policy policyrelay.Policy
		held   bool
	}{
		"an action named":   {code(`forbid (principal, action == Iam::Action::"document.errand", resource);`), true},
		"every document":    {code(`forbid (principal, action, resource is Iam::Document);`), true},
		"an escaped name":   {code(`forbid (principal, action == Iam::Action::"docu\u{6d}ent.read", resource);`), true},
		"every action":      {code(`forbid (principal, action, resource);`), false},
		"another action":    {code(`forbid (principal, action == Iam::Action::"document.comment", resource);`), false},
		"one page":          {onPage, false},
		"chosen actions":    {chosen(policyrelay.Choices{Actions: []string{"iam:document.write"}}), true},
		"chosen documents":  {chosen(policyrelay.Choices{Where: []policyrelay.Target{{Kind: "Iam::Document"}}}), true},
		"chosen everything": {chosen(policyrelay.Choices{}), false},
		"nothing to read":   {policyrelay.Policy{Kind: policyrelay.KindGuardrail}, true},
		"a permit":          {policyrelay.Policy{Kind: policyrelay.Kind("permit")}, false},
	} {
		assert.Equal(t, tc.held, forbidsDocumentsWidely(org, tc.policy), name)
	}
}
