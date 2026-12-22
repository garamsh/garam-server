//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
)

// The cases here hold, against the real policy service, what a role on a
// page lets its holder do to the page as a whole: moving it, deleting it,
// bringing it back and putting a page under it.

func (w *accessWorld) move(who, id, under string) (int, map[string]any) {
	w.t.Helper()
	return w.as(who, http.MethodPost, pages+"/"+id+"/move", map[string]any{"parent": under})
}

func (w *accessWorld) trash(who, id string) (int, map[string]any) {
	w.t.Helper()
	return w.as(who, http.MethodDelete, pages+"/"+id, nil)
}

// inTrash says whether ada finds the page in the trash.
func (w *accessWorld) inTrash(id string) bool {
	w.t.Helper()
	status, page := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	require.Equal(w.t, http.StatusOK, status, page)
	return page["trashedAt"] != nil
}

// TestDocumentAccess_APageAloneIsWrittenAndNotMovedNorDeleted holds that
// who has a page alone, by a task given to them, changes what it says,
// comments on it, and changes nothing of where it stands or what is
// under it, and that who has what is under it too does both (ADR-0381
// decision 5).
func TestDocumentAccess_APageAloneIsWrittenAndNotMovedNorDeleted(t *testing.T) {
	for name, listed := range map[string]bool{"open to all to view": false, "shared only to those listed": true} {
		t.Run(name, func(t *testing.T) {
			w := newAccessWorld(t)
			w.defaultRole("view")
			id, home := w.page("Merger", "page")["id"].(string), w.page("Home", "page")["id"].(string)
			child := w.child("Under", id)["id"].(string)
			w.shareWith(home, w.user("bob"), "manage")
			if listed {
				w.listOnly(id)
			}
			status, out := w.assign("ada", id, w.user("bob").String())
			require.Equal(t, http.StatusOK, status, out)
			_, page := w.as("bob", http.MethodGet, pages+"/"+id, nil)
			require.Equal(t, http.StatusOK, w.edit("bob", page), "control: bob writes it")
			status, out = w.as("bob", http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "noted"})
			assert.Equal(t, http.StatusCreated, status, "bob comments on it: %v", out)
			status, out = w.as("bob", http.MethodPost, nodes+"/"+child+"/comments", map[string]any{"body": "noted"})
			assert.NotEqual(t, http.StatusCreated, status, "and on nothing under it: %v", out)
			under := w.roleOf("bob", child)

			alone := func(what string, status int, out map[string]any) {
				t.Helper()
				assert.Equal(t, http.StatusForbidden, status, "%s: %v", what, out)
				assert.Equal(t, "cowork.page_only", reason(out), what)
			}
			status, out = w.move("bob", id, home)
			alone("a move under a page bob manages", status, out)
			status, out = w.as("bob", http.MethodPost, nodes+"/"+id+"/move", map[string]any{"parent": "/Home"})
			alone("a move by the deprecated route", status, out)
			status, out = w.trash("bob", id)
			alone("the trash", status, out)
			status, out = w.as("bob", http.MethodPost, pages, map[string]any{"title": "Mine", "parent": id})
			alone("a page under it", status, out)
			status, out = w.as("bob", http.MethodPost, tasks, map[string]any{"title": "Mine", "parent": id})
			alone("a task under it", status, out)
			assert.False(t, w.inTrash(id) || w.inTrash(child))
			assert.Equal(t, "edit", w.roleOf("bob", id))
			assert.Equal(t, under, w.roleOf("bob", child), "what is under it is as it was")

			status, out = w.trash("ada", id)
			require.Equal(t, http.StatusOK, status, out)
			status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/restore", nil)
			alone("a restore", status, out)
			status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/restore", nil)
			require.Equal(t, http.StatusOK, status, out)

			w.list(id, listed, given{w.user("bob"), "edit"})
			status, out = w.share(id, map[string]any{"listedOnly": listed, "shares": []map[string]any{
				{"recipient": w.user("ada").String(), "role": "manage"},
				{"recipient": w.user("bob").String(), "role": "edit", "pageOnly": false},
				{"recipient": w.user("bob").String(), "role": "edit", "pageOnly": true},
			}})
			require.Equal(t, http.StatusOK, status, out)
			status, out = w.as("bob", http.MethodPost, pages, map[string]any{"title": "Mine", "parent": id})
			require.Equal(t, http.StatusCreated, status, "control: bob has what is under it as well: %v", out)
			assert.Equal(t, "edit", w.roleOf("bob", out["id"].(string)))
			status, out = w.trash("bob", id)
			assert.Equal(t, http.StatusOK, status, "control: %v", out)
			status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/restore", nil)
			assert.Equal(t, http.StatusOK, status, "control: %v", out)
		})
	}
}

