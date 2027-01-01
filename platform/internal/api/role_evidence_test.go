package api_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// ADR-0473 decision 4: a role given to a team or project asks the
// evidence of that role, which a permit of the granting action does not
// give.
func TestScopedRoles_ARoleIsGivenByWhoHoldsItsEvidence(t *testing.T) {
	owner, admin := grn.New("root", user.ServiceType, "owner-sub"), grn.New("root", user.ServiceType, "admin-sub")
	var roles []permission
	for _, who := range []grn.GRN{owner, admin} {
		for _, action := range []string{
			org.ActionGroupCreate, org.ActionGroupUpdate, org.ActionGroupGrant,
			org.ActionProjectCreate, org.ActionProjectUpdate, org.ActionProjectGrant,
		} {
			roles = append(roles, permission{who, action})
		}
	}
	m := newMemberFixture(t)
	roles = append(roles, permission{m.memberG, org.ActionOrgRead})
	m.permitMore(roles...)
	byRole := slices.Clone(m.perms)
	var byPermit []permission
	for _, action := range []string{
		org.ActionGroupCreate, org.ActionGroupUpdate, org.ActionGroupGrant,
		org.ActionProjectCreate, org.ActionProjectUpdate, org.ActionProjectGrant, org.ActionOrgUpdate,
	} {
		byPermit = append(byPermit, permission{m.memberG, action})
	}
	m.decisions.ExpectedCalls = nil
	m.answers(func(q policydecision.Question) (bool, error) {
		asked := permission{q.Subject, q.Action}
		return slices.Contains(byRole, asked) ||
			!q.WithoutPermits && slices.Contains(byPermit, asked), nil
	})

	team := createGroup(t, m.fixture, m.owner, m.slug, "crew")
	grants := "/orgs/" + m.slug + "/groups/" + team + "/grants"
	grant := func(role string, cookie *http.Cookie) int {
		return m.do(t, "PUT", grants,
			`{"resourceGrn":"`+grn.Org(m.slug).String()+`","role":"`+role+`"}`, cookie).Code
	}
	groups, projects := "/orgs/"+m.slug+"/groups", "/orgs/"+m.slug+"/projects"

	assert.Equal(t, http.StatusForbidden, grant("admin", m.member), "a team grant")
	assert.Equal(t, http.StatusForbidden,
		m.do(t, "POST", groups, `{"name":"leads","roles":["admin"]}`, m.member).Code, "a team's roles at its making")
	assert.Equal(t, http.StatusForbidden,
		m.do(t, "PATCH", groups+"/"+team, `{"roles":["admin"]}`, m.member).Code, "a team's roles")
	assert.Equal(t, http.StatusForbidden,
		m.do(t, "POST", projects, `{"name":"apollo","roles":["admin"]}`, m.member).Code, "a project's roles")
	assert.Equal(t, http.StatusForbidden,
		m.do(t, "PATCH", groups+"/"+team, `{"roles":["owner"]}`, m.admin).Code, "an administrator gives no ownership")

	// Controls: the permit reaches a member's role, and the
	// administrator gives the administrator's.
	assert.Equal(t, http.StatusOK, grant("member", m.member))
	require.Equal(t, http.StatusOK, grant("admin", m.admin))
	rec := m.do(t, "POST", projects, `{"name":"apollo","roles":["admin"]}`, m.admin)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}
