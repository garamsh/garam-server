//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cases here hold the comments of garam ADR-0379 against the real
// policy service.

// TestDocumentAccess_ACommenterWithoutWriteCommentsUntilTheReadIsTaken
// holds that document.comment comments, resolves and deletes one's own
// and edits nothing, on the page's own route and by a share, and that
// both go with the read.
func TestDocumentAccess_ACommenterWithoutWriteCommentsUntilTheReadIsTaken(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	id := page["id"].(string)
	w.shareWith(id, w.user("bob"), "comment")
	share := w.shareOf("bob", "Plans")
	require.NotEmpty(t, share)
	bases := []string{nodes + "/" + id + "/comments", "/v1/me/cowork/shared/" + share + "/comments"}
	refused(t, w.edit("bob", page), "bob does not edit")
	var last string
	for _, base := range bases {
		status, out := w.as("bob", http.MethodPost, base, map[string]any{"body": "noted"})
		require.Equal(t, http.StatusCreated, status, out)
		last = out["id"].(string)
		status, out = w.as("bob", http.MethodPatch, base+"/"+last, map[string]any{"resolved": true})
		require.Equal(t, http.StatusOK, status, out)
		status, out = w.as("cy", http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "not mine"})
		assert.Equal(t, http.StatusForbidden, status, "a viewer comments nothing: %v", out)
	}
	status, out := w.as("ada", http.MethodPost, bases[0], map[string]any{"body": "from ada"})
	require.Equal(t, http.StatusCreated, status, out)
	status, _ = w.as("bob", http.MethodDelete, bases[0]+"/"+out["id"].(string), nil)
	assert.Equal(t, http.StatusForbidden, status, "another's is not bob's to delete")
	status, _ = w.as("ada", http.MethodDelete, bases[0]+"/"+last, nil)
	assert.Equal(t, http.StatusNoContent, status, "whoever manages the page deletes it")

	w.listOnly(id)
	for _, base := range bases {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodGet, base, nil}, {http.MethodPost, base, map[string]any{"body": "still"}},
			{http.MethodPatch, base + "/" + last, map[string]any{"resolved": false}}, {http.MethodDelete, base + "/" + last, nil},
		} {
			status, out := w.as("bob", c.method, c.path, c.body)
			refused(t, status, c.method+" "+c.path)
			assert.False(t, mentions(out, "from ada"))
		}
	}
}

// TestDocumentAccess_ACommentTellsWhoReadsThePageAlone holds that a
// mention of someone who may not read the page is answered as unreached
// and told to nobody, and that a notice goes with the read.
func TestDocumentAccess_ACommentTellsWhoReadsThePageAlone(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	inbox := func(who string) []any {
		t.Helper()
		status, out := w.as(who, http.MethodGet, "/v1/me/cowork/notices", nil)
		require.Equal(t, http.StatusOK, status, out)
		return out["notices"].([]any)
	}
	say := func() map[string]any {
		t.Helper()
		status, out := w.as("ada", http.MethodPost, nodes+"/"+id+"/comments",
			map[string]any{"body": "[@Bob](person:" + w.user("bob").String() + ") [@Cy](person:" + w.user("cy").String() + ")"})
		require.Equal(t, http.StatusCreated, status, out)
		return out
	}
	w.listOnly(id, "bob")
	out := say()
	assert.Equal(t, []any{w.user("cy").String()}, out["unreached"])
	assert.Empty(t, inbox("cy"))
	require.Len(t, inbox("bob"), 1)
	told := inbox("bob")[0].(map[string]any)
	assert.Equal(t, "mentioned", told["kind"])
	assert.Equal(t, out["id"], told["comment"])
	assert.Equal(t, id, told["page"])
	w.listOnly(id)
	assert.Empty(t, inbox("bob"))
}
