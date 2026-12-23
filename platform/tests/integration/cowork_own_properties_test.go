//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDocumentAccess_APageAtTheTopHasPropertiesOfItsOwn holds that a
// page under no other keeps definitions of its own and values of them
// (garam ADR-0409): its children do not take them, a move under another
// page keeps them, and who only views the page cannot change them.
func TestDocumentAccess_APageAtTheTopHasPropertiesOfItsOwn(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	budget := map[string]any{"id": "budget", "name": "Budget", "kind": "text"}
	id := w.page("Plans", "page")["id"].(string)
	read := func(id string) map[string]any {
		status, page := w.as("ada", http.MethodGet, pages+"/"+id, nil)
		require.Equal(t, http.StatusOK, status, page)
		return page
	}
	change := func(who string, sheet map[string]any) int {
		status, out := w.as(who, http.MethodPut, pages+"/"+id+"/sheet", map[string]any{
			"version": versionOf(read(id)), "sheet": sheet,
		})
		if status != http.StatusOK {
			t.Log(who, out)
		}
		return status
	}
	empty := map[string]any{"properties": []any{}, "views": []any{}}
	own := map[string]any{"properties": []any{}, "views": []any{}, "ownProperties": []any{budget}}

	require.Equal(t, http.StatusOK, change("ada", own))
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id+"/properties", map[string]any{
		"version": versionOf(read(id)), "properties": map[string]any{"budget": "ten"},
	})
	require.Equal(t, http.StatusOK, status, out)

	refused(t, change("bob", empty), "a viewer takes no property away")
	status, _ = w.as("bob", http.MethodPatch, pages+"/"+id+"/properties", map[string]any{
		"version": versionOf(read(id)), "properties": map[string]any{"budget": "none"},
	})
	refused(t, status, "nor writes a value of one")

	stage := map[string]any{"id": "stage", "name": "Stage", "kind": "text"}
	silent := map[string]any{"properties": []any{stage}, "views": []any{}}
	require.Equal(t, http.StatusOK, change("ada", silent), "a write that says nothing of them")
	assert.Len(t, read(id)["sheet"].(map[string]any)["ownProperties"], 1, "keeps them")

	child := w.child("Kickoff", id)["id"].(string)
	status, _ = w.as("ada", http.MethodPatch, pages+"/"+child+"/properties", map[string]any{
		"version": versionOf(read(child)), "properties": map[string]any{"budget": "one"},
	})
	assert.Equal(t, http.StatusBadRequest, status, "a child does not take them")

	other := w.page("Elsewhere", "page")["id"].(string)
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/move", map[string]any{"parent": other})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "ten", read(id)["properties"].(map[string]any)["budget"], "a move keeps the value")

	require.Equal(t, http.StatusOK, change("ada", map[string]any{
		"properties": []any{}, "views": []any{}, "ownProperties": []any{},
	}))
	assert.Empty(t, read(id)["properties"], "a property taken away takes its value")
}
