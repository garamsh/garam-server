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
