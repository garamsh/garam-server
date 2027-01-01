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

// inviterFixture is memberFixture where the plain member also holds a
// permit of iam:org.invite and one of iam:org.update, which the
// administrator holds by role: a question asked without the
// permits is allowed the administrator and refused the member.
func inviterFixture(t *testing.T, roles ...permission) *memberFixture {
	t.Helper()
	m := newMemberFixture(t)
	m.permitMore(roles...)
	byRole := slices.Clone(m.perms)
	byPermit := []permission{
		{m.memberG, org.ActionOrgInvitationManage}, {m.memberG, org.ActionOrgMemberRole},
		{m.memberG, org.ActionOrgMemberSuspend}, {m.memberG, org.ActionOrgMemberRemove}, {m.memberG, org.ActionOrgUpdate},
		{m.memberG, org.ActionGroupMemberAdd}, {m.memberG, org.ActionGroupGrant},
	}
	m.decisions.ExpectedCalls = nil
	m.answers(func(q policydecision.Question) (bool, error) {
		asked := permission{q.Subject, q.Action}
		return slices.Contains(byRole, asked) ||
			!q.WithoutPermits && slices.Contains(byPermit, asked), nil
	})
	return m
}

func TestMembers_APermitToInviteReachesMembersAlone(t *testing.T) {
	m := inviterFixture(t)
	invitations := "/orgs/" + m.slug + "/invitations"

	for _, refused := range []struct{ method, path, body string }{
		{"PATCH", m.path(m.memberG), `{"role":"admin"}`},
		{"PATCH", m.path(m.adminG), `{"role":"member"}`},
		{"PUT", m.path(m.adminG) + "/suspension", ""},
		{"DELETE", m.path(m.adminG) + "/suspension", ""},
		{"DELETE", m.path(m.adminG), ""},
		{"POST", invitations, `{"role":"admin"}`},
	} {
		rec := m.do(t, refused.method, refused.path, refused.body, m.member)
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s %s", refused.method, refused.path, rec.Body.String())
	}
	assert.Equal(t, org.RoleMember, m.roleOf(t, m.memberG))
	assert.Equal(t, org.RoleAdmin, m.roleOf(t, m.adminG))

	// The permit still does what it says of members.
	rec := m.do(t, "POST", invitations, `{"role":"member"}`, m.member)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func TestMembers_AnAdministratorReachesAdministrators(t *testing.T) {
	m := inviterFixture(t)
	rec := m.do(t, "POST", "/orgs/"+m.slug+"/invitations", `{"role":"admin"}`, m.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = m.do(t, "PATCH", m.path(m.memberG), `{"role":"admin"}`, m.admin)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = m.do(t, "DELETE", m.path(m.memberG), "", m.admin)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
}

func TestAddGroupMember_APermitDoesNotReachAnAdministratorsTeam(t *testing.T) {
	owner, admin := grn.New("root", user.ServiceType, "owner-sub"), grn.New("root", user.ServiceType, "admin-sub")
	var roles []permission
	for _, who := range []grn.GRN{owner, admin} {
		for _, action := range []string{org.ActionGroupCreate, org.ActionGroupMemberAdd, org.ActionGroupGrant} {
			roles = append(roles, permission{who, action})
		}
	}
	m := inviterFixture(t, roles...)
	orgGRN := grn.Org(m.slug)
	add := func(name, role string, cookie *http.Cookie) int {
		team := createGroup(t, m.fixture, m.owner, m.slug, name)
		rec := m.do(t, "PUT", "/orgs/"+m.slug+"/groups/"+team+"/grants",
			`{"resourceGrn":"`+orgGRN.String()+`","role":"`+role+`"}`, m.owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return m.do(t, "POST", "/orgs/"+m.slug+"/groups/"+team+"/members",
			`{"memberGrn":"`+m.memberG.String()+`"}`, cookie).Code
	}
	assert.Equal(t, http.StatusForbidden, add("leads", "admin", m.member), "a permit, to a team that is an administrator")
	assert.Equal(t, http.StatusNoContent, add("crew", "member", m.member), "control: the permit adds to a member's team")
	assert.Equal(t, http.StatusNoContent, add("heads", "admin", m.admin))
}
