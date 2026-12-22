//go:build policyservice

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	status, raw := w.asBot(http.MethodGet, pages+"/"+id, nil, "iam:document.read")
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

// TestDocumentAccess_AChangeThatLeavesNobodyToManageAPageIsRefused holds
// ADR-0373 decision 6: a manager is who the lists of the page and of
// every restricted page above it let manage, and a change that leaves a
// restricted page without one is refused whole, not naming the page.
func TestDocumentAccess_AChangeThatLeavesNobodyToManageAPageIsRefused(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Hidden budget", top)["id"].(string)
	w.list(top, true, given{w.user("bob"), "manage"})
	status, out := w.as("bob", http.MethodPut, nodes+"/"+low+"/sharing",
		map[string]any{"listedOnly": true, "shares": w.shares([]given{{w.user("bob"), "manage"}})})
	require.Equal(t, http.StatusOK, status, out)
	require.Empty(t, w.roleOf("ada", low), "bob alone manages the lower page")

	status, out = w.share(top, map[string]any{"listedOnly": true, "shares": w.shares([]given{
		{w.user("ada"), "manage"}, {w.user("bob"), "edit"},
	})})
	assert.Equal(t, http.StatusBadRequest, status, "bob lowered above manages the lower page no more: %v", out)
	assert.Contains(t, out["detail"], "keeps a person who can manage it")
	assert.False(t, mentions(out, low) || mentions(out, "Hidden budget"), "a page ada cannot read is not named: %v", out)
	assert.Equal(t, "manage", w.givenRole(top, w.user("bob")), "nothing of it is done")
	assert.Equal(t, "manage", w.roleOf("bob", low))

	// Once another manages the lower page too, bob is lowered.
	status, out = w.as("bob", http.MethodPut, nodes+"/"+low+"/sharing", map[string]any{"listedOnly": true, "shares": w.shares([]given{
		{w.user("bob"), "manage"}, {w.user("ada"), "manage"},
	})})
	require.Equal(t, http.StatusOK, status, out)
	w.list(top, true, given{w.user("bob"), "view"})
	w.onlyViews("bob", low, "lowered above")

	// A list of the lower page whose only manager the one above holds
	// lower is refused the same.
	status, out = w.share(low, map[string]any{"listedOnly": true, "shares": w.shares([]given{{w.user("bob"), "manage"}})})
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Contains(t, out["detail"], "keeps a person who can manage it")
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
