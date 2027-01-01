package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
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

// ADR-0473 decision 4: a place in a team or project asks the evidence
// of each role that comes with it, by grant or by link.
func TestPlaces_APlaceIsGivenByWhoHoldsTheEvidenceOfItsRoles(t *testing.T) {
	m := newMemberFixture(t)
	actions := []string{
		org.ActionGroupCreate, org.ActionGroupMemberAdd, org.ActionGroupGrant,
		org.ActionProjectCreate, org.ActionProjectMemberAdd, org.ActionProjectGrant,
	}
	admin := grn.New("root", user.ServiceType, "admin-sub")
	var perms []permission
	for _, action := range actions {
		owner := grn.New("root", user.ServiceType, "owner-sub")
		perms = append(perms, permission{admin, action}, permission{owner, action})
	}
	m.permitMore(append(perms, permission{m.memberG, org.ActionOrgRead})...)
	byRole := slices.Clone(m.perms)
	m.decisions.ExpectedCalls = nil
	// The member holds every action of the routes by a permit, and the
	// administrator's evidence by a permit as well.
	m.answers(func(q policydecision.Question) (bool, error) {
		return slices.Contains(byRole, permission{q.Subject, q.Action}) ||
			!q.WithoutPermits && q.Subject == m.memberG &&
				(q.Action == org.ActionOrgUpdate || slices.Contains(actions, q.Action)), nil
	})
	of := grn.Org(m.slug)
	team := func(name string) grn.GRN {
		return grn.New(m.slug, org.ServiceTypeGroup, createGroup(t, m.fixture, m.owner, m.slug, name))
	}
	project := func(name, roles string) grn.GRN {
		rec := m.do(t, "POST", "/orgs/"+m.slug+"/projects",
			`{"name":"`+name+`","roles":[`+roles+`]}`, m.admin)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		g, err := grn.Parse(decodeBody[apigen.Project](t, rec).Grn)
		require.NoError(t, err)
		return g
	}
	giveRoles := func(g grn.GRN, roles ...string) {
		_, err := m.orgs.UpdateGroup(testCtx(t), g, org.GroupPatch{Roles: roles})
		require.NoError(t, err)
	}
	grantOn := func(g, on grn.GRN, role org.Role) {
		require.NoError(t, m.orgs.PutGroupGrant(testCtx(t), &org.GroupGrant{Group: g, Resource: on, Role: role}))
	}
	link := func(to grn.GRN, role policyrelay.Role) {
		m.policies.naming = []policyrelay.Named{{Body: policyrelay.Body{
			Kind: policyrelay.KindRoleLink,
			Link: &policyrelay.RoleLink{Role: role, Principal: to, Resource: of},
		}}}
	}

	own := team("own")
	giveRoles(own, "admin")
	granted := team("granted")
	grantOn(granted, of, org.RoleAdmin)
	parent, child := team("parent"), team("child")
	giveRoles(parent, "admin")
	under := parent
	_, err := m.orgs.UpdateGroup(testCtx(t), child, org.GroupPatch{Parent: &under})
	require.NoError(t, err)
	inProject := team("in-project")
	grantOn(inProject, project("held", `"admin"`), org.RoleMember)
	linked, plain := team("linked"), team("plain")
	teams := map[string]grn.GRN{
		"the team's own role": own, "the team's grant": granted, "the role of a team above": child,
		"the role of a project the team holds a grant on": inProject,
	}
	add := func(kind string, place grn.GRN, cookie *http.Cookie) int {
		return m.do(t, "POST", "/orgs/"+m.slug+"/"+kind+"/"+place.Identifier+"/members",
			`{"memberGrn":"`+m.memberG.String()+`"}`, cookie).Code
	}

	for name, place := range teams {
		assert.Equal(t, http.StatusForbidden, add("groups", place, m.member), name)
		assert.Equal(t, http.StatusNoContent, add("groups", place, m.admin), name)
	}
	apollo := project("apollo", `"admin"`)
	assert.Equal(t, http.StatusForbidden, add("projects", apollo, m.member), "the project's role")
	assert.Equal(t, http.StatusNoContent, add("projects", apollo, m.admin))

	link(linked, policyrelay.RoleAdmin)
	assert.Equal(t, http.StatusForbidden, add("groups", linked, m.member), "a role link")
	link(linked, policyrelay.RoleWorker)
	assert.Equal(t, http.StatusForbidden, add("groups", linked, m.member), "a worker's role link")
	// Controls: a link of another's says nothing of this team, and a
	// team with no role is filled by whoever may add to it.
	link(grn.New(m.slug, org.ServiceTypeGroup, "other"), policyrelay.RoleAdmin)
	assert.Equal(t, http.StatusNoContent, add("groups", linked, m.member))
	assert.Equal(t, http.StatusNoContent, add("groups", plain, m.member))
}

