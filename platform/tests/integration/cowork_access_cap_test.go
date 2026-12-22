//go:build policyservice

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// The cases here hold ADR-0373 decision 2 against the real policy
// service: what a person, a team or a bot may hold on a page is at most
// what the list of each page above it, itself among them, that is shared
// only to those listed gives them, wherever the share comes from.

// given is a recipient and the role a list gives them.
type given struct {
	to   grn.GRN
	role string
}

// list sets who a page is shared with as ada, who manages it.
func (w *accessWorld) list(id string, only bool, to ...given) {
	w.t.Helper()
	status, out := w.share(id, map[string]any{"shares": w.shares(append(to, given{w.user("ada"), "manage"})), "listedOnly": only})
	require.Equal(w.t, http.StatusOK, status, out)
}

func (w *accessWorld) shares(to []given) []map[string]any {
	shares := make([]map[string]any, len(to))
	for i, g := range to {
		shares[i] = map[string]any{"recipient": g.to.String(), "role": g.role}
	}
	return shares
}

// roleOf is the role a page answers who, "" where it is not there for
// them.
func (w *accessWorld) roleOf(who, id string) string {
	w.t.Helper()
	status, page := w.as(who, http.MethodGet, pages+"/"+id, nil)
	if status == http.StatusNotFound {
		return ""
	}
	require.Equal(w.t, http.StatusOK, status, page)
	role, _ := page["access"].(map[string]any)["role"].(string)
	return role
}

// roleOfBot is the role a page answers the bot acting for ada.
func (w *accessWorld) roleOfBot(id string) string {
	w.t.Helper()
	return w.roleOfBotAsking(id, "iam:document.read", "iam:document.comment", "iam:document.write", "iam:document.manage")
}

// roleOfBotAsking is roleOfBot with a token of the scope given.
func (w *accessWorld) roleOfBotAsking(id string, scope ...string) string {
	w.t.Helper()
	status, raw := w.asBot(http.MethodGet, pages+"/"+id, nil, scope...)
	if status == http.StatusNotFound {
		return ""
	}
	require.Equal(w.t, http.StatusOK, status, raw)
	var page struct {
		Access struct {
			Role string `json:"role"`
		} `json:"access"`
	}
	require.NoError(w.t, json.Unmarshal([]byte(raw), &page))
	return page.Access.Role
}

// onlyViews shows that who reads the page and does no more to it, the
// ways a manager opens it to others among them.
func (w *accessWorld) onlyViews(who, id, why string) {
	w.t.Helper()
	assert.Equal(w.t, "view", w.roleOf(who, id), why)
	_, page := w.as(who, http.MethodGet, pages+"/"+id, nil)
	assert.Equal(w.t, http.StatusForbidden, w.edit(who, page), "%s: edits", why)
	assert.Equal(w.t, http.StatusForbidden, w.comment(who, id), "%s: comments", why)
	for name, call := range map[string]struct {
		method, path string
		body         any
	}{
		"shares it":            {http.MethodPut, nodes + "/" + id + "/sharing", map[string]any{"shares": []any{}, "listedOnly": false}},
		"makes a public link":  {http.MethodPut, nodes + "/" + id + "/publication", nil},
		"moves it to the top":  {http.MethodPost, pages + "/" + id + "/move", map[string]any{}},
		"puts it in the trash": {http.MethodDelete, pages + "/" + id, nil},
	} {
		status, out := w.as(who, call.method, call.path, call.body)
		assert.Equal(w.t, http.StatusForbidden, status, "%s: %s: %v", why, name, out)
	}
}

// givenRole is the role the sharing of a page says a recipient was given.
func (w *accessWorld) givenRole(id string, to grn.GRN) string {
	w.t.Helper()
	status, out := w.as("ada", http.MethodGet, nodes+"/"+id+"/sharing", nil)
	require.Equal(w.t, http.StatusOK, status, out)
	for _, s := range out["shares"].([]any) {
		if share := s.(map[string]any); share["recipient"] == to.String() {
			return share["role"].(string)
		}
	}
	return ""
}

