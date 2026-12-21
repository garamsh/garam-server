//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cases here hold the review of ADR-0373 against the real policy
// service: each is a route that answered where the page's policy says
// it must not, asked until it refuses.

// listOnly restricts the page to ada, who manages it, and the given
// recipients with view.
func (w *accessWorld) listOnly(id string, viewers ...string) {
	w.t.Helper()
	shares := []map[string]any{{"recipient": w.user("ada").String(), "role": "manage"}}
	for _, v := range viewers {
		shares = append(shares, map[string]any{"recipient": w.user(v).String(), "role": "view"})
	}
	status, out := w.share(id, map[string]any{"shares": shares, "listedOnly": true})
	require.Equal(w.t, http.StatusOK, status, out)
}

// shareOf answers the id of the share of a page that who sees in what
// is shared with them, or "" where they see none.
func (w *accessWorld) shareOf(who, page string) string {
	w.t.Helper()
	status, out := w.as(who, http.MethodGet, "/v1/me/cowork/shared", nil)
	require.Equal(w.t, http.StatusOK, status, out)
	for _, p := range out["pages"].([]any) {
		m := p.(map[string]any)
		if m["share"] != nil && m["kind"] == "node" {
			if n, _ := m["node"].(string); n == page || m["name"] == page {
				return m["share"].(string)
			}
		}
	}
	return ""
}

func TestDocumentAccess_TheSharedRoutesAskThePolicyOnThePage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	w.shareWith(id, w.user("bob"), "view")
	w.shareWith2(id, map[string]string{"cy": "manage"})
	shared := w.shareOf("bob", "Plans")
	require.NotEmpty(t, shared, "bob sees the page shared with him")
	base := "/v1/me/cowork/shared/" + shared

	status, _ := w.as("bob", http.MethodGet, base, nil)
	assert.Equal(t, http.StatusOK, status, "a viewer reads it")
	status, _ = w.as("bob", http.MethodPatch, base, map[string]any{"version": versionOf(page), "body": "Taken"})
	refused(t, status, "a viewer does not edit through /shared")
	status, _ = w.as("bob", http.MethodPost, base+"/comments", map[string]any{"body": "noted"})
	refused(t, status, "a viewer does not comment through /shared")

	managed := w.shareOf("cy", "Plans")
	require.NotEmpty(t, managed)
	status, got := w.as("cy", http.MethodGet, "/v1/me/cowork/shared/"+managed, nil)
	require.Equal(t, http.StatusOK, status, got)
	status, out := w.as("cy", http.MethodPatch, "/v1/me/cowork/shared/"+managed,
		map[string]any{"version": versionOf(got), "body": "By cy"})
	assert.Equal(t, http.StatusOK, status, "a manager edits through /shared: %v", out)

	// A page the policy forbids the sharee is no longer theirs to open.
	w.listOnly(id)
	status, _ = w.as("bob", http.MethodGet, base, nil)
	refused(t, status, "a page restricted away from the sharee is not read through /shared")
	assert.Empty(t, w.shareOf("bob", "Plans"), "nor listed")

	// A suspended member loses every share of the organization's pages.
	w.shareWith2(id, map[string]string{"cy": "manage"})
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.user("cy").String())
	status, _ = w.as("cy", http.MethodGet, "/v1/me/cowork/shared/"+managed, nil)
	refused(t, status, "a suspended member reads nothing shared")
	status, _ = w.as("cy", http.MethodPatch, "/v1/me/cowork/shared/"+managed, map[string]any{"version": 1, "body": "x"})
	refused(t, status, "nor edits it")
	status, _ = w.as("cy", http.MethodGet, "/v1/me/cowork/shared/"+managed+"/export?format=md", nil)
	refused(t, status, "nor exports it")
}

// shareWith2 lists the recipients, by user name, with the roles given.
func (w *accessWorld) shareWith2(id string, roles map[string]string) {
	w.t.Helper()
	shares := []map[string]any{}
	status, out := w.as("ada", http.MethodGet, nodes+"/"+id+"/sharing", nil)
	require.Equal(w.t, http.StatusOK, status, out)
	for _, s := range out["shares"].([]any) {
		m := s.(map[string]any)
		shares = append(shares, map[string]any{"recipient": m["recipient"], "role": m["role"]})
	}
	for who, role := range roles {
		shares = append(shares, map[string]any{"recipient": w.user(who).String(), "role": role})
	}
	status, out = w.share(id, map[string]any{"shares": shares, "listedOnly": out["listedOnly"]})
	require.Equal(w.t, http.StatusOK, status, out)
}

func TestDocumentAccess_APageUnderARestrictedOneIsSharedOnlyWithItsList(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Plans", "page")
	id := top["id"].(string)
	under := w.child("Notes", id)
	w.listOnly(id, "bob")

	status, out := w.share(under["id"].(string), map[string]any{"shares": []map[string]any{
		{"recipient": w.user("cy").String(), "role": "view"},
	}})
	assert.Equal(t, http.StatusBadRequest, status, "a stranger to the list is refused: %v", out)
	assert.Contains(t, out["detail"], "listed", "the refusal says why")
	status, out = w.share(under["id"].(string), map[string]any{"shares": []map[string]any{
		{"recipient": w.user("bob").String(), "role": "view"},
	}})
	assert.Equal(t, http.StatusOK, status, "one of the list is not: %v", out)
}