// movedMemberships says every change of who is in what moves somebody,
// so that the policy service is asked about it.
type movedMemberships struct{}

func (movedMemberships) Proposed(
	context.Context, policyfeed.Membership, []policyfeed.Entity,
) ([]policyfeed.Entry, error) {
	return []policyfeed.Entry{{}}, nil
}

// Putting somebody in a project asks both what its roles take and what
// the guardrails keep, and either one refuses alone.
func TestPlaces_AProjectPlaceAsksTheEvidenceAndTheGuardrails(t *testing.T) {
	m := newMemberFixture(t)
	m.server.WithMemberships(movedMemberships{})
	admin := grn.New("root", user.ServiceType, "admin-sub")
	m.permitMore(
		permission{admin, org.ActionProjectCreate}, permission{admin, org.ActionProjectGrant},
		permission{admin, org.ActionProjectMemberAdd}, permission{m.memberG, org.ActionProjectMemberAdd},
	)
	rec := m.do(t, "POST", "/orgs/"+m.slug+"/projects", `{"name":"apollo","roles":["admin"]}`, m.admin)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	apollo, err := grn.Parse(decodeBody[apigen.Project](t, rec).Grn)
	require.NoError(t, err)
	add := func(cookie *http.Cookie) int {
		return m.do(t, "POST", "/orgs/"+m.slug+"/projects/"+apollo.Identifier+"/members",
			`{"memberGrn":"`+m.memberG.String()+`"}`, cookie).Code
	}

	assert.Equal(t, http.StatusForbidden, add(m.member), "without the evidence of the project's role")
	m.policies.guardrail = errorx.New(errorx.KindPermissionDenied, "a guardrail")
	assert.Equal(t, http.StatusForbidden, add(m.admin), "out from under a guardrail")
	m.policies.guardrail = nil
	assert.Equal(t, http.StatusNoContent, add(m.admin))
}

// listedSeat is a seat that keeps the rights it is given.
type listedSeat struct {
	seat.Store
	rights []seat.Right
}

func (l listedSeat) Rights(context.Context, grn.GRN, grn.GRN) ([]seat.Right, grn.GRN, error) {
	return l.rights, grn.GRN{}, nil
}

// ADR-0473 decision 4: a seat's right is givable only by who holds the
// evidence of the role it gives, a role of its team among them.
func TestSeatRights_ARightIsGivableByWhoHoldsItsEvidence(t *testing.T) {
	m := newMemberFixture(t)
	owner := grn.New("root", user.ServiceType, "owner-sub")
	m.permitMore(permission{owner, org.ActionGroupCreate}, permission{m.memberG, org.ActionOrgRead},
		permission{m.memberG, org.ActionBotRegister})
	byRole := slices.Clone(m.perms)
	m.decisions.ExpectedCalls = nil
	// The member is permitted everything asked with the permits in.
	m.answers(func(q policydecision.Question) (bool, error) {
		return slices.Contains(byRole, permission{q.Subject, q.Action}) ||
			!q.WithoutPermits && q.Subject == m.memberG, nil
	})
	of := grn.Org(m.slug).String()
	team := func(name string, roles ...string) string {
		g := grn.New(m.slug, org.ServiceTypeGroup, createGroup(t, m.fixture, m.owner, m.slug, name))
		_, err := m.orgs.UpdateGroup(testCtx(t), g, org.GroupPatch{Roles: roles})
		require.NoError(t, err)
		return g.String()
	}
	m.server.WithSeats(listedSeat{rights: []seat.Right{
		{ID: "admin-role", Kind: seat.RightRole, Resource: of, Role: "admin"},
		{ID: "member-role", Kind: seat.RightRole, Resource: of, Role: "member"},
		{ID: "admin-team", Kind: seat.RightTeam, Resource: team("leads", "admin")},
		{ID: "plain-team", Kind: seat.RightTeam, Resource: team("crew")},
	}})

	rec := m.do(t, "GET", "/orgs/"+m.slug+"/seats/reviewer/rights", "", m.member)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	givable := map[string]bool{}
	for _, right := range decodeBody[apigen.BotSeatRightList](t, rec).Rights {
		givable[right.Id] = right.Givable
	}
	assert.Equal(t, map[string]bool{
		"admin-role": false, "member-role": true, "admin-team": false, "plain-team": true,
	}, givable)

	// A permit that names the team, and does not tell what it gives,
	// takes the right to write permits with the place.
	m.policies.naming = []policyrelay.Named{{Body: policyrelay.Body{Kind: policyrelay.KindPermit}}}
	rec = m.do(t, "GET", "/orgs/"+m.slug+"/seats/reviewer/rights", "", m.member)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, right := range decodeBody[apigen.BotSeatRightList](t, rec).Rights {
		assert.Equal(t, right.Id == "member-role", right.Givable, right.Id)
	}
}