func TestDocumentAccess_AShareFromAboveDoesNotPassTheListOfAPageUnderIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	bob, dee := given{w.user("bob"), "view"}, given{w.eng, "view"}
	for name, restrictedFirst := range map[string]bool{"restricted first": true, "shared first": false} {
		plan := w.page("Plan", "page")["id"].(string)
		secret := w.child("Secret", plan)["id"].(string)
		note := w.child("Note", secret)["id"].(string)
		above := func() { w.list(plan, false, given{w.user("bob"), "manage"}, given{w.eng, "manage"}) }
		if !restrictedFirst {
			above()
		}
		w.list(secret, true, bob, dee)
		if restrictedFirst {
			above()
		}
		for _, who := range []string{"bob", "dee"} {
			assert.Equal(t, "manage", w.roleOf(who, plan), "%s: the control: %s manages the page above", name, who)
			w.onlyViews(who, secret, name+": "+who+" on the restricted page")
			w.onlyViews(who, note, name+": "+who+" on a page under it")
		}
		assert.Empty(t, w.roleOf("cy", secret), "%s: who is not listed does not read it", name)
	}
}

func TestDocumentAccess_AShareOfALowerPageDoesNotPassTheListAboveIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	for name, restrictedFirst := range map[string]bool{"restricted first": true, "shared first": false} {
		top := w.page("Top", "page")["id"].(string)
		low := w.child("Low", top)["id"].(string)
		below := func() { w.list(low, false, given{w.user("bob"), "manage"}, given{w.eng, "manage"}) }
		if !restrictedFirst {
			below()
			require.Equal(t, "manage", w.roleOf("bob", low), "the control: the share manages before the restriction")
		}
		w.list(top, true, given{w.user("bob"), "view"}, given{w.eng, "view"})
		if restrictedFirst {
			below()
		}
		for _, who := range []string{"bob", "dee"} {
			w.onlyViews(who, low, name+": "+who+" by a share of the lower page")
			w.onlyViews(who, top, name+": "+who+" on the restricted page")
		}
		assert.Equal(t, "manage", w.givenRole(low, w.user("bob")), "%s: the sharing says the role as it was given", name)

		// The higher list above lets out what the share always gave.
		w.list(top, true, given{w.user("bob"), "edit"}, given{w.eng, "view"})
		assert.Equal(t, "edit", w.roleOf("bob", low), "%s: raised above, the share gives up to it", name)
	}
}

func TestDocumentAccess_APageMovedUnderARestrictedOneIsHeldToItsList(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	secret := w.page("Secret", "page")["id"].(string)
	w.list(secret, true, given{w.user("bob"), "view"}, given{w.eng, "comment"})
	loose := w.page("Loose", "page")["id"].(string)
	leaf := w.child("Leaf", loose)["id"].(string)
	w.list(loose, false, given{w.user("bob"), "manage"}, given{w.user("cy"), "manage"})
	w.list(leaf, false, given{w.eng, "manage"})
	require.Equal(t, "manage", w.roleOf("bob", leaf), "the control")

	status, out := w.as("ada", http.MethodPost, pages+"/"+loose+"/move", map[string]any{"parent": secret})
	require.Equal(t, http.StatusOK, status, out)
	w.onlyViews("bob", loose, "the page moved")
	w.onlyViews("bob", leaf, "a page under it")
	assert.Equal(t, "comment", w.roleOf("dee", leaf))
	assert.Empty(t, w.roleOf("cy", loose), "a share of who is not listed opens nothing")

	status, out = w.as("ada", http.MethodPost, pages+"/"+loose+"/move", map[string]any{})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "manage", w.roleOf("bob", leaf), "and moved out, its shares hold again")
}

func TestDocumentAccess_WhereRestrictedPagesNestTheLowestListHolds(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	bob := func(role string) given { return given{w.user("bob"), role} }
	one := w.page("One", "page")["id"].(string)
	two := w.child("Two", one)["id"].(string)
	three := w.child("Three", two)["id"].(string)
	leaf := w.child("Leaf", three)["id"].(string)
	w.list(leaf, false, bob("manage"))
	w.list(one, true, bob("edit"))
	w.list(two, true, bob("manage"))
	w.list(three, true, bob("comment"))
	held := func() []string {
		return []string{w.roleOf("bob", one), w.roleOf("bob", two), w.roleOf("bob", three), w.roleOf("bob", leaf)}
	}
	assert.Equal(t, []string{"edit", "edit", "comment", "comment"}, held())
	w.list(three, true, bob("manage"))
	assert.Equal(t, []string{"edit", "edit", "edit", "edit"}, held(), "the lowest is now the top one")
	w.list(one, true, bob("view"))
	assert.Equal(t, []string{"view", "view", "view", "view"}, held(), "lowered at the top later, it holds below")
	w.onlyViews("bob", leaf, "a page three restrictions down")
	w.list(two, true)
	assert.Equal(t, []string{"view", "", "", ""}, held(), "off one of the lists, what is under it is not there")
}

