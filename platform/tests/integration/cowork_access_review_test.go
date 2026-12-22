//go:build policyservice

package integration_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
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
	w.defaultRole("edit")
	room := w.page("Talk", "chat_room")
	roomID := room["id"].(string)
	// cy edits the room and only reads Plans, which a meeting page and
	// an action item can be put under.
	plans := w.page("Plans", "page")
	plansID := plans["id"].(string)
	status, out := w.share(plansID, map[string]any{
		"shares": []map[string]any{
			{"recipient": w.user("ada").String(), "role": "manage"},
			{"recipient": w.user("cy").String(), "role": "view"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)

	meetings := pages + "/" + roomID + "/room/meetings"
	status, _ = w.as("cy", http.MethodPost, meetings, map[string]any{"title": "Sync", "parent": plansID})
	refused(t, status, "an editor of the room starts no meeting under a page they only read")
	status, _ = w.as("cy", http.MethodPost, nodes+"/"+roomID+"/room/meetings", map[string]any{"title": "Sync", "parent": plansID})
	refused(t, status, "nor through the node route")
	status, meeting := w.as("cy", http.MethodPost, meetings, map[string]any{"title": "Sync"})
	require.Equal(t, http.StatusCreated, status, "control: under the room itself they do: %v", meeting)

	items := meetings + "/" + meeting["id"].(string) + "/action-items"
	status, _ = w.as("cy", http.MethodPost, items, map[string]any{"title": "Follow up", "parent": plansID})
	refused(t, status, "an action item goes under a page they only read")
	status, out = w.as("cy", http.MethodPost, items, map[string]any{"title": "Follow up"})
	assert.Equal(t, http.StatusCreated, status, "control: under the meeting page it does: %v", out)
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
	secretID := secret["id"].(string)
	// bob edits the restricted page, so the move is stopped by the
	// restriction it would change and not by a write he lacks.
	status, out := w.share(secretID, map[string]any{
		"shares": []map[string]any{
			{"recipient": w.user("ada").String(), "role": "manage"},
			{"recipient": w.user("bob").String(), "role": "edit"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	loose := w.page("Loose", "page")
	status, out = w.as("bob", http.MethodPost, pages+"/"+loose["id"].(string)+"/move", map[string]any{"parent": secretID})
	assert.Equal(t, http.StatusForbidden, status, "an editor moves nothing under a restricted page: %v", out)
	status, out = w.as("ada", http.MethodPost, pages+"/"+loose["id"].(string)+"/move", map[string]any{"parent": secretID})
	assert.Equal(t, http.StatusOK, status, "a manager does: %v", out)

	inside := w.child("Inside", secretID)
	status, _ = w.as("bob", http.MethodPost, pages+"/"+inside["id"].(string)+"/move", map[string]any{})
	refused(t, status, "an editor does not lift a page out of a restriction")
	status, out = w.as("ada", http.MethodPost, pages+"/"+inside["id"].(string)+"/move", map[string]any{})
	assert.Equal(t, http.StatusOK, status, "a manager does: %v", out)
}

// TestDocumentAccess_APageMovedUnderARestrictedOneLosesItsPublicLinks
// holds that a page that goes under a restricted page is no longer open
// to whoever holds its link.
func TestDocumentAccess_APageMovedUnderARestrictedOneLosesItsPublicLinks(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	secret := w.page("Secret", "page")
	w.listOnly(secret["id"].(string))
	open := w.page("Open", "page")
	id := open["id"].(string)
	status, out := w.as("ada", http.MethodPut, nodes+"/"+id+"/publication", nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/move", map[string]any{"parent": secret["id"]})
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodGet, nodes+"/"+id+"/sharing", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Nil(t, out["publication"], "the link of a page moved under a restricted one is gone")
}

// TestDocumentAccess_RestoringAPageToTheTopAsksManageWhereItLeavesARestriction
// holds that a page whose parent is in the trash too comes back at the
// top, out of the restriction it was under, which only a manager may do.
func TestDocumentAccess_RestoringAPageToTheTopAsksManageWhereItLeavesARestriction(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	secret := w.page("Secret", "page")
	secretID := secret["id"].(string)
	status, out := w.share(secretID, map[string]any{
		"shares": []map[string]any{
			{"recipient": w.user("ada").String(), "role": "manage"},
			{"recipient": w.user("bob").String(), "role": "edit"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	inside := w.child("Inside", secretID)
	insideID := inside["id"].(string)
	status, out = w.as("ada", http.MethodDelete, pages+"/"+secretID, nil)
	require.Equal(t, http.StatusOK, status, out)

	status, out = w.as("bob", http.MethodPost, pages+"/"+insideID+"/restore", nil)
	refused(t, status, "an editor restores nothing out of a restriction")
	status, out = w.as("ada", http.MethodPost, pages+"/"+insideID+"/restore", nil)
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
	// dee, who manages it through the team, takes ada off the list, so the
	// team is all that is left on it.
	status, out = w.as("dee", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{
		"shares":     []map[string]any{{"recipient": w.eng.String(), "role": "manage"}},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)

	status, out = w.as("ada", http.MethodDelete, "/v1/orgs/acme/groups/eng", nil)
	assert.Equal(t, http.StatusBadRequest, status, "the only manager is not deleted: %v", out)
	assert.Contains(t, out["detail"], "manage", "the refusal says why")

	// ada is off the list by now, so dee, who manages it through the team,
	// lists them again.
	status, out = w.as("dee", http.MethodPut, nodes+"/"+id+"/sharing", map[string]any{
		"shares": []map[string]any{
			{"recipient": w.eng.String(), "role": "manage"},
			{"recipient": w.user("ada").String(), "role": "manage"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodDelete, "/v1/orgs/acme/groups/eng", nil)
	assert.Equal(t, http.StatusNoContent, status, "with another manager it is: %v", out)
	var left int
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM cowork_shares WHERE recipient_grn = $1`, w.eng.String()).Scan(&left))
	assert.Zero(t, left, "its shares go with it")
}

// TestDocumentAccess_ARouteOfAPagesPastAsksThePageFirst holds that the
// routes of a page's blocks and its past read what they are sent only of
// a caller who may act on the page, and answer a page the caller cannot
// read as one that is not there.
func TestDocumentAccess_ARouteOfAPagesPastAsksThePageFirst(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	secret := w.page("Secret", "page")
	secretID := secret["id"].(string)
	w.listOnly(secretID)
	routes := []struct{ method, path string }{
		{http.MethodGet, "/blocks"},
		{http.MethodPost, "/edits"},
		{http.MethodPost, "/revert"},
		{http.MethodPost, "/take-back"},
		{http.MethodPut, "/versions/1/name"},
	}
	for _, r := range routes {
		status, _ := w.as("ada", r.method, pages+"/"+id+r.path, map[string]any{})
		assert.Contains(t, []int{http.StatusOK, http.StatusBadRequest}, status, "a manager is let through: %s", r.path)
		status, _ = w.as("cy", r.method, pages+"/"+secretID+r.path, map[string]any{})
		assert.Equal(t, http.StatusNotFound, status, "a page cy cannot read is not there: %s", r.path)
		if r.method != http.MethodGet {
			status, _ = w.as("cy", r.method, pages+"/"+id+r.path, map[string]any{})
			assert.Equal(t, http.StatusForbidden, status, "a viewer may not write it: %s", r.path)
		}
	}
}

// TestDocumentAccess_PurgingAsksManageOnWhatIsRestrictedUnderThePage
// holds that an editor of a restricted page under a page trashes the
// page with it, and does not purge it, which is the manager's.
func TestDocumentAccess_PurgingAsksManageOnWhatIsRestrictedUnderThePage(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	// The page is bob's own, so what stops him is what he does not manage
	// and not a page he did not write.
	status, top := w.as("bob", http.MethodPost, pages, map[string]any{"title": "Plans"})
	require.Equal(t, http.StatusCreated, status, top)
	topID := top["id"].(string)
	hidden := w.child("Budget", topID)
	status, out := w.share(hidden["id"].(string), map[string]any{
		"shares": []map[string]any{
			{"recipient": w.user("ada").String(), "role": "manage"},
			{"recipient": w.user("bob").String(), "role": "edit"},
		},
		"listedOnly": true,
	})
	require.Equal(t, http.StatusOK, status, out)

	// Control: a page of his own with nothing restricted under it he does
	// purge.
	status, free := w.as("bob", http.MethodPost, pages, map[string]any{"title": "Free"})
	require.Equal(t, http.StatusCreated, status, free)
	freeID := free["id"].(string)
	status, out = w.as("bob", http.MethodDelete, pages+"/"+freeID, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("bob", http.MethodPost, nodes+"/"+freeID+"/purge", nil)
	require.Equal(t, http.StatusNoContent, status, out)

	status, out = w.as("bob", http.MethodDelete, pages+"/"+topID, nil)
	require.Equal(t, http.StatusOK, status, "an editor of what is under it trashes it: %v", out)
	status, out = w.as("bob", http.MethodPost, nodes+"/"+topID+"/purge", nil)
	assert.Equal(t, http.StatusForbidden, status, "but does not purge what they do not manage: %v", out)
	status, out = w.as("ada", http.MethodPost, nodes+"/"+topID+"/purge", nil)
	assert.Equal(t, http.StatusNoContent, status, "a manager does: %v", out)
}

// TestDocumentAccess_AMeetingIsFoundByItsIDWhateverItsAge holds that an
// action item goes to a meeting that is not among a room's latest.
func TestDocumentAccess_AMeetingIsFoundByItsIDWhateverItsAge(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	room := w.page("Talk", "chat_room")
	roomID := room["id"].(string)
	var first string
	for i := range 25 {
		status, m := w.as("ada", http.MethodPost, pages+"/"+roomID+"/room/meetings", map[string]any{"title": "Sync"})
		require.Equal(t, http.StatusCreated, status, m)
		id := m["id"].(string)
		if i == 0 {
			first = id
		}
		status, out := w.as("ada", http.MethodPost, nodes+"/"+roomID+"/room/meetings/"+id+"/end", nil)
		require.Equal(t, http.StatusOK, status, out)
	}
	status, out := w.as("ada", http.MethodPost, pages+"/"+roomID+"/room/meetings/"+first+"/action-items", map[string]any{"title": "Late"})
	assert.Equal(t, http.StatusCreated, status, "the first of 25 meetings is found: %v", out)
}

// TestDocumentAccess_ATodoMadeWithoutAnAssigneeIsTheCreatorsToDo holds
// that a to-do the legacy node route creates is planned and accountable
// to its editor, so it is in their list.
func TestDocumentAccess_ATodoMadeWithoutAnAssigneeIsTheCreatorsToDo(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	status, out := w.as("bob", http.MethodPost, nodes, map[string]any{"type": "todo", "name": "Pay the invoice"})
	require.Equal(t, http.StatusCreated, status, out)
	status, list := w.as("bob", http.MethodGet, "/v1/orgs/acme/cowork/my-todos", nil)
	require.Equal(t, http.StatusOK, status, list)
	assert.True(t, mentions(list, "Pay the invoice"), "the to-do is in the creator's list: %v", list)
}

// TestDocumentAccess_AMeetingWhosePageIsNotTheCallersIsNotThere holds
// that a room tells who may not read a meeting's page nothing of the
// meeting: not its ID, who started it or when.
func TestDocumentAccess_AMeetingWhosePageIsNotTheCallersIsNotThere(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	roomID := w.page("Talk", "chat_room")["id"].(string)
	meetings := pages + "/" + roomID + "/room/meetings"
	status, m := w.as("ada", http.MethodPost, meetings, map[string]any{"title": "Sync"})
	require.Equal(t, http.StatusCreated, status, m)
	id, page := m["id"].(string), m["page"].(string)
	room := nodes + "/" + roomID + "/room"
	status, out := w.as("bob", http.MethodGet, room, nil)
	require.Equal(t, http.StatusOK, status, out)
	require.True(t, mentions(out, id), "the control: %v", out)
	require.NotNil(t, out["live"])

	w.listOnly(page)
	status, out = w.as("bob", http.MethodGet, room, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.False(t, mentions(out, id) || mentions(out, page), "nothing names the meeting: %v", out)
	assert.Empty(t, out["meetings"])
	assert.Nil(t, out["live"])
	status, out = w.as("bob", http.MethodPost, room+"/meetings/"+id+"/end", nil)
	assert.Equal(t, http.StatusNotFound, status, "nor does bob end it: %v", out)
	status, out = w.as("bob", http.MethodPost, meetings+"/"+id+"/action-items", map[string]any{"title": "Late"})
	assert.Equal(t, http.StatusNotFound, status, "nor give it an action item: %v", out)
	status, out = w.as("ada", http.MethodPost, room+"/meetings/"+id+"/end", nil)
	assert.Equal(t, http.StatusOK, status, "ada, who reads it, does: %v", out)
}

// TestDocumentAccess_APageTokenNamesNoPageTheCallerCannotRead holds that
// the token of the next page of a list, read through, is that of a page
// the caller was shown.
func TestDocumentAccess_APageTokenNamesNoPageTheCallerCannotRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	hidden := map[string]bool{}
	var open []string
	for i := range 8 {
		id := w.child("Page", top)["id"].(string)
		if i%4 == 3 || i%4 == 2 {
			w.listOnly(id)
			hidden[id] = true
		} else {
			open = append([]string{id}, open...) // the latest made is listed first
		}
	}
	for size := 1; size <= 4; size++ {
		var seen []string
		token := ""
		for range 10 {
			path := fmt.Sprintf("%s?parent=%s&pageSize=%d", pages, top, size)
			if token != "" {
				path += "&pageToken=" + url.QueryEscape(token)
			}
			status, out := w.as("bob", http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, status, out)
			for _, p := range out["pages"].([]any) {
				seen = append(seen, p.(map[string]any)["id"].(string))
			}
			token, _ = out["nextPageToken"].(string)
			if token == "" {
				break
			}
			raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(token, "="))
			require.NoError(t, err, "the token is read: %s", token)
			for id := range hidden {
				assert.NotContains(t, string(raw), id, "pages of %d", size)
			}
		}
		assert.Equal(t, open, seen, "every page bob reads is listed once, in pages of %d", size)
	}
}

// TestDocumentAccess_ATrashedPagesPublicLinkStaysClosedOnceItIsRestored
// holds that the link of a page, and of one under it, goes with it to
// the trash and does not come back with it.
func TestDocumentAccess_ATrashedPagesPublicLinkStaysClosedOnceItIsRestored(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	top := w.page("Top", "page")["id"].(string)
	low := w.child("Low", top)["id"].(string)
	for _, id := range []string{top, low} {
		status, out := w.as("ada", http.MethodPut, nodes+"/"+id+"/publication", nil)
		require.Equal(t, http.StatusOK, status, out)
		require.True(t, w.published(id), "the control")
	}
	status, out := w.as("ada", http.MethodDelete, pages+"/"+top, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodPost, pages+"/"+top+"/restore", nil)
	require.Equal(t, http.StatusOK, status, out)
	for _, id := range []string{top, low} {
		assert.False(t, w.published(id))
	}
}

// published says whether a page has a public link.
func (w *accessWorld) published(id string) bool {
	w.t.Helper()
	status, out := w.as("ada", http.MethodGet, nodes+"/"+id+"/sharing", nil)
	require.Equal(w.t, http.StatusOK, status, out)
	return out["publication"] != nil
}

// TestDocumentAccess_PurgingAsksManageOnThePageItself holds that who the
// list of a restricted page gives edit does not purge it, its author or
// not.
func TestDocumentAccess_PurgingAsksManageOnThePageItself(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	status, page := w.as("bob", http.MethodPost, pages, map[string]any{"title": "Mine"})
	require.Equal(t, http.StatusCreated, status, page)
	id := page["id"].(string)
	w.list(id, true, given{w.user("bob"), "edit"})
	status, out := w.as("bob", http.MethodDelete, pages+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, "an editor trashes it: %v", out)
	status, out = w.as("bob", http.MethodPost, nodes+"/"+id+"/purge", nil)
	assert.Equal(t, http.StatusForbidden, status, "and does not purge it: %v", out)
	status, out = w.as("ada", http.MethodPost, nodes+"/"+id+"/purge", nil)
	assert.Equal(t, http.StatusNoContent, status, out)
}
