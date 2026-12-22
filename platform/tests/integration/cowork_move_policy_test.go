//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
