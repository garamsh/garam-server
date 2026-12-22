//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDocumentAccess_ASheetChangeErasesNoValueOfAPageItsEditorCannotWrite
// holds, on the page route and the old one, that taking a column away
// from a page erases its values in the pages under it the editor may
// write, each as a version, and leaves the value of a page they may not
// write as it was, out of sight until a column reads it again.
func TestDocumentAccess_ASheetChangeErasesNoValueOfAPageItsEditorCannotWrite(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	points := []any{map[string]any{"id": "points", "name": "points", "kind": "text"}}
	sheet := func(who, board string, columns []any) {
		t.Helper()
		_, page := w.as(who, http.MethodGet, pages+"/"+board, nil)
		status, out := w.as(who, http.MethodPut, pages+"/"+board+"/sheet", map[string]any{
			"version": versionOf(page), "sheet": map[string]any{"properties": columns, "views": page["sheet"].(map[string]any)["views"]},
		})
		require.Equal(t, http.StatusOK, status, out)
	}
	for name, take := range map[string]func(board string){
		"page route": func(board string) { sheet("bob", board, []any{}) },
		"old route": func(board string) {
			status, out := w.as("bob", http.MethodPatch, nodes+"/"+board, map[string]any{"drawer": map[string]any{"fields": []any{}}})
			require.Equal(t, http.StatusOK, status, out)
		},
	} {
		t.Run(name, func(t *testing.T) {
			board := w.page("Board", "page")["id"].(string)
			sheet("ada", board, points)
			card := func(title string) string {
				status, out := w.as("ada", http.MethodPost, pages, map[string]any{
					"title": title, "parent": board, "properties": map[string]any{"points": "three"},
				})
				require.Equal(t, http.StatusCreated, status, out)
				return out["id"].(string)
			}
			open, hidden, seen := card("Open"), card("Hidden"), card("Seen")
			w.list(hidden, true)
			w.list(seen, true, given{w.user("bob"), "view"})
			read := func(id string) (map[string]any, map[string]any) {
				_, page := w.as("ada", http.MethodGet, pages+"/"+id, nil)
				return page, page["properties"].(map[string]any)
			}
			before, _ := read(open)
			kept, values := read(hidden)
			require.Equal(t, "three", values["points"])

			take(board)

			after, values := read(open)
			assert.NotContains(t, values, "points", "a page bob writes loses the value")
			assert.Equal(t, versionOf(before)+1, versionOf(after), "as a version")
			status, versions := w.as("ada", http.MethodGet, pages+"/"+open+"/versions", nil)
			require.Equal(t, http.StatusOK, status)
			assert.True(t, mentions(versions, w.user("bob").String()), "by who took the column away: %v", versions)
			for _, id := range []string{hidden, seen} {
				now, values := read(id)
				assert.NotContains(t, values, "points", "no column reads it, so it is not shown")
				if id == hidden {
					assert.Equal(t, versionOf(kept), versionOf(now), "the page is not touched")
				}
				// It stands in the way of no save.
				status, out := w.as("ada", http.MethodPatch, pages+"/"+id, map[string]any{"version": versionOf(now), "title": "Renamed"})
				require.Equal(t, http.StatusOK, status, out)
				assert.False(t, mentions(out, "three"), "nor is it in what a save answers: %v", out)
				status, list := w.as("ada", http.MethodGet, pages+"?parent="+board, nil)
				require.Equal(t, http.StatusOK, status)
				assert.False(t, mentions(list, "three"), "nor in the list of the pages: %v", list)
			}

			sheet("ada", board, points)
			for _, id := range []string{hidden, seen} {
				_, values := read(id)
				assert.Equal(t, "three", values["points"], "the column back, the value is")
			}
			_, values = read(open)
			assert.NotContains(t, values, "points", "what was erased stays erased")
		})
	}
}
