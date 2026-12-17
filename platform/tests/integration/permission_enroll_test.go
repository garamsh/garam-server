package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// enrollOn is the iam:bot.enroll pair on the organization, or on
// bot where one is given.
func enrollOn(bot *grn.GRN) apigen.PermissionCheck {
	check := apigen.PermissionCheck{Action: org.ActionBotEnroll}
	if bot != nil {
		check.Resource = &apigen.PermissionResource{Type: apigen.PermissionResourceTypeBot, Id: bot.Identifier}
	}
	return check
}

// TestCheckPermissions_AnswersBotEnrollAsAWithdrawalDecides holds each
// iam:bot.enroll answer beside the withdrawal or revocation it
// describes, over the standalone service `serve api` composes. Since
// garam ADR-0335 nothing approves a host, so the approvals and the
// supervisor are written as an approval left them. The owner is
// answered allow on the organization and on a bot, and its withdrawal
// succeeds; the member, whose role holds no iam:bot.enroll, is
// answered deny and refused, which is the control that the check is
// not answering allow to everyone. The policy service then denying
// the owner the action turns both answers to deny, and a withdrawal
// and the supervisor's revocation are each refused. iam:bot.create,
// which a delegation grant also decides, is still answered unknown.
func TestCheckPermissions_AnswersBotEnrollAsAWithdrawalDecides(t *testing.T) {
	p := pool(t)
	s := newExecutionStack(t, p)
	held := s.standaloneOf(t)
	withdrawAs := func(cookie *http.Cookie, a seededApproval) int {
		status, _ := s.browse(t, http.MethodDelete, "/v1/orgs/acme/bot-enrollments/"+a.ID, cookie, "")
		return status
	}

	assert.Equal(t, []apigen.PermissionDecision{apigen.DecisionAllow, apigen.DecisionAllow},
		checkedDecisions(t, s.browser, s.owner, enrollOn(nil), enrollOn(&held.bot)), "the owner")
	assert.Equal(t, []apigen.PermissionDecision{apigen.DecisionDeny, apigen.DecisionDeny},
		checkedDecisions(t, s.browser, s.member, enrollOn(nil), enrollOn(&held.bot)), "the member")
	pending := s.seedApproval(t, nil)
	assert.Equal(t, http.StatusForbidden, withdrawAs(s.member, pending), "the withdrawal refuses the member the check denied")
	assert.Equal(t, http.StatusNoContent, withdrawAs(s.owner, pending), "the withdrawal the check allowed")

	ada := grn.New(grn.RootOwner, user.ServiceType, "ada")
	s.decisions.forbid(ada, org.ActionBotEnroll)

	assert.Equal(t, []apigen.PermissionDecision{apigen.DecisionDeny, apigen.DecisionDeny},
		checkedDecisions(t, s.browser, s.owner, enrollOn(nil), enrollOn(&held.bot)), "the service's denial reaches the owner")
	assert.Equal(t, http.StatusForbidden, withdrawAs(s.owner, s.seedApproval(t, nil)), "a withdrawal is refused")
	status, body := s.browse(t, http.MethodDelete, "/v1/orgs/acme/bot-supervisors/"+held.supervisor.Identifier, s.owner, "")
	assert.Equal(t, http.StatusForbidden, status, "the revocation is refused: %s", body)

	require.Equal(t, []apigen.PermissionDecision{apigen.DecisionUnknown},
		checkedDecisions(t, s.browser, s.owner, apigen.PermissionCheck{Action: org.ActionBotCreate}),
		"a delegation grant still decides iam:bot.create")
}
