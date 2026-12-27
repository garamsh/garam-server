//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// TestEnforcement_ACheckOfManyPairsAnswersEachAsAskedAlone holds that
// checkPermissions, which asks the real service its pairs in one batch,
// answers each as the service answers that one question, which the
// explanation asks alone. An owner and a member ask every action the
// service alone decides on the organization and on a group that exists
// and one that does not, beside a guardrail that forbids the owner what
// the role carries.
func TestEnforcement_ACheckOfManyPairsAnswersEachAsAskedAlone(t *testing.T) {
	s := newEnforcementStack(t, realDecisions)
	require.NoError(t, s.orgs.CreateGroup(context.Background(),
		org.NewGroup(grn.New("acme", org.ServiceTypeGroup, "eng"), "Engineering", s.acme)))
	s.forbid(t, `forbid (principal, action == Iam::Action::"org.invite", resource);`)

	resources := []*apigen.PermissionResource{
		nil,
		{Type: apigen.PermissionResourceTypeGroup, Id: "eng"},
		{Type: apigen.PermissionResourceTypeGroup, Id: "ghost"},
	}
	// What a grant or a delegation also decides is asked of its operation,
	// which this listener is not composed with.
	operations := []string{
		org.ActionOperatorDelegate, org.ActionBotCreate, org.ActionBotTemplatePublish,
		org.ActionExecutionProfileRead, org.ActionBotRecover, org.ActionBotReplace,
		org.ActionBotExecutionRead,
	}
	for name, cookie := range map[string]*http.Cookie{"owner": s.owner, "member": s.member} {
		var pairs []apigen.PermissionCheck
		var alone []apigen.PermissionDecision
		for _, action := range org.Actions() {
			if slices.Contains(operations, action) {
				continue
			}
			for _, resource := range resources {
				query := url.Values{"action": {action}}
				if resource != nil {
					query.Set("resourceType", string(resource.Type))
					query.Set("resourceId", resource.Id)
				}
				status, body := s.get(t, "/v1/orgs/acme/permission-explanation?"+query.Encode(), cookie)
				if status == http.StatusBadRequest {
					continue // no operation checks the action on this kind
				}
				require.Equal(t, http.StatusOK, status, body)
				var explained apigen.PermissionExplanation
				require.NoError(t, json.Unmarshal([]byte(body), &explained))
				if explained.Basis != apigen.BasisPolicyService {
					continue
				}
				pairs = append(pairs, apigen.PermissionCheck{Action: action, Resource: resource})
				alone = append(alone, explained.Decision)
			}
		}
		require.Greater(t, len(pairs), 50, name)
		require.Contains(t, alone, apigen.DecisionAllow, name)
		require.Contains(t, alone, apigen.DecisionDeny, name)
		for from := 0; from < len(pairs); from += 50 {
			to := min(from+50, len(pairs))
			assert.Equal(t, alone[from:to], checkedDecisions(t, s.url, cookie, pairs[from:to]...), "%s: %v", name, pairs[from:to])
		}
	}
	assert.Equal(t, []apigen.PermissionDecision{apigen.DecisionDeny, apigen.DecisionAllow},
		permissionDecisions(t, s.url, s.owner, org.ActionOrgInvite, org.ActionOrgRead), "the guardrail narrows the owner")
}