// TestDocumentAccess_AMoveGivesWhoMakesItNoMore holds that a page goes
// under one its mover manages only where they manage the page itself: an
// ordinary share to edit it would become one to manage it and what is
// under it (ADR-0373).
func TestDocumentAccess_AMoveGivesWhoMakesItNoMore(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Merger", "page")["id"].(string)
	child := w.child("Under", id)["id"].(string)
	managed, edited := w.page("Managed", "page")["id"].(string), w.page("Edited", "page")["id"].(string)
	w.shareWith(id, w.user("bob"), "edit")
	w.shareWith(managed, w.user("bob"), "manage")
	w.shareWith(edited, w.user("bob"), "edit")

	status, out := w.move("bob", id, managed)
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.move_gains", reason(out))
	for _, page := range []string{id, child} {
		assert.Equal(t, "edit", w.roleOf("bob", page))
	}

	status, out = w.move("bob", id, edited)
	require.Equal(t, http.StatusOK, status, "control: it gives bob nothing there: %v", out)
	assert.Equal(t, "edit", w.roleOf("bob", child))
	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/move", map[string]any{})
	require.Equal(t, http.StatusForbidden, status, "at the top members only view: %v", out)

	// A page shared only to those listed gives what its list does.
	w.list(id, true, given{w.user("bob"), "edit"})
	status, out = w.move("bob", id, managed)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "edit", w.roleOf("bob", id))
	assert.Equal(t, "edit", w.roleOf("bob", child))
	other := w.page("Other", "page")["id"].(string)
	w.shareWith(other, w.user("bob"), "manage")
	status, out = w.move("bob", other, managed)
	assert.Equal(t, http.StatusOK, status, "who manages it moves it: %v", out)
	beside := w.child("Beside", managed)["id"].(string)
	w.shareWith(managed, w.user("bob"), "edit")
	status, out = w.as("bob", http.MethodPost, pages+"/"+beside+"/move", map[string]any{"parent": managed, "after": other})
	assert.Equal(t, http.StatusOK, status, "a place among its siblings gives nothing: %v", out)
}

