package api_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestGroupGrants_GivenAndTakenFromTheTeamsPage gives a team a role on
// its organization, replaces it, reads it on the team and in the list,
// and takes it away (ADR-0363).
func TestGroupGrants_GivenAndTakenFromTheTeamsPage(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	f.permit(
		permission{ownerGRN, org.ActionOrgUpdate}, permission{ownerGRN, org.ActionOrgRead},
		permission{ownerGRN, org.ActionGroupCreate},
		permission{ownerGRN, org.ActionGroupRead},
		permission{ownerGRN, org.ActionGroupGrant},
	)
	team := createGroup(t, f, owner, slug, "design")
	path := "/orgs/" + slug + "/groups/" + team + "/grants"
	orgGRN := grn.Org(slug).String()

	rec := f.do(t, "PUT", path, `{"resourceGrn":"`+orgGRN+`","role":"admin"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.Group](t, rec).Grants
	require.Len(t, got, 1)
	assert.Equal(t, orgGRN, got[0].ResourceGrn)
	assert.Equal(t, apigen.GrantRoleAdmin, got[0].Role)
	assert.Equal(t, ownerGRN.String(), got[0].GrantedBy)

	// A second put on the same resource replaces the role.
	rec = f.do(t, "PUT", path, `{"resourceGrn":"`+orgGRN+`","role":"member"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	got = decodeBody[apigen.Group](t, rec).Grants
	require.Len(t, got, 1)
	assert.Equal(t, apigen.GrantRoleMember, got[0].Role)

	rec = f.do(t, "GET", "/orgs/"+slug+"/groups", "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	groups := decodeBody[apigen.GroupPage](t, rec).Groups
	require.Len(t, groups, 1)
	assert.Len(t, groups[0].Grants, 1, "the team list says what each team gives")

	rec = f.do(t, "DELETE", path+"/"+url.PathEscape(orgGRN), "", owner)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = f.do(t, "GET", "/orgs/"+slug+"/groups/"+team, "", owner)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, decodeBody[apigen.Group](t, rec).Grants)
	rec = f.do(t, "DELETE", path+"/"+url.PathEscape(orgGRN), "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a grant taken away is gone")
}

// TestGroupGrants_RefuseWhatATeamIsNotGiven reads each refusal against
// the accepted put of the same team: owner is a person's alone, a
// resource is the team's organization or its project, and the action
// is the one that activates a role link.
func TestGroupGrants_RefuseWhatATeamIsNotGiven(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	f.permit(
		permission{ownerGRN, org.ActionOrgUpdate}, permission{ownerGRN, org.ActionOrgRead},
		permission{ownerGRN, org.ActionGroupCreate},
		permission{ownerGRN, org.ActionGroupGrant},
	)
	member := f.sessionCookieFor(t, "member-sub", "Member")
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(grn.Org(slug), memberGRN, org.RoleMember)))
	team := createGroup(t, f, owner, slug, "design")
	other := createGroup(t, f, owner, slug, "ops")
	path := "/orgs/" + slug + "/groups/" + team + "/grants"
	orgGRN := grn.Org(slug).String()

	tests := []struct {
		name   string
		path   string
		body   string
		cookie *http.Cookie
		want   int
	}{
		{"owner is a person's alone", path, `{"resourceGrn":"` + orgGRN + `","role":"owner"}`, owner, http.StatusBadRequest},
		{"another organization", path, `{"resourceGrn":"grn:root/iam/org/globex","role":"admin"}`, owner, http.StatusBadRequest},
		{"a team is no resource", path, `{"resourceGrn":"` + grn.New(slug, "group", other).String() + `","role":"admin"}`, owner, http.StatusBadRequest},
		{"no such team", "/orgs/" + slug + "/groups/nope/grants", `{"resourceGrn":"` + orgGRN + `","role":"admin"}`, owner, http.StatusNotFound},
		{"a member without policy.attach", path, `{"resourceGrn":"` + orgGRN + `","role":"admin"}`, member, http.StatusForbidden},
		{"control: accepted", path, `{"resourceGrn":"` + orgGRN + `","role":"admin"}`, owner, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := f.do(t, "PUT", tt.path, tt.body, tt.cookie)
			assert.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}

// TestMemberAccess_SaysWhereEachRoleComesFrom reads a member's own role
// and the team's grant as two entries with their sources, and refuses
// a person who is not a member.
func TestMemberAccess_SaysWhereEachRoleComesFrom(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	f.permit(
		permission{ownerGRN, org.ActionOrgUpdate}, permission{ownerGRN, org.ActionOrgRead},
		permission{ownerGRN, org.ActionGroupCreate},
		permission{ownerGRN, org.ActionGroupMemberAdd},
		permission{ownerGRN, org.ActionGroupGrant},
		permission{ownerGRN, org.ActionOrgMemberList},
		permission{ownerGRN, org.ActionGroupRead},
	)
	orgGRN := grn.Org(slug)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, memberGRN, org.RoleMember)))
	team := createGroup(t, f, owner, slug, "design")
	rec := f.do(t, "POST", "/orgs/"+slug+"/groups/"+team+"/members", `{"memberGrn":"`+memberGRN.String()+`"}`, owner)
	require.Equal(t, http.StatusNoContent, rec.Code)
	rec = f.do(t, "PUT", "/orgs/"+slug+"/groups/"+team+"/grants", `{"resourceGrn":"`+orgGRN.String()+`","role":"admin"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = f.do(t, "GET", "/orgs/"+slug+"/members/"+url.PathEscape(memberGRN.String())+"/access", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.MemberAccess](t, rec)
	require.Len(t, got.Entries, 2)
	assert.Equal(t, apigen.AccessFromMembership, got.Entries[0].Source.Kind)
	assert.Equal(t, apigen.Role(org.RoleMember), got.Entries[0].Role)
	assert.Equal(t, apigen.AccessFromGroup, got.Entries[1].Source.Kind)
	assert.Equal(t, "design", got.Entries[1].Source.Name)
	assert.Equal(t, apigen.Role(org.RoleAdmin), got.Entries[1].Role)
	assert.Equal(t, apigen.AccessHeld, got.Entries[1].Standing)

	stranger := grn.New("root", user.ServiceType, "stranger").String()
	rec = f.do(t, "GET", "/orgs/"+slug+"/members/"+url.PathEscape(stranger)+"/access", "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	otherBot := "grn:globex/iam/bot/b"
	rec = f.do(t, "GET", "/orgs/"+slug+"/members/"+url.PathEscape(otherBot)+"/access", "", owner)
	assert.Equal(t, http.StatusNotFound, rec.Code, "another organization's bot")
}

// TestMemberAccess_NamesASuspendedMembersRolesSuspended reads a member's
// access before and after the member is suspended: each entry is held,
// then each is suspended on the wire (ADR-0363, ADR-0366).
func TestMemberAccess_NamesASuspendedMembersRolesSuspended(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	f.permit(
		permission{ownerGRN, org.ActionOrgUpdate}, permission{ownerGRN, org.ActionOrgRead},
		permission{ownerGRN, org.ActionGroupCreate},
		permission{ownerGRN, org.ActionGroupMemberAdd},
		permission{ownerGRN, org.ActionGroupGrant},
		permission{ownerGRN, org.ActionOrgMemberList},
		permission{ownerGRN, org.ActionGroupRead},
	)
	orgGRN := grn.Org(slug)
	require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, memberGRN, org.RoleMember)))
	team := createGroup(t, f, owner, slug, "design")
	rec := f.do(t, "POST", "/orgs/"+slug+"/groups/"+team+"/members", `{"memberGrn":"`+memberGRN.String()+`"}`, owner)
	require.Equal(t, http.StatusNoContent, rec.Code)
	rec = f.do(t, "PUT", "/orgs/"+slug+"/groups/"+team+"/grants", `{"resourceGrn":"`+orgGRN.String()+`","role":"admin"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)
	access := "/orgs/" + slug + "/members/" + url.PathEscape(memberGRN.String()) + "/access"

	rec = f.do(t, "GET", access, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, e := range decodeBody[apigen.MemberAccess](t, rec).Entries {
		assert.Equal(t, apigen.AccessHeld, e.Standing)
	}

	_, err := f.orgs.SuspendMember(testCtx(t), orgGRN, memberGRN, "")
	require.NoError(t, err)
	rec = f.do(t, "GET", access, "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[apigen.MemberAccess](t, rec)
	require.Len(t, got.Entries, 2)
	for _, e := range got.Entries {
		assert.Equal(t, apigen.AccessSuspended, e.Standing)
	}
}

// TestAddGroupMember_AsksGroupGrantWhereTheTeamHoldsAGrant reads each
// refusal against the accepted add of the same member: a member added
// to a team holds its grants, so a writer of the team's membership
// alone, adding anyone or themself, is refused where the team holds a
// grant and is not where it holds none (ADR-0363).
func TestAddGroupMember_AsksGroupGrantWhereTheTeamHoldsAGrant(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	writerGRN := grn.New("root", user.ServiceType, "writer-sub")
	targetGRN := grn.New("root", user.ServiceType, "target-sub")
	f.permit(
		permission{ownerGRN, org.ActionGroupCreate},
		permission{ownerGRN, org.ActionGroupMemberAdd},
		permission{ownerGRN, org.ActionGroupGrant},
		permission{ownerGRN, org.ActionOrgUpdate},
		permission{writerGRN, org.ActionGroupMemberAdd},
	)
	writer := f.sessionCookieFor(t, "writer-sub", "Writer")
	orgGRN := grn.Org(slug)
	for _, m := range []grn.GRN{writerGRN, targetGRN} {
		require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, m, org.RoleMember)))
	}
	plain := createGroup(t, f, owner, slug, "plain")
	granted := createGroup(t, f, owner, slug, "granted")
	rec := f.do(t, "PUT", "/orgs/"+slug+"/groups/"+granted+"/grants", `{"resourceGrn":"`+orgGRN.String()+`","role":"admin"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)

	add := func(team string, member grn.GRN, cookie *http.Cookie) int {
		return f.do(t, "POST", "/orgs/"+slug+"/groups/"+team+"/members", `{"memberGrn":"`+member.String()+`"}`, cookie).Code
	}
	assert.Equal(t, http.StatusNoContent, add(plain, targetGRN, writer), "control: a team with no grant asks the first action alone")
	assert.Equal(t, http.StatusForbidden, add(granted, targetGRN, writer), "a person added to a team that holds a grant")
	assert.Equal(t, http.StatusForbidden, add(granted, writerGRN, writer), "the caller adding themself")
	assert.Equal(t, http.StatusNoContent, add(granted, targetGRN, owner), "an administrator's permissions")
}

// TestMemberAccess_LeavesOutWhatTheCallerMayNotRead reads a member's
// entries as a caller who reads one team and no other: the entry of a
// team the caller may not read, and of a grant on a project the caller
// may not read, is left out, and the entries of what they read stay.
func TestMemberAccess_LeavesOutWhatTheCallerMayNotRead(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	ownerGRN := grn.New("root", user.ServiceType, "owner-sub")
	listerGRN := grn.New("root", user.ServiceType, "lister-sub")
	memberGRN := grn.New("root", user.ServiceType, "member-sub")
	orgGRN := grn.Org(slug)
	seenGRN := ""
	f.answers(func(q policydecision.Question) (bool, error) {
		switch q.Action {
		case org.ActionOrgMemberList:
			return q.Subject == listerGRN, nil
		case org.ActionGroupRead:
			return q.Subject == listerGRN && q.Resource.String() == seenGRN, nil
		case org.ActionGroupCreate, org.ActionGroupMemberAdd, org.ActionGroupGrant,
			org.ActionOrgUpdate, org.ActionOrgRead:
			return q.Subject == ownerGRN, nil
		}
		return false, nil
	})
	for _, m := range []grn.GRN{listerGRN, memberGRN} {
		require.NoError(t, f.orgs.AddMember(testCtx(t), org.NewMembership(orgGRN, m, org.RoleMember)))
	}
	seen := createGroup(t, f, owner, slug, "seen")
	seenGRN = grn.New(slug, org.ServiceTypeGroup, seen).String()
	hidden := createGroup(t, f, owner, slug, "hidden")
	project := grn.New(slug, org.ServiceTypeProject, "secret")
	require.NoError(t, f.orgs.CreateProject(testCtx(t), org.NewProject(project, "Secret", orgGRN)))
	for _, team := range []string{seen, hidden} {
		rec := f.do(t, "POST", "/orgs/"+slug+"/groups/"+team+"/members", `{"memberGrn":"`+memberGRN.String()+`"}`, owner)
		require.Equal(t, http.StatusNoContent, rec.Code)
		rec = f.do(t, "PUT", "/orgs/"+slug+"/groups/"+team+"/grants", `{"resourceGrn":"`+orgGRN.String()+`","role":"member"}`, owner)
		require.Equal(t, http.StatusOK, rec.Code)
	}
	rec := f.do(t, "PUT", "/orgs/"+slug+"/groups/"+seen+"/grants", `{"resourceGrn":"`+project.String()+`","role":"member"}`, owner)
	require.Equal(t, http.StatusOK, rec.Code)

	lister := f.sessionCookieFor(t, "lister-sub", "Lister")
	rec = f.do(t, "GET", "/orgs/"+slug+"/members/"+url.PathEscape(memberGRN.String())+"/access", "", lister)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var via []string
	for _, e := range decodeBody[apigen.MemberAccess](t, rec).Entries {
		via = append(via, e.Source.Name+":"+e.ResourceName)
	}
	assert.Equal(t, []string{slug + ":" + slug, "seen:" + slug}, via,
		"neither the team the caller may not read nor the project it may not read is named")
}