func TestDocumentAccess_AListByNameAndByTeamGivesTheHigherRole(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Low", top)["id"].(string)
	w.list(top, true, given{w.user("dee"), "view"}, given{w.eng, "edit"})
	w.list(low, false, given{w.user("dee"), "manage"})
	assert.Equal(t, "edit", w.roleOf("dee", top), "the team's is the higher")
	assert.Equal(t, "edit", w.roleOf("dee", low))
	w.list(top, true, given{w.user("dee"), "comment"}, given{w.eng, "view"})
	assert.Equal(t, "comment", w.roleOf("dee", low), "the one by name is")
	w.list(low, true, given{w.eng, "manage"})
	assert.Equal(t, "comment", w.roleOf("dee", low), "a role by team below is held to the higher of the two above")
}

func TestDocumentAccess_ABotIsHeldToTheListsAsAPersonIs(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Low", top)
	lowID := low["id"].(string)
	w.list(lowID, false, given{w.bot.GRN, "edit"})
	require.Equal(t, "edit", w.roleOfBot(lowID), "the control")
	w.list(top, true, given{w.bot.GRN, "view"})
	assert.Equal(t, "view", w.roleOfBot(lowID), "acting for a manager, the bot holds what the list gives it")
	status, out := w.asBot(http.MethodPatch, pages+"/"+lowID, map[string]any{"version": versionOf(low), "title": "By the bot"},
		"iam:document.write")
	assert.Equal(t, http.StatusForbidden, status, out)

	// The other way: the bot is listed above its owner.
	w.list(top, true, given{w.bot.GRN, "edit"}, given{w.user("oli"), "manage"})
	require.Equal(t, "edit", w.roleOfBot(lowID), "the control")
	status, sharing := w.as("oli", http.MethodPut, nodes+"/"+top+"/sharing", map[string]any{"listedOnly": true, "shares": w.shares([]given{
		{w.user("oli"), "manage"}, {w.user("ada"), "view"}, {w.bot.GRN, "edit"},
	})})
	require.Equal(t, http.StatusOK, status, sharing)
	assert.Equal(t, "view", w.roleOfBot(lowID), "nor does it hold more than its owner")
}

// TestDocumentAccess_AListThatLeavesItsOwnPageWithNobodyToManageItIsRefused
// holds ADR-0373 decision 6 for the page that is changed: who manages it
// is who its list and those of the restricted pages above it let manage.
func TestDocumentAccess_AListThatLeavesItsOwnPageWithNobodyToManageItIsRefused(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Low", top)["id"].(string)
	w.list(top, true, given{w.user("bob"), "view"})
	w.list(low, true, given{w.user("bob"), "manage"})
	for name, id := range map[string]string{"the list gives nobody manage": top, "the one above holds who it gives lower": low} {
		role := map[string]string{top: "edit", low: "manage"}[id]
		status, out := w.share(id, map[string]any{"listedOnly": true, "shares": w.shares([]given{{w.user("bob"), role}})})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
		assert.Contains(t, out["detail"], "keeps a person who can manage it", name)
		assert.Equal(t, "manage", w.roleOf("ada", id), "%s: nothing of it is done", name)
	}
}

// ownPage is a page of bob's alone under top, which ada and bob manage:
// ada, who manages the page above it, does not see it.
func (w *accessWorld) ownPage(top string) string {
	w.t.Helper()
	status, out := w.as("bob", http.MethodPost, pages, map[string]any{"title": "Hidden budget", "parent": top})
	require.Equal(w.t, http.StatusCreated, status, out)
	id := out["id"].(string)
	status, out = w.as("bob", http.MethodPut, nodes+"/"+id+"/sharing",
		map[string]any{"listedOnly": true, "shares": w.shares([]given{{w.user("bob"), "manage"}})})
	require.Equal(w.t, http.StatusOK, status, out)
	require.Empty(w.t, w.roleOf("ada", id), "bob alone reads it")
	return id
}

