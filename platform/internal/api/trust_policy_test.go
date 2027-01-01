package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// memTrustPolicies keeps each organization's trusted signers in
// memory, and answers instances as a test sets them.
type memTrustPolicies struct {
	kept      map[string]bot.TrustPolicy
	instances []bot.InstanceTrustPolicy
}

func (m *memTrustPolicies) TrustPolicy(_ context.Context, g grn.GRN) (*bot.TrustPolicy, error) {
	p, ok := m.kept[g.String()]
	if !ok {
		return nil, nil
	}
	return &p, nil
}

func (m *memTrustPolicies) InstanceTrustPolicy(context.Context, grn.GRN) (*bot.TrustPolicy, error) {
	return nil, nil
}

func (m *memTrustPolicies) PutTrustPolicy(_ context.Context, g grn.GRN, p bot.TrustPolicy) error {
	m.kept[g.String()] = p
	return nil
}

func (m *memTrustPolicies) DeleteTrustPolicy(_ context.Context, g grn.GRN) error {
	delete(m.kept, g.String())
	return nil
}

func (m *memTrustPolicies) InstanceTrustPolicies(context.Context, grn.GRN) ([]bot.InstanceTrustPolicy, error) {
	return m.instances, nil
}

// TestTrustPolicy_IsKeptByAnAdministratorAndShownWithWhatClustersReport
// holds the trust policy routes (garam-server#45): a person without
// iam:org.update writes nothing, a policy the cluster could not read is refused,
// each instance's reported access and policy are answered, and
// editing is offered only where an instance reported write.
func TestTrustPolicy_IsKeptByAnAdministratorAndShownWithWhatClustersReport(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	path := "/orgs/" + slug + "/trust-policy"
	assert.Equal(t, http.StatusServiceUnavailable, f.do(t, "GET", path, "", owner).Code, "no store configured")

	store := &memTrustPolicies{kept: map[string]bot.TrustPolicy{}}
	f.server.WithTrustPolicies(store)
	f.permit(permission{userGRNOf("owner-sub"), org.ActionTrustPolicyManage}, permission{userGRNOf("owner-sub"), org.ActionOrgRead})
	other := f.sessionCookieFor(t, "other-sub", "Other")

	rec := f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"trustPolicy":null,"editable":false,"instances":[]}`, rec.Body.String())

	policy := `{"requireSignature":true,"cosign":{"publicKeys":["-----BEGIN PUBLIC KEY-----\nk\n-----END PUBLIC KEY-----\n"],
		"identities":[{"issuer":"https://token.actions.githubusercontent.com","subjectRegExp":"^https://github.com/acme/"}]}}`
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", path, policy, other).Code)
	assert.Empty(t, store.kept)
	for name, refused := range map[string]string{
		"an identity with no subject":     `{"cosign":{"identities":[{"issuer":"https://issuer.example"}]}}`,
		"a regular expression":            `{"cosign":{"identities":[{"issuer":"i","subjectRegExp":"("}]}}`,
		"a trusted root that is not JSON": `{"cosign":{"trustedRoot":"root"}}`,
		"an empty key":                    `{"cosign":{"publicKeys":[""]}}`,
		"a member of another type":        `{"requireSignature":"yes"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, f.do(t, "PUT", path, refused, owner).Code, name)
	}
	assert.Empty(t, store.kept, "nothing refused is kept")

	rec = f.do(t, "PUT", path, policy, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"trustPolicy":`+policy+`,"editable":false,"instances":[]}`, rec.Body.String())
	assert.True(t, store.kept[orgGRNOf(slug).String()].RequireSignature)

	cluster := grn.New(slug, "iam", "instance")
	store.instances = []bot.InstanceTrustPolicy{
		{Instance: cluster, Name: "lab", Access: bot.TrustPolicyAccessRead,
			Policy: json.RawMessage(`{"notation":{"identities":["*"]}}`)},
		{Instance: cluster, Name: "prod", Access: bot.TrustPolicyAccessNone},
	}
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"trustPolicy":`+policy+`,"editable":false,"instances":[
		{"instance":"`+cluster.String()+`","name":"lab","access":"read","trustPolicy":{"notation":{"identities":["*"]}}},
		{"instance":"`+cluster.String()+`","name":"prod","access":"none"}]}`, rec.Body.String(),
		"read: the cluster's own policy, shown as its operator's")
	store.instances[1].Access = bot.TrustPolicyAccessWrite
	rec = f.do(t, "GET", path, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	var view struct {
		Editable bool `json:"editable"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &view))
	assert.True(t, view.Editable, "an instance reported write")

	assert.Equal(t, http.StatusForbidden, f.do(t, "DELETE", path, "", other).Code)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path, "", owner).Code)
	assert.Empty(t, store.kept)
	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", path, "", owner).Code, "keeping none already")
}
