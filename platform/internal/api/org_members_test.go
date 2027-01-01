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
	perms                   []permission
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
	m.permitMore(
		permission{m.ownerG, org.ActionOrgInvitationManage}, permission{m.ownerG, org.ActionOrgMemberRole}, permission{m.ownerG, org.ActionOrgMemberSuspend}, permission{m.ownerG, org.ActionOrgMemberRemove}, permission{m.ownerG, org.ActionOrgDelete}, permission{m.ownerG, org.ActionOrgRead},
		permission{m.ownerG, org.ActionOrgMemberList}, permission{m.ownerG, org.ActionOrgUpdate},
		permission{m.adminG, org.ActionOrgInvitationManage}, permission{m.adminG, org.ActionOrgMemberRole}, permission{m.adminG, org.ActionOrgMemberSuspend}, permission{m.adminG, org.ActionOrgMemberRemove}, permission{m.adminG, org.ActionOrgRead},
		permission{m.adminG, org.ActionOrgUpdate},
		permission{m.memberG, org.ActionOrgRead},
	)
	return m
}

// permitMore allows what the fixture already did and these as well:
// the policy service stub answers by one list, so a test that adds a
// member who acts restates it whole.
func (m *memberFixture) permitMore(more ...permission) {
	m.perms = append(m.perms, more...)
	m.decisions.ExpectedCalls = nil
	m.permit(m.perms...)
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
		permission{m.ownerG, org.ActionOrgInvitationManage}, permission{m.ownerG, org.ActionOrgMemberRole}, permission{m.ownerG, org.ActionOrgMemberSuspend}, permission{m.ownerG, org.ActionOrgMemberRemove}, permission{m.ownerG, org.ActionOrgDelete}, permission{m.ownerG, org.ActionOrgRead},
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

func (m *memberFixture) suspendedAt(t *testing.T, g grn.GRN) bool {
	t.Helper()
	got, err := m.orgs.GetMember(testCtx(t), grn.Org(m.slug), g)
	require.NoError(t, err)
	return got.SuspendedAt != nil
}

func (m *memberFixture) suspension(g grn.GRN) string { return m.path(g) + "/suspension" }

func TestSuspendOrgMember_AdminSuspendsAndResumesAMember(t *testing.T) {
	m := newMemberFixture(t)

	rec := m.do(t, "PUT", m.suspension(m.memberG), "", m.admin)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeBody[apigen.Member](t, rec)
	assert.NotNil(t, got.SuspendedAt, "the answer names when")
	assert.Equal(t, apigen.Role("member"), got.Role, "the role is kept")
	assert.True(t, m.suspendedAt(t, m.memberG))

	again := m.do(t, "PUT", m.suspension(m.memberG), "", m.admin)
	require.Equal(t, http.StatusOK, again.Code, "suspending one suspended already changes nothing")
	assert.Equal(t, got.SuspendedAt, decodeBody[apigen.Member](t, again).SuspendedAt)

	rec = m.do(t, "DELETE", m.suspension(m.memberG), "", m.admin)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, decodeBody[apigen.Member](t, rec).SuspendedAt)
	assert.False(t, m.suspendedAt(t, m.memberG))
}

func TestSuspendOrgMember_ListsTheStateOnTheMember(t *testing.T) {
	m := newMemberFixture(t)
	require.Equal(t, http.StatusOK, m.do(t, "PUT", m.suspension(m.memberG), "", m.admin).Code)

	rec := m.do(t, "GET", "/orgs/"+m.slug+"/members", "", m.owner)
	require.Equal(t, http.StatusOK, rec.Code)
	suspended := map[string]bool{}
	for _, member := range decodeBody[[]apigen.Member](t, rec) {
		suspended[member.UserGrn] = member.SuspendedAt != nil
	}
	assert.Equal(t, map[string]bool{
		m.ownerG.String(): false, m.adminG.String(): false, m.memberG.String(): true,
	}, suspended)
}

func TestSuspendOrgMember_Refusals(t *testing.T) {
	m := newMemberFixture(t)
	tests := []struct {
		name   string
		cookie *http.Cookie
		target grn.GRN
		status int
		reason string
	}{
		{"a member cannot suspend", m.member, m.adminG, http.StatusForbidden, ""},
		{"an admin cannot suspend an owner", m.admin, m.ownerG, http.StatusForbidden, ""},
		{"nobody suspends themselves", m.admin, m.adminG, http.StatusConflict, org.ReasonSuspendSelf},
		{"an owner does not suspend themselves", m.owner, m.ownerG, http.StatusConflict, org.ReasonSuspendSelf},
		{"a member who is not here", m.admin, grn.New("root", user.ServiceType, "nobody"), http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := m.do(t, "PUT", m.suspension(tt.target), "", tt.cookie)
			assert.Equal(t, tt.status, rec.Code)
			if tt.reason != "" {
				require.NotNil(t, decodeBody[apigen.Error](t, rec).Reason)
				assert.Equal(t, tt.reason, *decodeBody[apigen.Error](t, rec).Reason)
			}
		})
	}
	assert.False(t, m.suspendedAt(t, m.adminG), "a refusal leaves the member as they were")
	assert.False(t, m.suspendedAt(t, m.ownerG))
}

func TestSuspendOrgMember_TheLastOwnerWhoActsCannotBeSuspended(t *testing.T) {
	m := newMemberFixture(t)
	second := grn.New("root", user.ServiceType, "second-owner-sub")
	secondCookie := m.sessionCookieFor(t, "second-owner-sub", "Second")
	require.NoError(t, m.orgs.AddMember(testCtx(t), org.NewMembership(grn.Org(m.slug), second, org.RoleOwner)))
	m.permitMore(permission{second, org.ActionOrgInvitationManage}, permission{second, org.ActionOrgMemberRole}, permission{second, org.ActionOrgMemberSuspend}, permission{second, org.ActionOrgMemberRemove}, permission{second, org.ActionOrgDelete}, permission{second, org.ActionOrgRead}, permission{second, org.ActionOrgUpdate})
	require.Equal(t, http.StatusOK, m.do(t, "PUT", m.suspension(m.ownerG), "", secondCookie).Code)

	// The first owner is suspended, so the second is the one left: the
	// first, who still holds the permission, cannot suspend them.
	rec := m.do(t, "PUT", m.suspension(second), "", m.owner)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, org.ReasonLastOwner, *decodeBody[apigen.Error](t, rec).Reason)
	assert.False(t, m.suspendedAt(t, second))

	// Resuming the first gives the org two owners who act again.
	require.Equal(t, http.StatusOK, m.do(t, "DELETE", m.suspension(m.ownerG), "", secondCookie).Code)
	assert.Equal(t, http.StatusOK, m.do(t, "PUT", m.suspension(second), "", m.owner).Code)
}

func TestSuspendOrgMember_ASuspendedOwnerDoesNotCountAsTheOneLeft(t *testing.T) {
	m := newMemberFixture(t)
	second := grn.New("root", user.ServiceType, "second-owner-sub")
	require.NoError(t, m.orgs.AddMember(testCtx(t), org.NewMembership(grn.Org(m.slug), second, org.RoleOwner)))
	require.Equal(t, http.StatusOK, m.do(t, "PUT", m.suspension(second), "", m.owner).Code)

	rec := m.do(t, "PATCH", m.path(m.ownerG), `{"role":"admin"}`, m.owner)
	assert.Equal(t, http.StatusConflict, rec.Code, "the other owner is suspended, so this one is the last")
	assert.Equal(t, org.ReasonLastOwner, *decodeBody[apigen.Error](t, rec).Reason)
}
