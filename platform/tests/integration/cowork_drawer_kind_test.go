//go:build policyservice

package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tableAlone is a sheet of one table view: no field, template or mark.
func tableAlone() map[string]any {
	sheet := ownSheet()
	sheet["views"] = []any{map[string]any{"id": "table", "name": "table", "layout": "table"}}
	return sheet
}

// TestDocumentAccess_ADrawerMadeWithNoFieldStaysOne holds garam ADR-0410
// decision 3 through a write of views, the history and a revert.
func TestDocumentAccess_ADrawerMadeWithNoFieldStaysOne(t *testing.T) {
	w := newOwnWorld(t)
	status, out := w.as("ada", http.MethodPost, nodes, map[string]any{"name": "Bare", "type": "drawer"})
	require.Equal(t, http.StatusCreated, status, out)
	made := out["id"].(string)
	written := w.page("Plain", "page")["id"].(string)
	status, out = w.as("ada", http.MethodPatch, nodes+"/"+written,
		map[string]any{"drawer": map[string]any{}, "version": versionOf(w.read(written))})
	require.Equal(t, http.StatusOK, status, out)

	for _, id := range []string{made, written} {
		assert.Equal(t, "drawer", w.node(id)["type"], "made")
		before := versionOf(w.read(id))
		w.sheet("ada", id, tableAlone())
		assert.Equal(t, "drawer", w.node(id)["type"], "its views written")

		status, old := w.as("ada", http.MethodGet, fmt.Sprintf("%s/%s/versions/%d", nodes, id, before), nil)
		require.Equal(t, http.StatusOK, status, old)
		assert.NotNil(t, old["drawer"], "the version before")

		status, out := w.as("ada", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": before})
		require.Equal(t, http.StatusOK, status, out)
		assert.Equal(t, "drawer", w.node(id)["type"], "reverted")
	}
}

// TestDocumentAccess_AViewMakesNoDrawerAndATaskIsNotMarked holds garam
// ADR-0410 decisions 1, 2 and 4.
func TestDocumentAccess_AViewMakesNoDrawerAndATaskIsNotMarked(t *testing.T) {
	w := newOwnWorld(t)
	ada := w.user("ada").String()
	cases := []struct {
		title, want string
		values      map[string]any
	}{
		{"Task", "todo", map[string]any{"status": "planned"}},
		{"Assigned", "todo", map[string]any{"assignee": ada}},
		{"Owned", "todo", map[string]any{"accountable": ada}},
		{"Meeting", "schedule", map[string]any{"when": map[string]any{"start": "2027-01-04"}}},
	}
	mark := tableAlone()
	mark["drawer"] = true
	for _, c := range cases {
		id := w.page(c.title, "page")["id"].(string)
		w.set("ada", id, c.values)
		w.sheet("ada", id, tableAlone())
		assert.Equal(t, c.want, w.node(id)["type"], c.title)

		status, out := w.as("ada", http.MethodPut, pages+"/"+id+"/sheet",
			map[string]any{"sheet": mark, "version": versionOf(w.read(id))})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", c.title, out)
	}

	id := w.page("Plans", "page")["id"].(string)
	w.sheet("ada", id, mark)
	require.Equal(t, "drawer", w.node(id)["type"])
	unmark := tableAlone()
	unmark["drawer"] = false
	w.sheet("ada", id, unmark)
	assert.Equal(t, "page", w.node(id)["type"], "turned back")
}
