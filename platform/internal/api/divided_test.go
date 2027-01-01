package api_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
)

// Writing the roles a team or a project holds asks the grant beside the
// action the route already asked, naming that action for a policy
// stored before the two were apart (ADR-0473 decision 18). The same
// write without roles asks the action alone.
func TestRoles_AskTheGrantBesideTheAction(t *testing.T) {
	cases := []struct {
		name          string
		kind          string
		patch         bool
		grant, before string
	}{
		{"a team's making", "groups", false, org.ActionGroupGrant, org.ActionGroupCreate},
		{"a team's change", "groups", true, org.ActionGroupGrant, org.ActionGroupUpdate},
		{"a project's making", "projects", false, org.ActionProjectGrant, org.ActionProjectCreate},
		{"a project's change", "projects", true, org.ActionProjectGrant, org.ActionProjectUpdate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			owner := f.sessionCookieFor(t, "owner-sub", "Owner")
			slug := createOrg(t, f, owner, "acme")
			var granted bool
			var asked []string
			f.answers(func(q policydecision.Question) (bool, error) {
				if q.Action != c.grant {
					return true, nil
				}
				asked = append(asked, q.AskedBefore)
				return granted, nil
			})
			method, path := "POST", "/orgs/"+slug+"/"+c.kind
			with, without := `{"name":"with","roles":["admin"]}`, `{"name":"without"}`
			if c.patch {
				id := createGroup
				if c.kind == "projects" {
					id = createProject
				}
				method, path = "PATCH", path+"/"+id(t, f, owner, slug, "held")
				with, without = `{"roles":["admin"]}`, `{"name":"renamed"}`
			}

			rec := f.do(t, method, path, without, owner)
			require.Less(t, rec.Code, 300, rec.Body.String())
			assert.Empty(t, asked, "no roles, no grant")
			rec = f.do(t, method, path, with, owner)
			assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			granted = true
			rec = f.do(t, method, path, with, owner)
			assert.Less(t, rec.Code, 300, rec.Body.String())
			assert.Equal(t, []string{c.before, c.before}, asked)
		})
	}
}

// Each member route asks its own part of what inviting was.
func TestMemberRoutes_EachAsksItsOwnPart(t *testing.T) {
	parts := org.Parts(org.ActionOrgInvite)
	routes := []struct {
		method, path, body, part string
	}{
		{"GET", "/invitations", "", org.ActionOrgInvitationManage},
		{"PATCH", "/members/{m}", `{"role":"member"}`, org.ActionOrgMemberRole},
		{"PUT", "/members/{m}/suspension", "", org.ActionOrgMemberSuspend},
		{"DELETE", "/members/{m}", "", org.ActionOrgMemberRemove},
	}
	for _, route := range routes {
		for _, part := range parts {
			t.Run(route.method+" "+route.path+" with "+part, func(t *testing.T) {
				m := newMemberFixture(t)
				m.decisions.ExpectedCalls = nil
				m.permit(permission{m.adminG, part}, permission{m.adminG, org.ActionOrgRead})
				path := "/orgs/" + m.slug + route.path
				path = replaceMember(path, m.memberG)
				code := m.do(t, route.method, path, route.body, m.admin).Code
				if part == route.part {
					assert.Less(t, code, 300)
				} else {
					assert.Equal(t, http.StatusForbidden, code)
				}
			})
		}
	}
}

func replaceMember(path string, member grn.GRN) string {
	return strings.Replace(path, "{m}", url.PathEscape(member.String()), 1)
}

// A check, its explanation and the list of holders of a divided name
// answer yes where every part is allowed, and each part that alone is
// denied turns the answer (ADR-0473 decision 18).
func TestDividedName_IsAllowedWhereEveryPartIs(t *testing.T) {
	f := newFixture(t)
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	me := grn.New("root", user.ServiceType, "owner-sub")
	var denied string
	f.answers(func(q policydecision.Question) (bool, error) {
		return q.Action != denied, nil
	})
	check := func(t *testing.T, action string) (apigen.PermissionDecision, apigen.PermissionDecision, bool) {
		t.Helper()
		rec := f.do(t, "POST", "/orgs/"+slug+"/permission-checks",
			checksBody(t, apigen.PermissionCheck{Action: action}), owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		checked := decodeBody[apigen.PermissionCheckAnswer](t, rec).Results[0].Decision
		query := "?action=" + url.QueryEscape(action)
		rec = f.do(t, "GET", "/orgs/"+slug+"/permission-explanation"+query, "", owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		explained := decodeBody[apigen.PermissionExplanation](t, rec).Decision
		rec = f.do(t, "GET", "/orgs/"+slug+"/permission-holders"+query, "", owner)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		holds := slices.ContainsFunc(decodeBody[apigen.PermissionHolders](t, rec).Holders,
			func(h apigen.PermissionHolder) bool { return h.Grn == me.String() })
		return checked, explained, holds
	}
	for _, old := range []string{org.ActionOrgUpdate, org.ActionOrgInvite, org.ActionPolicyAttach} {
		for _, part := range append([]string{""}, org.Parts(old)...) {
			t.Run(old+" without "+part, func(t *testing.T) {
				denied = part
				checked, explained, holds := check(t, old)
				want := apigen.DecisionAllow
				if part != "" {
					want = apigen.DecisionDeny
				}
				assert.Equal(t, want, checked)
				assert.Equal(t, want, explained)
				assert.Equal(t, part == "", holds)
			})
		}
	}
}

// Turning a service off is a setting of the organization, and what a
// connection acts as is the concern of who manages connections: each
// asks its part and never the name that was divided (ADR-0473 decision
// 18).
func TestServicesAndConnections_AskTheirPart(t *testing.T) {
	f := newFixture(t)
	f.server.WithConnections(connection.NewService(newMemConnections(), connection.Config{}))
	owner := f.sessionCookieFor(t, "owner-sub", "Owner")
	slug := createOrg(t, f, owner, "acme")
	var asked []string
	f.answers(func(q policydecision.Question) (bool, error) {
		asked = append(asked, q.Action)
		return q.Action == org.ActionOrgRead, nil
	})

	rec := f.do(t, "PUT", "/orgs/"+slug+"/services", `{"cowork":false}`, owner)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	assert.Contains(t, asked, org.ActionOrgEdit)
	assert.NotContains(t, asked, org.ActionOrgUpdate)

	asked = nil
	rec = f.do(t, "GET", "/orgs/"+slug+"/connections", "", owner)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, asked, org.ActionConnectionManage)
	assert.NotContains(t, asked, org.ActionOrgUpdate)
}
