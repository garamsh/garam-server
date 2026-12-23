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

// legacyDrawer writes a drawer over a page as the node operations do.
func (w ownWorld) legacyDrawer(id string) (int, map[string]any) {
	return w.as("ada", http.MethodPatch, nodes+"/"+id,
		map[string]any{"drawer": map[string]any{}, "version": versionOf(w.read(id))})
}

// TestDocumentAccess_ANodeDrawerWriteMarksNoTask holds garam ADR-0410
// decisions 4 and 5 over the node operations.
func TestDocumentAccess_ANodeDrawerWriteMarksNoTask(t *testing.T) {
	w := newOwnWorld(t)
	ada := w.user("ada").String()
	for title, values := range map[string]map[string]any{
		"Task":     {"status": "planned"},
		"Assigned": {"assignee": ada},
		"Owned":    {"accountable": ada},
		"Meeting":  {"when": map[string]any{"start": "2027-01-04"}},
	} {
		id := w.page(title, "page")["id"].(string)
		w.set("ada", id, values)
		was := w.node(id)["type"]
		status, out := w.legacyDrawer(id)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", title, out)
		assert.Equal(t, was, w.node(id)["type"], title)
	}

	status, out := w.as("ada", http.MethodPost, nodes,
		map[string]any{"name": "Both", "type": "drawer", "properties": map[string]any{"status": "planned"}})
	assert.Equal(t, http.StatusBadRequest, status, out)

	id := w.page("Kept", "page")["id"].(string)
	status, out = w.legacyDrawer(id)
	require.Equal(t, http.StatusOK, status, out)
	w.set("ada", id, map[string]any{"status": "planned"})
	status, out = w.as("ada", http.MethodPatch, nodes+"/"+id, map[string]any{
		"drawer":  map[string]any{"fields": []any{map[string]any{"name": "Note", "kind": "text"}}},
		"version": versionOf(w.read(id)),
	})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "drawer", w.node(id)["type"], "a drawer already")
}

// TestDocumentAccess_ADrawerMarkedLaterGoesBackToADrawer holds garam
// ADR-0410 decision 3 over a revert and a take-back of the mark a drawer
// with no field was later given.
func TestDocumentAccess_ADrawerMarkedLaterGoesBackToADrawer(t *testing.T) {
	w := newOwnWorld(t)
	mark := tableAlone()
	mark["drawer"] = true
	for _, back := range []string{"revert", "take-back"} {
		for _, legacy := range []bool{true, false} {
			id := w.page(fmt.Sprintf("%s %t", back, legacy), "page")["id"].(string)
			want := "page"
			if legacy {
				status, out := w.legacyDrawer(id)
				require.Equal(t, http.StatusOK, status, out)
				want = "drawer"
			}
			w.sheet("ada", id, tableAlone())
			before := versionOf(w.read(id))
			w.sheet("ada", id, mark)
			require.Equal(t, "drawer", w.node(id)["type"])

			body := map[string]any{"version": before}
			if back == "take-back" {
				body = map[string]any{"principal": w.user("ada").String(), "since": before}
			}
			status, out := w.as("ada", http.MethodPost, pages+"/"+id+"/"+back, body)
			require.Equal(t, http.StatusOK, status, "%s: %v", back, out)
			assert.Equal(t, want, w.node(id)["type"], "%s, made a drawer by a node write: %t", back, legacy)
		}
	}
}

// TestDocumentAccess_ANodeDrawerWriteOverViewsMakesOne holds that a node
// write that changes only what the page is is a change.
func TestDocumentAccess_ANodeDrawerWriteOverViewsMakesOne(t *testing.T) {
	w := newOwnWorld(t)
	id := w.page("Viewed", "page")["id"].(string)
	w.sheet("ada", id, tableAlone())
	require.Equal(t, "page", w.node(id)["type"])

	status, out := w.legacyDrawer(id)

	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "drawer", w.node(id)["type"])
}
