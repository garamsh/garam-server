package api_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
)

// ADR-0473 decision 3: a permit that names iam:org.delete gives nothing
// of what is the owner's.
func TestOwnersThings_APermitGivesNone(t *testing.T) {
	m := newMemberFixture(t)
	byRole := slices.Clone(m.perms)
	byPermit := []permission{
		{m.adminG, org.ActionOrgDelete},
	}
	m.decisions.ExpectedCalls = nil
	m.answers(func(q policydecision.Question) (bool, error) {
		asked := permission{q.Subject, q.Action}
		return slices.Contains(byRole, asked) ||
			!q.WithoutPermits && slices.Contains(byPermit, asked), nil
	})

	for _, refused := range []struct{ method, path, body string }{
		{"DELETE", "/orgs/" + m.slug, ""},
		{"GET", "/orgs/" + m.slug + "/deletion-preview", ""},
		{"POST", "/orgs/" + m.slug + "/transfer-ownership", `{"to":"` + m.memberG.String() + `"}`},
		{"PATCH", m.path(m.memberG), `{"role":"owner"}`},
	} {
		rec := m.do(t, refused.method, refused.path, refused.body, m.admin)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s %s", refused.method, refused.path, rec.Body.String())
	}
	assert.Equal(t, org.RoleMember, m.roleOf(t, m.memberG))

	// Control: the owner's role does what the permit does not.
	rec := m.do(t, "PATCH", m.path(m.memberG), `{"role":"owner"}`, m.owner)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