// TestDocumentAccess_AMoveByAnEditorRaisesNobody holds that who may only
// edit a page moves it nowhere it would give anybody more, on it or on
// what is under it, whether by one move or by several, and that they move
// it wherever it gives nobody more (ADR-0373).
func TestDocumentAccess_AMoveByAnEditorRaisesNobody(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	bob, cy := given{w.user("bob"), "edit"}, w.user("cy")
	shared := func(title string, to ...given) string {
		t.Helper()
		id := w.page(title, "page")["id"].(string)
		w.list(id, false, append(to, bob)...)
		return id
	}
	id := shared("Merger")
	child := w.child("Under", id)["id"].(string)
	raises := func(what, page, under string) {
		t.Helper()
		status, out := w.move("bob", page, under)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", what, out)
		assert.Equal(t, "cowork.move_gains", reason(out), what)
	}
	moves := func(what, page, under string) {
		t.Helper()
		status, out := w.move("bob", page, under)
		require.Equal(t, http.StatusOK, status, "%s: %v", what, out)
	}
	asBefore := func(who string) {
		t.Helper()
		for _, page := range []string{id, child} {
			assert.Equal(t, "view", w.roleOf(who, page))
		}
	}

	managed, edited := shared("Managed by cy", given{cy, "manage"}), shared("Edited by cy", given{cy, "edit"})
	raises("to where cy manages", id, managed)
	raises("to where cy edits", id, edited)
	raises("to a page under one", id, w.child("Deep", managed)["id"].(string))
	raises("the page under it by itself", child, edited)
	status, out := w.as("bob", http.MethodPost, nodes+"/"+id+"/move", map[string]any{"parent": "/Edited by cy"})
	assert.Equal(t, http.StatusForbidden, status, "by the deprecated route: %v", out)
	asBefore("cy")
	raises("to where a team edits", id, shared("Edited by eng", given{w.eng, "edit"}))
	asBefore("dee")
	raises("to where a bot edits", id, shared("Edited by a bot", given{w.bot.GRN, "edit"}))

	between := shared("Between")
	moves("to where the same are given the same", id, between)
	raises("on from there", id, edited)
	raises("with the page it is under", between, edited)
	asBefore("cy")
	moves("to where cy has what every member has", id, shared("Viewed by cy", given{cy, "view"}))
	status, out = w.assign("ada", shared("A task of cy's"), cy.String())
	require.Equal(t, http.StatusOK, status, out)
	moves("to a page cy has alone", id, out["page"].(string))
	asBefore("cy")

	// The page's own shares and those above it count for what it gives.
	w.list(id, false, bob, given{cy, "edit"})
	moves("to where cy has what the page gives", id, edited)
	w.list(id, false)
	other := shared("Edited by cy too", given{cy, "edit"})
	moves("to where cy has what they had above", id, other)
	assert.Equal(t, "edit", w.roleOf("cy", child))
	raises("to where cy has more than that", id, managed)
	beside := w.child("Beside", other)["id"].(string)
	status, out = w.as("bob", http.MethodPost, pages+"/"+beside+"/move", map[string]any{"parent": other, "after": id})
	assert.Equal(t, http.StatusOK, status, "a place among its siblings: %v", out)

	w.list(id, false, given{w.user("bob"), "manage"})
	moves("by who manages it", id, managed)
	assert.Equal(t, "manage", w.roleOf("cy", child))
}

// TestDocumentAccess_AMoveByAnEditorGainsNothingByAPermit holds that a
// page goes under none its mover manages by a permit the organization
// wrote itself, which no share tells of (ADR-0373).
func TestDocumentAccess_AMoveByAnEditorGainsNothingByAPermit(t *testing.T) {
	ctx := context.Background()
	w := newAccessWorld(t)
	w.defaultRole("view")
	id, home := w.page("Merger", "page")["id"].(string), w.page("Home", "page")["id"].(string)
	child, deep := w.child("Under", id)["id"].(string), w.child("Deep", home)["id"].(string)
	w.shareWith(id, w.user("bob"), "edit")

	acme := orgRootGRN("acme").String()
	writer := &policyv1.Subject{Type: "Iam::User", Id: w.user("ada").String()}
	const policy = "grn:acme/iam/policy/bob-manages-home"
	drop := func() error {
		_, err := w.rp.client.DeletePolicy(ctx, &policyv1.DeletePolicyRequest{Writer: writer, Org: acme, Policy: policy})
		return err
	}
	// The service outlives the test.
	_ = drop()
	t.Cleanup(func() { _ = drop() })
	_, err := w.rp.client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
		Writer: writer, Org: acme, Policy: policy, Name: "bob manages home",
		Body: &policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: `permit (principal == Iam::User::"` + w.user("bob").String() +
			`", action in [Iam::Action::"document.read", Iam::Action::"document.comment", Iam::Action::"document.write", Iam::Action::"document.manage"], ` +
			`resource in Iam::Document::"grn:acme/iam/document/` + home + `");`}},
	})
	require.NoError(t, err)
	_, err = w.rp.client.ActivatePolicy(ctx, &policyv1.ActivatePolicyRequest{Writer: writer, Org: acme, Policy: policy})
	require.NoError(t, err)
	require.Equal(t, "manage", w.roleOf("bob", deep), "control: the permit holds")

	for what, under := range map[string]string{"under the page": home, "under one below it": deep} {
		status, out := w.move("bob", id, under)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", what, out)
		assert.Equal(t, "cowork.move_gains", reason(out), what)
	}
	for _, page := range []string{id, child} {
		assert.Equal(t, "edit", w.roleOf("bob", page))
	}

	w.shareWith(id, w.user("bob"), "manage")
	status, out := w.move("bob", id, home)
	assert.Equal(t, http.StatusOK, status, "who manages it moves it: %v", out)
}