// ADR-0473 decision 4: bots follow a skill's text, so writing it or its
// switch asks the evidence of the administrator's role beside the action
// of configuring a bot.
func TestSkills_ATextIsGivenByWhoHoldsTheAdministratorsRole(t *testing.T) {
	m := newMemberFixture(t)
	admin := grn.New("root", user.ServiceType, "admin-sub")
	actions := []string{org.ActionBotConfigure, org.ActionDocumentRead, org.ActionDocumentWrite}
	var perms []permission
	for _, action := range actions {
		perms = append(perms, permission{admin, action}, permission{m.memberG, action})
	}
	m.permitMore(perms...)
	byRole := slices.Clone(m.perms)
	m.decisions.ExpectedCalls = nil
	// The member holds the administrator's evidence by a permit alone.
	m.answers(func(q policydecision.Question) (bool, error) {
		return slices.Contains(byRole, permission{q.Subject, q.Action}) ||
			!q.WithoutPermits && q.Subject == m.memberG && q.Action == org.ActionOrgUpdate, nil
	})
	m.server.WithCowork(struct{ document.NodeStore }{}).WithSkills(&madeSkills{}).WithPublicSkills(neverRead())
	base := "/orgs/" + m.slug + "/skills"
	const id = "3f0c1a52-9d1e-4a7b-8f37-2c1e5b6a9d10"

	// A body each route refuses past its gate, so nothing is written.
	for _, call := range []struct{ method, path, body string }{
		{"POST", base + "/" + id + "/versions", `{"pageVersion":0,"seen":0}`},
		{"PATCH", base + "/" + id, `{}`},
	} {
		refused := m.do(t, call.method, call.path, call.body, m.member)
		assert.Equal(t, http.StatusForbidden, refused.Code, "%s %s", call.method, refused.Body.String())
		past := m.do(t, call.method, call.path, call.body, m.admin)
		assert.Equal(t, http.StatusBadRequest, past.Code, "%s %s", call.method, past.Body.String())
	}
	public := publicSkillCalls[1]
	refused := m.do(t, public.method, "/orgs/"+m.slug+public.path, public.body, m.member)
	assert.Equal(t, http.StatusForbidden, refused.Code, refused.Body.String())
	past := m.do(t, public.method, "/orgs/"+m.slug+public.path, public.body, m.admin)
	assert.NotEqual(t, http.StatusForbidden, past.Code, past.Body.String())
}

