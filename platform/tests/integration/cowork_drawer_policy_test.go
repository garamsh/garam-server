//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// drawer makes a drawer as ada and answers its ID.
func (w *accessWorld) drawer(title string) string {
	w.t.Helper()
	status, out := w.as("ada", http.MethodPost, pages, map[string]any{"title": title, "drawer": true})
	require.Equal(w.t, http.StatusCreated, status, out)
	return out["id"].(string)
}

// TestDocumentAccess_AMoveIntoADrawerIsAMoveUnderAPage holds that a
// drawer changes nothing of who may do what: a member with edit moves a
// top page into one nothing is shared on and each role stays, and into
// one somebody holds more on the move is refused as any other is.
func TestDocumentAccess_AMoveIntoADrawerIsAMoveUnderAPage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	id := w.page("Merger", "page")["id"].(string)
	plain, shared := w.drawer("Contracts"), w.drawer("Board")
	w.shareWith(shared, w.user("cy"), "manage")

	status, out := w.move("bob", id, shared)
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.move_gains", reason(out))

	before := map[string]string{"bob": w.roleOf("bob", id), "cy": w.roleOf("cy", id), "dee": w.roleOf("dee", id)}
	status, out = w.move("bob", id, plain)
	require.Equal(t, http.StatusOK, status, out)
	for who, role := range before {
		assert.Equal(t, role, w.roleOf(who, id), who)
	}
}

// TestDocumentAccess_ANarrowedDrawerIsInNothingAnotherReads holds that a
// drawer shared to those listed alone is in no tree, list, search or
// backlinks of one not listed, and that its address reaches nothing.
func TestDocumentAccess_ANarrowedDrawerIsInNothingAnotherReads(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	linked := w.page("Linked", "page")["id"].(string)
	id := w.drawer("Salaries")
	inside := w.child("Payroll", id)["id"].(string)
	status, page := w.as("ada", http.MethodGet, pages+"/"+inside, nil)
	require.Equal(t, http.StatusOK, status, page)
	status, page = w.as("ada", http.MethodPatch, pages+"/"+inside,
		map[string]any{"version": versionOf(page), "body": "[Linked](node:" + linked + ")"})
	require.Equal(t, http.StatusOK, status, page)

	reads := []string{
		"/v1/orgs/acme/cowork/page-tree",
		pages,
		"/v1/orgs/acme/cowork/page-search?q=Payroll",
		"/v1/orgs/acme/cowork/page-search?q=Salaries",
		pages + "/" + linked + "/backlinks",
	}
	seen := func(who string) (found []string) {
		for _, path := range reads {
			status, out := w.as(who, http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, status, "%s: %v", path, out)
			if mentions(out, id) || mentions(out, inside) {
				found = append(found, path)
			}
		}
		return found
	}
	require.Equal(t, reads, seen("bob"), "the control: bob reads it while it is open")

	w.listOnly(id)
	assert.Empty(t, seen("bob"))
	for _, page := range []string{id, inside} {
		status, out := w.as("bob", http.MethodGet, pages+"/"+page, nil)
		assert.Equal(t, http.StatusNotFound, status, out)
	}
}