// TestDocumentAccess_AMoveByAnEditorTakesNoPageOutOfItsList holds that
// who may only edit a page moves it out of no page shared only to those
// listed, to the top or under a page open to all, where every member
// would come to it.
func TestDocumentAccess_AMoveByAnEditorTakesNoPageOutOfItsList(t *testing.T) {
	w := newAccessWorld(t)
	bob := given{w.user("bob"), "edit"}
	listed, open := w.page("Listed", "page")["id"].(string), w.page("Open", "page")["id"].(string)
	w.list(listed, true, bob)
	within := w.child("Within", listed)["id"].(string)
	id := w.child("Secret", listed)["id"].(string)
	for what, under := range map[string]any{"under an open page": open, "to the top": nil} {
		status, out := w.as("bob", http.MethodPost, pages+"/"+id+"/move", map[string]any{"parent": under})
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", what, out)
	}
	assert.Empty(t, w.roleOf("cy", id))
	status, out := w.move("bob", id, within)
	assert.Equal(t, http.StatusOK, status, "within it nobody comes to it: %v", out)
	free := w.child("Free", open)["id"].(string)
	status, out = w.as("bob", http.MethodPost, pages+"/"+free+"/move", map[string]any{"parent": nil})
	assert.Equal(t, http.StatusOK, status, "an open page goes to the top: %v", out)
}

// TestDocumentAccess_WhoMayEditAPageDeletesNoneUnderItTheyMayNot holds
// ADR-0373 decision 8 of an ordinary share to edit: a page under it that
// is shared to others only, or with its holder alone, is not deleted with
// it, and the refusal names none.
func TestDocumentAccess_WhoMayEditAPageDeletesNoneUnderItTheyMayNot(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Merger", "page")["id"].(string)
	secret := w.child("Secret budget", w.child("Between", id)["id"].(string))["id"].(string)
	w.shareWith(id, w.user("bob"), "edit")
	w.listOnly(secret)
	require.Empty(t, w.roleOf("bob", secret), "bob may not read it")
	refused := func() {
		t.Helper()
		status, out := w.trash("bob", id)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.False(t, mentions(out, "Secret"), "%v", out)
		assert.False(t, w.inTrash(id) || w.inTrash(secret))
	}
	refused()
	status, out := w.assign("ada", secret, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	require.Equal(t, "edit", w.roleOf("bob", secret))
	refused()

	w.list(secret, true, given{w.user("bob"), "edit"})
	status, out = w.share(secret, map[string]any{"listedOnly": true, "shares": []map[string]any{
		{"recipient": w.user("ada").String(), "role": "manage"}, {"recipient": w.user("bob").String(), "role": "edit", "pageOnly": false},
	}})
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.trash("bob", id)
	assert.Equal(t, http.StatusOK, status, "control: bob may delete all of it: %v", out)
}