// ADR-0473 decision 4: where a permit names the team, the place asks the
// right to write permits of who may not already do what it gives.
func TestPlaces_APermitThatNamesTheTeamAsksWhatItGives(t *testing.T) {
	m := newMemberFixture(t)
	owner, admin := grn.New("root", user.ServiceType, "owner-sub"), grn.New("root", user.ServiceType, "admin-sub")
	actions := []string{org.ActionGroupCreate, org.ActionGroupMemberAdd}
	var perms []permission
	for _, action := range actions {
		perms = append(perms, permission{owner, action}, permission{admin, action}, permission{m.memberG, action})
	}
	perms = append(perms, permission{admin, org.ActionPermitWrite}, permission{admin, org.ActionOrgUpdate},
		permission{m.memberG, org.ActionProjectRead})
	m.permitMore(perms...)
	byRole := slices.Clone(m.perms)
	m.decisions.ExpectedCalls = nil
	// The member holds the right to write permits by a permit alone.
	m.answers(func(q policydecision.Question) (bool, error) {
		return slices.Contains(byRole, permission{q.Subject, q.Action}) ||
			!q.WithoutPermits && q.Subject == m.memberG && q.Action == org.ActionPermitWrite, nil
	})
	team := grn.New(m.slug, org.ServiceTypeGroup, createGroup(t, m.fixture, m.owner, m.slug, "crew"))
	add := func(cookie *http.Cookie) int {
		return m.do(t, "POST", "/orgs/"+m.slug+"/groups/"+team.Identifier+"/members",
			`{"memberGrn":"`+m.memberG.String()+`"}`, cookie).Code
	}
	named := func(gives ...policyrelay.Given) {
		m.policies.naming = []policyrelay.Named{{
			Body: policyrelay.Body{Kind: policyrelay.KindPermit}, Gives: gives,
		}}
	}
	of := grn.Org(m.slug)

	named()
	refusal := m.do(t, "POST", "/orgs/"+m.slug+"/groups/"+team.Identifier+"/members",
		`{"memberGrn":"`+m.memberG.String()+`"}`, m.member)
	assert.Equal(t, "place.permit_named", *decodeBody[apigen.Error](t, refusal).Reason)
	assert.Equal(t, http.StatusForbidden, add(m.member), "a permit that cannot be told")
	assert.Equal(t, http.StatusNoContent, add(m.admin))
	named(policyrelay.Given{Action: org.ActionProjectUpdate, Resource: of})
	assert.Equal(t, http.StatusForbidden, add(m.member), "an action the giver may not take")
	named(policyrelay.Given{Action: "iam:bot.host", Resource: of})
	assert.Equal(t, http.StatusForbidden, add(m.member), "an action no role gives")
	// Control: what the giver may already do asks nothing more.
	named(policyrelay.Given{Action: org.ActionProjectRead, Resource: of})
	team = grn.New(m.slug, org.ServiceTypeGroup, createGroup(t, m.fixture, m.owner, m.slug, "second"))
	assert.Equal(t, http.StatusNoContent, add(m.member))
}

// ADR-0473 decision 4: what a permit gives on everything inside an
// entity is asked by role alone, which reaches all below it, and cannot
// be told to be held where a role does not reach each thing or a
// guardrail may be on who gives. A person with a permit of one thing
// gives no permit of all inside it.
func TestPlaces_WhatIsGivenOnEverythingInsideAsksARole(t *testing.T) {
	m := newMemberFixture(t)
	owner, admin := grn.New("root", user.ServiceType, "owner-sub"), grn.New("root", user.ServiceType, "admin-sub")
	var perms []permission
	for _, action := range []string{org.ActionGroupCreate, org.ActionGroupMemberAdd} {
		perms = append(perms, permission{owner, action}, permission{admin, action}, permission{m.memberG, action})
	}
	for _, action := range []string{org.ActionOrgUpdate, org.ActionOrgRead, org.ActionProjectRead, "iam:document.write"} {
		perms = append(perms, permission{admin, action})
	}
	m.permitMore(perms...)
	byRole := slices.Clone(m.perms)
	byPermit := []permission{
		{m.memberG, org.ActionProjectRead}, {m.memberG, org.ActionOrgUpdate}, {m.memberG, "iam:document.write"},
	}
	m.decisions.ExpectedCalls = nil
	m.answers(func(q policydecision.Question) (bool, error) {
		asked := permission{q.Subject, q.Action}
		return slices.Contains(byRole, asked) || !q.WithoutPermits && slices.Contains(byPermit, asked), nil
	})
	of := grn.Org(m.slug)
	page := grn.New(m.slug, "document", "p1")
	teams := 0
	add := func(cookie *http.Cookie) int {
		teams++
		team := createGroup(t, m.fixture, m.owner, m.slug, fmt.Sprintf("crew%d", teams))
		return m.do(t, "POST", "/orgs/"+m.slug+"/groups/"+team+"/members",
			`{"memberGrn":"`+m.memberG.String()+`"}`, cookie).Code
	}
	named := func(gives ...policyrelay.Given) {
		m.policies.naming = []policyrelay.Named{{
			Body: policyrelay.Body{Kind: policyrelay.KindPermit}, Gives: gives,
		}}
	}
	inside := func(action string, on grn.GRN) policyrelay.Given {
		return policyrelay.Given{Action: action, Resource: on, Within: true}
	}

	named(inside("iam:document.write", page))
	assert.Equal(t, http.StatusForbidden, add(m.member), "one who writes a page, of all under it")
	assert.Equal(t, http.StatusForbidden, add(m.admin), "a page under it may be kept from a role")

	named(inside(org.ActionProjectRead, of))
	assert.Equal(t, http.StatusForbidden, add(m.member), "held on the organization by a permit alone")
	assert.Equal(t, http.StatusNoContent, add(m.admin), "a role reaches all inside")
	m.policies.guarded = true
	assert.Equal(t, http.StatusForbidden, add(m.admin), "a guardrail may be on who gives")
	m.policies.guarded = false

	named(policyrelay.Given{Action: org.ActionProjectRead, Resource: of})
	assert.Equal(t, http.StatusNoContent, add(m.member), "on the entity alone, a permit holds it")

	m.policies.naming[0].ResourceOnly = true
	m.policies.naming[0].Gives = nil
	assert.Equal(t, http.StatusNoContent, add(m.member), "a permit that gives a member nothing")

	// The actions no role gives a person are asked of the
	// administrator's role, as putting a bot in a team needs.
	for _, action := range []string{
		"iam:bot.host", "iam:bot.activate", "iam:bot.pc-host", "iam:bot.secret-use",
		"iam:bot.site-reach", "iam:bot.tool-call", "iam:bot.watch", "iam:message.send",
	} {
		named(inside(action, of))
		assert.Equal(t, http.StatusForbidden, add(m.member), action)
		assert.Equal(t, http.StatusNoContent, add(m.admin), action)
	}

	many := make([]policyrelay.Given, 1001)
	for i := range many {
		many[i] = policyrelay.Given{Action: org.ActionProjectRead, Resource: grn.New(m.slug, "project", strconv.Itoa(i))}
	}
	named(many[1:]...)
	assert.Equal(t, http.StatusNoContent, add(m.admin), "as many as are asked")
	named(many...)
	assert.Equal(t, http.StatusForbidden, add(m.admin), "more than are asked")
	for i := range many {
		many[i] = many[0]
	}
	named(many...)
	assert.Equal(t, http.StatusNoContent, add(m.admin), "one question is asked once")
}