func TestDocumentAccess_AnUnreadablePageIsNotFoundAndAReadableOneIsForbidden(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Secret", "page")
	id := page["id"].(string)
	w.listOnly(id)
	status, _ := w.as("cy", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status, "a page the caller cannot read answers as one that is not there")
	status, _ = w.as("cy", http.MethodPatch, pages+"/"+id, map[string]any{"version": 1, "title": "x"})
	assert.Equal(t, http.StatusNotFound, status)

	open := w.page("Open", "page")
	status, _ = w.as("cy", http.MethodPatch, pages+"/"+open["id"].(string), map[string]any{"version": 1, "title": "x"})
	assert.Equal(t, http.StatusForbidden, status, "a page the caller reads but may not write")

	status, out := w.as("cy", http.MethodGet, "/v1/orgs/acme/cowork/page-search?q=Open&under="+id, nil)
	refused(t, status, "a search under an unreadable page")
	assert.False(t, mentions(out, id))
}

func TestDocumentAccess_MeetingsAndActionItemsAskThePageTheyWriteTo(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	room := w.page("Talk", "chat_room")
	roomID := room["id"].(string)
	status, _ := w.as("cy", http.MethodPost, nodes+"/"+roomID+"/room/meetings", map[string]any{"title": "Sync"})
	refused(t, status, "a viewer starts no meeting")
	status, _ = w.as("cy", http.MethodPost, pages+"/"+roomID+"/room/meetings", map[string]any{"title": "Sync"})
	refused(t, status, "nor through the page route")
	status, _ = w.as("ada", http.MethodPost, pages+"/"+roomID+"/room/meetings", map[string]any{"title": "Sync"})
	assert.NotEqual(t, http.StatusForbidden, status, "an editor does")
}

func TestDocumentAccess_RestrictingAPageRevokesThePublicLinksUnderIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Plans", "page")
	id := top["id"].(string)
	under := w.child("Notes", id)
	status, out := w.as("ada", http.MethodPut, nodes+"/"+under["id"].(string)+"/publication", nil)
	require.Equal(t, http.StatusOK, status, out)
	w.listOnly(id, "bob")
	status, out = w.as("ada", http.MethodGet, nodes+"/"+under["id"].(string)+"/sharing", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Nil(t, out["publication"], "the link of a page under a restricted one is gone")
}

func TestDocumentAccess_MovingAndRestoringChangeTheRestrictionOnlyForAManager(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	secret := w.page("Secret", "page")
	w.listOnly(secret["id"].(string), "bob")
	loose := w.page("Loose", "page")
	status, out := w.as("bob", http.MethodPost, pages+"/"+loose["id"].(string)+"/move", map[string]any{"parent": secret["id"]})
	refused(t, status, "an editor moves nothing under a restricted page")
	_ = out

	inside := w.child("Inside", secret["id"].(string))
	w.shareWith2(inside["id"].(string), map[string]string{"bob": "edit"})
	status, _ = w.as("bob", http.MethodPost, pages+"/"+inside["id"].(string)+"/move", map[string]any{})
	refused(t, status, "an editor does not lift a page out of a restriction")
	status, out = w.as("ada", http.MethodPost, pages+"/"+inside["id"].(string)+"/move", map[string]any{})
	assert.Equal(t, http.StatusOK, status, "a manager does: %v", out)
}

func TestDocumentAccess_TrashingAPageWithARestrictedOneUnderItIsRefusedWithoutItsTitle(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	top := w.page("Plans", "page")
	hidden := w.child("Hidden budget", top["id"].(string))
	w.listOnly(hidden["id"].(string))

	status, out := w.as("bob", http.MethodDelete, pages+"/"+top["id"].(string), nil)
	refused(t, status, "an editor may not trash what holds a page they cannot delete")
	assert.False(t, mentions(out, "Hidden budget"), "the refusal names no title")
	status, out = w.as("bob", http.MethodDelete, nodes+"/"+top["id"].(string)+"/purge", nil)
	assert.NotEqual(t, http.StatusOK, status)
	assert.False(t, mentions(out, "Hidden budget"))
	status, _ = w.as("ada", http.MethodGet, pages+"/"+top["id"].(string), nil)
	assert.Equal(t, http.StatusOK, status, "the page is as it was")
}

func TestDocumentAccess_ATeamIsNotDeletedWhileItIsTheOnlyManagerOfAListedPage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	status, out := w.share(id, map[string]any{
		"shares":     []map[string]any{{"recipient": w.eng.String(), "role": "manage"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	execSQL(t, w.pool, `DELETE FROM cowork_shares WHERE node_id = $1 AND recipient_grn <> $2`, id, w.eng.String())

	status, out = w.as("ada", http.MethodDelete, "/v1/orgs/acme/groups/eng", nil)
	assert.Equal(t, http.StatusBadRequest, status, "the only manager is not deleted: %v", out)
	assert.Contains(t, out["detail"], "manage", "the refusal says why")

	w.shareWith2(id, map[string]string{"ada": "manage"})
	status, out = w.as("ada", http.MethodDelete, "/v1/orgs/acme/groups/eng", nil)
	assert.Equal(t, http.StatusNoContent, status, "with another manager it is: %v", out)
	var left int
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM cowork_shares WHERE recipient_grn = $1`, w.eng.String()).Scan(&left))
	assert.Zero(t, left, "its shares go with it")
}