// TestDocumentAccess_TakingAccessAwayIsNotStoppedByAPageUnderIt holds
// that a list above a page its only manager holds alone is lowered, left
// without them and put up anew as if the page were not there: the page
// goes to nobody, is manager-less meanwhile, and is theirs again once the
// list above lets it.
func TestDocumentAccess_TakingAccessAwayIsNotStoppedByAPageUnderIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	bob := func(role string) given { return given{w.user("bob"), role} }
	for name, restrictedFirst := range map[string]bool{"a restricted page": true, "a page restricted only then": false} {
		top := w.page("Top", "page")["id"].(string)
		w.list(top, restrictedFirst, bob("manage"))
		low := w.ownPage(top)

		// list fails the case where the list is refused.
		w.list(top, true, bob("view"))
		assert.Equal(t, "view", w.roleOf("bob", low), "%s: bob is lowered under it too", name)
		assert.Empty(t, w.roleOf("ada", low), "%s: and ada is given nothing", name)
		w.list(top, true)
		assert.Empty(t, w.roleOf("bob", low), "%s: off the list above, bob does not read it", name)
		for _, who := range []string{"ada", "oli", "cy"} {
			assert.Empty(t, w.roleOf(who, low), "%s: alone on the list above, %s does not read bob's page", name, who)
		}
		status, tree := w.as("ada", http.MethodGet, pages+"?parent="+top, nil)
		require.Equal(t, http.StatusOK, status)
		assert.False(t, mentions(tree, low), "%s: nor is it listed to ada", name)

		w.list(top, true, bob("manage"))
		assert.Equal(t, "manage", w.roleOf("bob", low), "%s: raised again, it is bob's again", name)
		w.list(top, true)
		w.list(top, false)
		assert.Equal(t, "manage", w.roleOf("bob", low), "%s: and so with the restriction above lifted", name)
	}
}

// TestDocumentAccess_TakingSomebodyOutOfATeamIsNotStoppedByAPage holds the
// same for a team: its last member goes, the page it alone manages has no
// manager and goes to nobody, and whoever joins the team manages it.
func TestDocumentAccess_TakingSomebodyOutOfATeamIsNotStoppedByAPage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	w.list(top, true, given{w.eng, "manage"})
	status, out := w.as("dee", http.MethodPost, pages, map[string]any{"title": "Hidden", "parent": top})
	require.Equal(t, http.StatusCreated, status, out)
	low := out["id"].(string)
	// Who restricts a page is put on its list; the second change takes dee
	// off it again.
	for range 2 {
		status, out = w.as("dee", http.MethodPut, nodes+"/"+low+"/sharing",
			map[string]any{"listedOnly": true, "shares": w.shares([]given{{w.eng, "manage"}})})
		require.Equal(t, http.StatusOK, status, out)
	}

	ctx, orgs := t.Context(), orgpg.New(w.pool)
	settled := func() {
		require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 20*time.Millisecond)
	}
	require.NoError(t, orgs.RemoveGroupMember(ctx, w.eng, w.user("dee")))
	settled()
	for _, who := range []string{"ada", "oli", "dee"} {
		assert.Empty(t, w.roleOf(who, low), who)
	}
	status, out = w.as("ada", http.MethodDelete, "/v1/orgs/acme/groups/eng", nil)
	assert.Equal(t, http.StatusBadRequest, status, "the team's line is all the list has, so the team stays: %v", out)
	require.NoError(t, orgs.AddGroupMember(ctx, w.eng, w.user("cy")))
	settled()
	assert.Equal(t, "manage", w.roleOf("cy", low))
}

// TestDocumentAccess_WhoIsInATeamOnTheListAboveIsOnIt holds that a page
// under a restricted one is shared with, and restricted by, somebody its
// list names only through a team, held to the team's role, and that
// nobody else is: neither one outside the team nor a bot in it whose owner
// is not.
func TestDocumentAccess_WhoIsInATeamOnTheListAboveIsOnIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	ctx, orgs := t.Context(), orgpg.New(w.pool)
	top := w.page("Top", "page")["id"].(string)
	w.list(top, true, given{w.eng, "edit"})
	low := w.child("Low", top)["id"].(string)

	w.list(low, false, given{w.user("dee"), "manage"})
	assert.Equal(t, "edit", w.roleOf("dee", low), "the list above holds them to the team's role")
	require.NoError(t, orgs.AddGroupMember(ctx, w.eng, w.bot.GRN))
	for name, who := range map[string]grn.GRN{"outside the team": w.user("bob"), "a bot whose owner is outside it": w.bot.GRN} {
		status, out := w.share(low, map[string]any{"shares": w.shares([]given{{who, "view"}})})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
		assert.Contains(t, out["detail"], "only to those on that list", name)
	}
	require.NoError(t, orgs.AddGroupMember(ctx, w.eng, w.user("ada")))
	w.list(low, false, given{w.user("dee"), "manage"}, given{w.bot.GRN, "view"})

	// Restricting a page puts who does it on its list.
	w.list(top, true, given{w.eng, "manage"})
	status, out := w.as("dee", http.MethodPut, nodes+"/"+low+"/sharing", map[string]any{"listedOnly": true, "shares": []map[string]any{}})
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(map[string]any{"shares": out["shares"]}, w.user("dee").String()), "%v", out["shares"])
	assert.Equal(t, "manage", w.roleOf("dee", low))

	require.NoError(t, orgs.RemoveGroupMember(ctx, w.eng, w.user("dee")))
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 20*time.Millisecond)
	assert.Empty(t, w.roleOf("dee", low), "out of the team, the list above refuses them")
	sharing, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Sharing(ctx, orgRootGRN("acme"), low)
	require.NoError(t, err)
	assert.Len(t, sharing.Shares, 1, "and their share stays")
}

