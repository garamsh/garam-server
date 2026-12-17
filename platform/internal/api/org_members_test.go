package api_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// memberFixture is an org "acme" of an owner, an administrator and a
// plain member, with the actions each role holds permitted.
type memberFixture struct {
	*fixture
	slug                    string
	owner, admin, member    *http.Cookie
	ownerG, adminG, memberG grn.GRN
}

func newMemberFixture(t *testing.T) *memberFixture {
	t.Helper()
	f := newFixture(t)
	m := &memberFixture{fixture: f}
	m.owner = f.sessionCookieFor(t, "owner-sub", "Owner")
	m.admin = f.sessionCookieFor(t, "admin-sub", "Admin")
	m.member = f.sessionCookieFor(t, "member-sub", "Member")
	m.slug = createOrg(t, f, m.owner, "acme")
	m.ownerG = grn.New("root", user.ServiceType, "owner-sub")
	m.adminG = grn.New("root", user.ServiceType, "admin-sub")
	m.memberG = grn.New("root", user.ServiceType, "member-sub")
	og := grn.Org(m.slug)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(og, m.adminG, org.RoleAdmin)))
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(og, m.memberG, org.RoleMember)))
	f.permit(
		permission{m.ownerG, org.ActionOrgInvite}, permission{m.ownerG, org.ActionOrgDelete}, permission{m.ownerG, org.ActionOrgRead},
		permission{m.adminG, org.ActionOrgInvite}, permission{m.adminG, org.ActionOrgRead},
		permission{m.memberG, org.ActionOrgRead},
	)
	return m
}

func (m *memberFixture) path(g grn.GRN) string {
	return "/orgs/" + m.slug + "/members/" + url.PathEscape(g.String())
}

func (m *memberFixture) roleOf(t *testing.T, g grn.GRN) org.Role {
	t.Helper()
	got, err := m.orgs.GetMember(testCtx(t), grn.Org(m.slug), g)
	require.NoError(t, err)
	return got.Role
}

func TestUpdateOrgMember_AdminChangesMemberRole(t *testing.T) {
	m := newMemberFixture(t)
	rec := m.do(t, "PATCH", m.path(m.memberG), `{"role":"admin"}`, m.admin)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, apigen.Role("admin"), decodeBody[apigen.Member](t, rec).Role)
	assert.Equal(t, org.RoleAdmin, m.roleOf(t, m.memberG))
}

func TestUpdateOrgMember_Refusals(t *testing.T) {
	m := newMemberFixture(t)
	tests := []struct {
		name   string
		cookie *http.Cookie
		target grn.GRN
		body   string
		status int
		stays  org.Role
	}{
		{"member cannot change roles", m.member, m.adminG, `{"role":"member"}`, http.StatusForbidden, org.RoleAdmin},
		{"admin cannot grant ownership", m.admin, m.memberG, `{"role":"owner"}`, http.StatusForbidden, org.RoleMember},
		{"admin cannot demote an owner", m.admin, m.ownerG, `{"role":"member"}`, http.StatusForbidden, org.RoleOwner},
		{"last owner cannot be demoted", m.owner, m.ownerG, `{"role":"admin"}`, http.StatusConflict, org.RoleOwner},
		{"unknown role", m.owner, m.memberG, `{"role":"root"}`, http.StatusBadRequest, org.RoleMember},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := m.do(t, "PATCH", m.path(tt.target), tt.body, tt.cookie)
			assert.Equal(t, tt.status, rec.Code)
			assert.Equal(t, tt.stays, m.roleOf(t, tt.target), "the row the refusal protects")
		})
	}
	rec := m.do(t, "PATCH", m.path(m.ownerG), `{"role":"admin"}`, m.owner)
	assert.Equal(t, org.ReasonLastOwner, *decodeBody[apigen.Error](t, rec).Reason)
}

// TestMembers_AMemberOfAnotherOrgIsNotFoundHere holds the org scoping:
// a real member of org B, addressed through org A, is 404 for every
// operation, and keeps its role and membership in B.
func TestMembers_AMemberOfAnotherOrgIsNotFoundHere(t *testing.T) {
	m := newMemberFixture(t)
	other := m.fixture.sessionCookieFor(t, "other-owner-sub", "Other")
	otherSlug := createOrg(t, m.fixture, other, "globex")
	otherG := userGRNOf("other-owner-sub")
	m.permit(
		permission{m.ownerG, org.ActionOrgInvite}, permission{m.ownerG, org.ActionOrgDelete}, permission{m.ownerG, org.ActionOrgRead},
	)

	assert.Equal(t, http.StatusNotFound, m.do(t, "PATCH", m.path(otherG), `{"role":"member"}`, m.owner).Code)
	assert.Equal(t, http.StatusNotFound, m.do(t, "DELETE", m.path(otherG), "", m.owner).Code)
	assert.Equal(t, http.StatusNotFound,
		m.do(t, "POST", "/orgs/"+m.slug+"/transfer-ownership", `{"to":"`+otherG.String()+`"}`, m.owner).Code)
	got, err := m.orgs.GetMember(testCtx(t), grn.Org(otherSlug), otherG)
	require.NoError(t, err)
	assert.Equal(t, org.RoleOwner, got.Role)
}

