package grpc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

const (
	rulePage  = "grn:acme/iam/document/plan"
	ruleUser  = "grn:root/iam/user/lee"
	ruleBot   = "grn:acme/iam/bot/jin"
	ruleGroup = "grn:acme/iam/group/dev"
)

func written(t *testing.T, principal string, role cowork.Role) string {
	t.Helper()
	text, err := sharePermit(policyfeed.DocumentPage, principal, rulePage, role)
	require.NoError(t, err)
	return text
}

func TestReadDocumentRule_ReadsWhatEachSettingWrites(t *testing.T) {
	doc := grn.New("acme", "document", "plan")
	all := cowork.RoleManage.Actions()
	for _, tc := range []struct {
		name, stored, text string
		want               DocumentRule
	}{
		{
			"a user's share of the page", "document page view", written(t, ruleUser, cowork.RoleView),
			DocumentRule{Kind: RulePageShare, Principals: []string{ruleUser}, Actions: cowork.RoleView.Actions()},
		},
		{
			"a bot's share of the page", "document page edit", written(t, ruleBot, cowork.RoleEdit),
			DocumentRule{Kind: RulePageShare, Principals: []string{ruleBot}, Actions: cowork.RoleEdit.Actions()},
		},
		{
			"a team's share of the page", "document page comment", written(t, ruleGroup, cowork.RoleComment),
			DocumentRule{Kind: RulePageShare, Principals: []string{ruleGroup}, Actions: cowork.RoleComment.Actions()},
		},
		{
			"listed only", "document listed only", listedForbid(doc, rulePage),
			DocumentRule{Kind: RuleListedOnly, Actions: all},
		},
		{
			"a home with its owner", "document bot home", homeForbid(rulePage, ruleBot, ruleUser),
			DocumentRule{Kind: RuleBotHome, Principals: []string{ruleBot, ruleUser}, Actions: all},
		},
		{
			"a home with no owner", "document bot home", homeForbid(rulePage, ruleBot, ""),
			DocumentRule{Kind: RuleBotHome, Principals: []string{ruleBot}, Actions: all},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ReadDocumentRule(tc.stored, rulePage, tc.text)

			require.True(t, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestReadDocumentRule_SaysNothingOfATextWrittenOtherwise(t *testing.T) {
	doc := grn.New("acme", "document", "plan")
	share := written(t, ruleUser, cowork.RoleView)
	for _, tc := range []struct{ name, stored, resource, text string }{
		{"another role than the name", "document page edit", rulePage, share},
		{"another page than the head", "document page view", "grn:acme/iam/document/other", share},
		{"no condition", "document page view", rulePage, `permit (principal == Iam::User::"` + ruleUser + `", action in [Iam::Action::"document.read"], resource == Iam::Document::"` + rulePage + `");`},
		{"a list with a line more", "document listed only", rulePage, listedForbid(doc, rulePage) + "\n"},
		{"a home with a third exception", "document bot home", rulePage, `forbid (principal, action, resource in Iam::Document::"` + rulePage + `")
  unless { principal == Iam::Bot::"` + ruleBot + `" || principal == Iam::User::"` + ruleUser + `" || principal == Iam::User::"x" };`},
		{"a share's name on a home", "document share view", rulePage, homeForbid(rulePage, ruleBot, "")},
		{"no page", "document listed only", "", listedForbid(doc, rulePage)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := ReadDocumentRule(tc.stored, tc.resource, tc.text)

			assert.False(t, ok)
		})
	}
}