// ADR-0473 decision 4: what a role does not reach on each thing is
// listed. A new action of one of these kinds joins the list, and a new
// kind of action is decided here.
func TestHeldPerThing_HoldsEveryActionDoneInsideAThing(t *testing.T) {
	reached := []string{
		"app", "audit", "bot", "bot-template", "connection", "email-domain", "event", "execution-profile",
		"group", "installation", "instance", "mail", "operator", "org", "permit", "plugin", "policy",
		"presence", "product", "project", "trust-policy", "work",
	}
	perThing := []string{"chat", "document", "email", "task"}
	var want []string
	for _, action := range org.Actions() {
		kind, _, _ := strings.Cut(strings.TrimPrefix(action, "iam:"), ".")
		switch {
		case !strings.HasPrefix(action, "iam:"), org.IsUnasked(action):
		case slices.Contains(perThing, kind) || action == "iam:bot.chat":
			want = append(want, action)
		default:
			assert.Contains(t, reached, kind, "%s: whether a role reaches it on each thing is not decided", action)
		}
	}
	assert.NotEmpty(t, want)
	assert.Subset(t, api.HeldPerThing, want)
}

// ADR-0473 decision 4: what a permit naming a team gives is asked of a
// bot and its owner together, as every question of a delegated token is.
func TestPlaces_ABotAndItsOwnerBothHoldWhatATeamsPermitGives(t *testing.T) {
	m := newMemberFixture(t)
	owner := grn.New("root", user.ServiceType, "owner-sub")
	m.permitMore(permission{owner, org.ActionGroupCreate})
	botHolds := false
	m.decisions.ExpectedCalls = nil
	m.answers(func(q policydecision.Question) (bool, error) {
		gift := q.Action == org.ActionProjectRead || q.Action == org.ActionPermitWrite
		return q.Actor.IsZero() || botHolds || !gift, nil
	})
	team := grn.New(m.slug, org.ServiceTypeGroup, createGroup(t, m.fixture, m.owner, m.slug, "crew"))
	m.policies.naming = []policyrelay.Named{{
		Body:  policyrelay.Body{Kind: policyrelay.KindPermit},
		Gives: []policyrelay.Given{{Action: org.ActionProjectRead, Resource: grn.Org(m.slug)}},
	}}
	bot := &user.User{
		GRN: grn.New(m.slug, "bot", "b1"), OnBehalfOf: owner,
		Scope: []string{org.ActionOrgRead, org.ActionPermitWrite},
	}
	add := func() error {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		return m.server.AuthorizePlace(r, grn.Org(m.slug), bot, team)
	}

	assert.True(t, errorx.IsKind(add(), errorx.KindPermissionDenied), "the bot may not")
	botHolds = true
	assert.NoError(t, add())
}