func TestMembers_NotFoundForNobody(t *testing.T) {
	m := newMemberFixture(t)
	nobody := grn.New("root", user.ServiceType, "nobody")
	assert.Equal(t, http.StatusNotFound, m.do(t, "PATCH", m.path(nobody), `{"role":"admin"}`, m.owner).Code)
}

func TestUpdateOrgMember_OwnerGrantsAndDemotes(t *testing.T) {
	m := newMemberFixture(t)
	rec := m.do(t, "PATCH", m.path(m.adminG), `{"role":"owner"}`, m.owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, org.RoleOwner, m.roleOf(t, m.adminG))
	// Two owners: one may now step down.
	rec = m.do(t, "PATCH", m.path(m.ownerG), `{"role":"member"}`, m.owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, org.RoleMember, m.roleOf(t, m.ownerG))
}

func TestRemoveOrgMember(t *testing.T) {
	m := newMemberFixture(t)
	assert.Equal(t, http.StatusForbidden, m.do(t, "DELETE", m.path(m.adminG), "", m.member).Code)
	assert.Equal(t, http.StatusForbidden, m.do(t, "DELETE", m.path(m.ownerG), "", m.admin).Code)
	assert.Equal(t, http.StatusConflict, m.do(t, "DELETE", m.path(m.ownerG), "", m.owner).Code)
	assert.Equal(t, http.StatusNotFound, m.do(t, "DELETE", m.path(grn.New("root", user.ServiceType, "nobody")), "", m.owner).Code)
	assert.Equal(t, org.RoleOwner, m.roleOf(t, m.ownerG))
	assert.Equal(t, http.StatusUnauthorized, m.do(t, "DELETE", m.path(m.memberG), "").Code)

	rec := m.do(t, "DELETE", m.path(m.memberG), "", m.admin)
	require.Equal(t, http.StatusNoContent, rec.Code)
	_, err := m.orgs.GetMember(testCtx(t), grn.Org(m.slug), m.memberG)
	assert.ErrorIs(t, err, org.ErrMemberNotFound)
}

func TestLeaveOrg(t *testing.T) {
	m := newMemberFixture(t)
	stranger := m.sessionCookieFor(t, "stranger-sub", "Stranger")
	assert.Equal(t, http.StatusForbidden, m.do(t, "POST", "/orgs/"+m.slug+"/leave", "", stranger).Code)
	assert.Equal(t, http.StatusConflict, m.do(t, "POST", "/orgs/"+m.slug+"/leave", "", m.owner).Code)

	rec := m.do(t, "POST", "/orgs/"+m.slug+"/leave", "", m.member)
	require.Equal(t, http.StatusNoContent, rec.Code)
	_, err := m.orgs.GetMember(testCtx(t), grn.Org(m.slug), m.memberG)
	assert.ErrorIs(t, err, org.ErrMemberNotFound)
}

func TestTransferOrgOwnership(t *testing.T) {
	m := newMemberFixture(t)
	url := "/orgs/" + m.slug + "/transfer-ownership"
	assert.Equal(t, http.StatusForbidden, m.do(t, "POST", url, `{"to":"`+m.memberG.String()+`"}`, m.admin).Code)
	assert.Equal(t, http.StatusBadRequest, m.do(t, "POST", url, `{"to":"`+m.ownerG.String()+`"}`, m.owner).Code)
	// Handing ownership to one who already owns it is refused, not a no-op.
	_, err := m.orgs.SetMemberRole(testCtx(t), grn.Org(m.slug), m.adminG, org.RoleOwner, "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, m.do(t, "POST", url, `{"to":"`+m.adminG.String()+`"}`, m.owner).Code)
	_, err = m.orgs.SetMemberRole(testCtx(t), grn.Org(m.slug), m.adminG, org.RoleAdmin, "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, m.do(t, "POST", url, `{"to":"`+grn.New("root", user.ServiceType, "nobody").String()+`"}`, m.owner).Code)

	rec := m.do(t, "POST", url, `{"to":"`+m.adminG.String()+`"}`, m.owner)
	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, org.RoleOwner, m.roleOf(t, m.adminG))
	assert.Equal(t, org.RoleAdmin, m.roleOf(t, m.ownerG))
}
