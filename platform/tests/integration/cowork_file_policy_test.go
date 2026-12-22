//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDocumentAccess_ANewFileIsReadAsSoonAsItsUploadIsFinished reads the page
// an upload made, and sends the upload's end again, with the policy
// service's delivery running behind.
func TestDocumentAccess_ANewFileIsReadAsSoonAsItsUploadIsFinished(t *testing.T) {
	w := newAccessWorld(t)
	for range 3 {
		status, out := w.as("bob", http.MethodPost, uploads, map[string]any{"name": "a.txt", "size": 2})
		require.Equal(t, http.StatusCreated, status, out)
		id := out["id"].(string)
		status, _, _ = w.do("bob", http.MethodPut, uploads+"/"+id+"/parts/0", []byte("hi"))
		require.Equal(t, http.StatusNoContent, status)
		status, made := w.as("bob", http.MethodPost, uploads+"/"+id+"/finish", nil)
		require.Equal(t, http.StatusOK, status, made)
		status, read := w.as("bob", http.MethodGet, pages+"/"+made["id"].(string), nil)
		require.Equal(t, http.StatusOK, status, read)
		assert.Equal(t, read["access"], made["access"])
		assert.NotNil(t, made["access"])
		status, again := w.as("bob", http.MethodPost, uploads+"/"+id+"/finish", nil)
		require.Equal(t, http.StatusOK, status, again)
		assert.Equal(t, read["access"], again["access"])
	}
}

// TestDocumentAccess_AFileIsDownloadedByWhoeverMayReadItsPageNow takes a
// file as one the page alone is shared with, after that is taken away,
// and from the trash.
func TestDocumentAccess_AFileIsDownloadedByWhoeverMayReadItsPageNow(t *testing.T) {
	w := newAccessWorld(t)
	top := w.page("Secret", "page")["id"].(string)
	status, out := w.as("ada", http.MethodPost, uploads, map[string]any{"name": "a.txt", "size": 2, "parent": top})
	require.Equal(t, http.StatusCreated, status, out)
	upload := out["id"].(string)
	status, _, _ = w.do("ada", http.MethodPut, uploads+"/"+upload+"/parts/0", []byte("hi"))
	require.Equal(t, http.StatusNoContent, status)
	status, made := w.as("ada", http.MethodPost, uploads+"/"+upload+"/finish", nil)
	require.Equal(t, http.StatusOK, status, made)
	file := made["id"].(string)
	w.listOnly(top)

	ada, cy := w.user("ada"), w.user("cy")
	// A file's page is not shared itself, so cy is given the one above.
	withCy := func(pageOnly bool) {
		t.Helper()
		status, out := w.share(top, map[string]any{"shares": []map[string]any{
			{"recipient": ada.String(), "role": "manage"},
			{"recipient": cy.String(), "role": "view", "pageOnly": pageOnly},
		}, "listedOnly": true})
		require.Equal(t, http.StatusOK, status, out)
	}
	takes := func(who, why string) {
		t.Helper()
		g := w.download(who, file, "", nil)
		require.Equal(t, http.StatusOK, g.status, "%s: %s", why, g.body)
		assert.Equal(t, "hi", string(g.body), why)
	}
	refused := func(who, why string) {
		t.Helper()
		g := w.download(who, file, "", map[string]string{"Range": "bytes=0-0"})
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, g.status, why)
		assert.NotContains(t, string(g.body), "hi", why)
	}

	refused("cy", "not listed")
	withCy(true)
	refused("cy", "the page above alone is shared, not the file under it")
	withCy(false)
	takes("cy", "the page and what is under it is shared")
	w.listOnly(top)
	refused("cy", "taken away, at the next request")
	withCy(false)

	status, out = w.as("ada", http.MethodDelete, nodes+"/"+file, nil)
	require.Less(t, status, http.StatusMultipleChoices, out)
	// The trash is read by whoever reads the page, its file with it.
	status, out = w.as("cy", http.MethodGet, "/v1/orgs/acme/cowork/pages/"+file, nil)
	require.Equal(t, http.StatusOK, status, out)
	takes("cy", "from the trash, as the page is read there")
	w.listOnly(top)
	refused("cy", "nor from the trash once taken away")
	takes("ada", "who still reads it")
}