// TestDocumentAccess_AMoveThatLeavesAPageWithNobodyToManageItIsRefused
// holds that a page is not moved where a page under it, in the trash
// among them, has no manager, and that the refusal does not name it.
func TestDocumentAccess_AMoveThatLeavesAPageWithNobodyToManageItIsRefused(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	for name, trashed := range map[string]bool{"standing": false, "in the trash": true} {
		secret := w.page("Secret", "page")["id"].(string)
		w.list(secret, true)
		top := w.page("Top", "page")["id"].(string)
		w.list(top, false, given{w.user("bob"), "manage"})
		low := w.ownPage(top)
		if trashed {
			status, out := w.as("bob", http.MethodDelete, pages+"/"+low, nil)
			require.Equal(t, http.StatusOK, status, out)
		}
		status, out := w.as("ada", http.MethodPost, pages+"/"+top+"/move", map[string]any{"parent": secret})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
		assert.Contains(t, out["detail"], "keeps a person who can manage it", name)
		assert.False(t, mentions(out, low) || mentions(out, "Hidden budget"), "%s: %v", name, out)
	}
}

// TestDocumentAccess_WhatIsSharedAnswersTheRoleHeldAndNotTheOneGiven
// holds that the list of what is shared with a person says what they may
// do.
func TestDocumentAccess_WhatIsSharedAnswersTheRoleHeldAndNotTheOneGiven(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Low", top)["id"].(string)
	w.list(low, false, given{w.user("bob"), "manage"})
	share := w.shareOf("bob", "Low")
	require.NotEmpty(t, share)
	roles := func() (list, one string) {
		status, out := w.as("bob", http.MethodGet, "/v1/me/cowork/shared", nil)
		require.Equal(t, http.StatusOK, status, out)
		for _, p := range out["pages"].([]any) {
			if m := p.(map[string]any); m["share"] == share {
				list, _ = m["role"].(string)
			}
		}
		status, out = w.as("bob", http.MethodGet, "/v1/me/cowork/shared/"+share, nil)
		require.Equal(t, http.StatusOK, status, out)
		one, _ = out["role"].(string)
		return list, one
	}
	list, one := roles()
	assert.Equal(t, []string{"manage", "manage"}, []string{list, one}, "the control")
	w.list(top, true, given{w.user("bob"), "view"})
	list, one = roles()
	assert.Equal(t, []string{"view", "view"}, []string{list, one})
}

// TestDocumentAccess_ADelegatedTokensRoleIsHeldToItsScope holds that the
// role a page answers a bot is one it may act by: an action the token was
// not asked for is none of it.
func TestDocumentAccess_ADelegatedTokensRoleIsHeldToItsScope(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	w.list(id, false, given{w.bot.GRN, "edit"})
	const read, comment, write, manage = "iam:document.read", "iam:document.comment", "iam:document.write", "iam:document.manage"
	assert.Equal(t, "view", w.roleOfBotAsking(id, read))
	assert.Equal(t, "comment", w.roleOfBotAsking(id, read, comment))
	assert.Equal(t, "edit", w.roleOfBotAsking(id, read, comment, write))
	assert.Equal(t, "edit", w.roleOfBotAsking(id, read, comment, write, manage), "a scope gives no more than the page does")
	assert.Equal(t, "edit", w.roleOfBotAsking(id, read, write), "a token that writes edits, though it may not comment")

	status, raw := w.asBot(http.MethodPatch, pages+"/"+id, map[string]any{"version": versionOf(page), "title": "By the bot"}, write)
	require.Equal(t, http.StatusOK, status, raw)
	assert.Contains(t, raw, `"role":"edit"`, "what a write answers says the page may be written")
}
