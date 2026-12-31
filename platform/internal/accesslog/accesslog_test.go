package accesslog_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam/lib/grn"
)

// A refusal of every action there is falls in a kind of line the log
// has.
func TestKindOfAction(t *testing.T) {
	kinds := []string{
		accesslog.KindMembers, accesslog.KindTeams, accesslog.KindProjects, accesslog.KindRules,
		accesslog.KindBots, accesslog.KindApps, accesslog.KindClusters, accesslog.KindProducts,
		accesslog.KindOrganization, accesslog.KindMail, accesslog.KindDocuments, accesslog.KindTasks,
		accesslog.KindChat,
	}
	for _, a := range grn.Actions() {
		assert.True(t, slices.Contains(kinds, accesslog.KindOfAction(a.Name)), a.Name)
	}
	for action, want := range map[string]string{
		"iam:org.invite":      accesslog.KindMembers,
		"iam:org.member-list": accesslog.KindMembers,
		"iam:org.update":      accesslog.KindOrganization,
		"iam:permit.create":   accesslog.KindRules,
		"iam:document.read":   accesslog.KindDocuments,
		"iam:bot.register":    accesslog.KindBots,
		"codehub:repo.read":   accesslog.KindOrganization,
	} {
		assert.Equal(t, want, accesslog.KindOfAction(action), action)
	}
}
