package grpc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
)

// TestTeamPolicy_IsTheIdentifierThePolicyServiceComputes pins the Go
// computation of a team's grant to the literal the policy service's
// own test holds (policy/crates/grant/src/link_name.rs): the two must
// derive the same name, or the service refuses the write as the write
// of a reserved identifier by a stranger (ADR-0363 decision 2).
func TestTeamPolicy_IsTheIdentifierThePolicyServiceComputes(t *testing.T) {
	l := policyfeed.TeamLink{Team: "grn:acme/iam/group/eng", Resource: "grn:root/iam/org/acme"}
	orgGRN, policy, err := teamPolicy(l, org.RoleAdmin)
	require.NoError(t, err)
	assert.Equal(t, "grn:acme/iam/policy/link-team-admin-b5f57e18b19e9ffc2d946f3452165134", policy)
	assert.Equal(t, "grn:root/iam/org/acme", orgGRN.String())

	_, scoped, err := scopedPolicy("grn:acme/iam/group/eng", org.RoleAdmin)
	require.NoError(t, err)
	assert.NotEqual(t, scoped, policy, "a team's grant and its own role are two policies")
}

// TestTeamPolicy_ResourceAndRoleEachChangeTheName holds that a grant on
// the organization and one on a project, in each role, are six
// policies.
func TestTeamPolicy_ResourceAndRoleEachChangeTheName(t *testing.T) {
	names := map[string]bool{}
	for _, resource := range []string{"grn:root/iam/org/acme", "grn:acme/iam/project/web"} {
		for _, role := range roles {
			_, policy, err := teamPolicy(policyfeed.TeamLink{Team: "grn:acme/iam/group/eng", Resource: resource}, role)
			require.NoError(t, err)
			names[policy] = true
		}
	}
	assert.Len(t, names, 6)
}

func TestTeamPolicy_RefusesAResourceThatIsNoOrganizationOrProject(t *testing.T) {
	_, _, err := teamPolicy(policyfeed.TeamLink{
		Team: "grn:acme/iam/group/eng", Resource: "grn:acme/iam/group/ops",
	}, org.RoleAdmin)
	assert.Error(t, err)
}
