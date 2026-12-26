package document_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/document"
)

func TestEffectOf(t *testing.T) {
	const ada, bot = "grn:root/iam/user/ada", "grn:acme/iam/bot/b"
	share := func(who string, role document.ShareRole) []document.ShareDraft {
		return []document.ShareDraft{{Recipient: who, Role: role}}
	}
	for _, tc := range []struct {
		name          string
		before, after document.Access
		changes       bool
	}{
		{name: "nothing differs", before: document.Access{Listed: []string{"a"}}, after: document.Access{Listed: []string{"a"}}},
		{name: "joins a restricted page", after: document.Access{Listed: []string{"a"}}, changes: true},
		{name: "leaves a restricted page", before: document.Access{Listed: []string{"a"}}, changes: true},
		{name: "a share the move brings", after: document.Access{Shares: share(ada, document.RoleManage)}, changes: true},
		{name: "a share the move takes", before: document.Access{Shares: share(ada, document.RoleManage)}, changes: true},
		{name: "a member's share of no more than everyone's role", after: document.Access{Shares: share(ada, document.RoleView)}},
		{name: "a bot holds no role of everyone's", after: document.Access{Shares: share(bot, document.RoleView)}, changes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := document.EffectOf(tc.before, tc.after, document.RoleView)

			assert.Equal(t, tc.changes, got.ChangesAccess)
			assert.Equal(t, got.Stamp, document.EffectOf(tc.before, tc.after, document.RoleView).Stamp)
			assert.Equal(t, !tc.changes, got.Stamp == document.EffectOf(document.Access{}, document.Access{}, document.RoleView).Stamp,
				"a stamp names the change")
		})
	}
}
