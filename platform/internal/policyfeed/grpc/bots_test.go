package grpc

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBotPolicies_AreTheIdentifiersTheServiceDerives pins the Go
// computation to the literals the policy service's link_name tests hold
// (ADR-0351): the hex is
// `printf 'grn:acme/iam/bot/helper' | sha256sum | cut -c1-32`. The two
// must derive the same name, or the service refuses the write as the
// write of a reserved identifier by a stranger.
func TestBotPolicies_AreTheIdentifiersTheServiceDerives(t *testing.T) {
	orgGRN, worker, owner, err := botPolicies("grn:acme/iam/bot/helper")

	require.NoError(t, err)
	assert.Equal(t, "grn:root/iam/org/acme", orgGRN.String())
	assert.Equal(t, "grn:acme/iam/policy/link-worker-7e3ee8e8d36b7f391154c9cb19ca91ec", worker)
	assert.Equal(t, "grn:acme/iam/policy/link-bot-owner-7e3ee8e8d36b7f391154c9cb19ca91ec", owner)
}

// TestBotPolicies_TheWorkerLinkIsNamedAsAMembersLinkIs holds the worker
// link to linkPolicy's form, which the service checks a link of the
// organization's scope against whatever its principal.
func TestBotPolicies_TheWorkerLinkIsNamedAsAMembersLinkIs(t *testing.T) {
	orgGRN, worker, _, err := botPolicies("grn:acme/iam/bot/helper")

	require.NoError(t, err)
	assert.Equal(t, linkPolicy(orgGRN, "grn:acme/iam/bot/helper", "worker"), worker)
}

func TestBotPolicies_RefusesAGRNThatIsNoBot(t *testing.T) {
	_, _, _, err := botPolicies("grn:acme/iam/user/lee")
	assert.Error(t, err)
}
