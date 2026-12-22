//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cases here hold ADR-0380 against the real policy service: the
// operations that change a page by its blocks and take changes back ask
// for the pages they change.

func TestDocumentAccess_AReaderReadsBlocksAndChangesNothing(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	path := pages + "/" + page["id"].(string)
	status, out := w.as("bob", http.MethodGet, path+"/blocks", nil)
	require.Equal(t, http.StatusOK, status, out)
	calls := []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, "/edits", map[string]any{"version": 1, "blocks": []any{map[string]any{"text": "x"}}}},
		{http.MethodPost, "/revert", map[string]any{"version": 1}},
		{http.MethodPost, "/take-back", map[string]any{"principal": w.user("ada").String(), "since": 1}},
		{http.MethodPut, "/versions/1/name", map[string]any{"name": "mine"}},
	}
	for _, c := range calls {
		status, _ = w.as("bob", c.method, path+c.path, c.body)
		refused(t, status, c.path)
	}
	w.defaultRole("edit")
	for _, c := range calls {
		status, out = w.as("bob", c.method, path+c.path, c.body)
		assert.Equal(t, http.StatusOK, status, "%s: %v", c.path, out)
	}
	hidden := w.page("Hidden budget", "page")
	w.listOnly(hidden["id"].(string))
	status, _ = w.as("bob", http.MethodGet, pages+"/"+hidden["id"].(string)+"/blocks", nil)
	refused(t, status, "a page not shared with them")
}

// TestDocumentAccess_ARevertOverARestrictedPageIsRefusedWithoutItsTitle
// holds that taking a page back with what is under it follows the rule
// its trash does: a page under it the caller may not write stops it.
func TestDocumentAccess_ARevertOverARestrictedPageIsRefusedWithoutItsTitle(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	top := w.page("Plans", "page")
	id := top["id"].(string)
	hidden := w.child("Hidden budget", id)
	hiddenID := hidden["id"].(string)
	w.listOnly(hiddenID)
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id, map[string]any{"version": 1, "body": "later"})
	require.Equal(t, http.StatusOK, status, out)

	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1, "under": true})
	refused(t, status, "a page under it is not theirs to take back")
	assert.False(t, mentions(out, "Hidden budget"), "the refusal names no title")
	assert.False(t, mentions(out, hiddenID), "nor its id")
	_, out = w.as("ada", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, "later", out["body"], "nothing went back")

	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1})
	require.Equal(t, http.StatusOK, status, "the page alone is theirs: %v", out)
	assert.False(t, mentions(out, hiddenID))
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1, "under": true})
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(out, hiddenID), "ada may write it, and it was made since")

	// One in the trash is still not theirs to bring back.
	at := top["createdAt"]
	status, _ = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"at": at, "under": true})
	refused(t, status, "a restricted page in the trash")
}

// TestDocumentAccess_AnInboxItemGoesWithThePagesRead holds that a
// page's title reaches the inbox only while its reader may read the
// page.
func TestDocumentAccess_AnInboxItemGoesWithThePagesRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": 1, "properties": map[string]any{"assignee": w.user("bob").String()}})
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(out, "You are named on Merger"), "%v", out)

	w.listOnly(id)
	status, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, mentions(out, "Merger"), "%v", out)
	assert.False(t, mentions(out, id))
}
