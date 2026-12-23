//go:build policyservice

package integration_test

import (
	"fmt"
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

// ownSheet is a sheet with no field for the children and the properties
// own for the page itself.
func ownSheet(own ...any) map[string]any {
	return map[string]any{"properties": []any{}, "views": []any{}, "ownProperties": append([]any{}, own...)}
}

func textField(id, name string) map[string]any {
	return map[string]any{"id": id, "name": name, "kind": "text"}
}

// ownWorld is a world whose members edit, with what the tests below do
// to a page.
type ownWorld struct{ *accessWorld }

func newOwnWorld(t *testing.T) ownWorld {
	w := ownWorld{newAccessWorld(t)}
	w.defaultRole("edit")
	return w
}

func (w ownWorld) read(id string) map[string]any {
	status, page := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	require.Equal(w.t, http.StatusOK, status, page)
	return page
}

func (w ownWorld) write(who, method, id, path string, body map[string]any) map[string]any {
	body["version"] = versionOf(w.read(id))
	status, out := w.as(who, method, pages+"/"+id+path, body)
	require.Equal(w.t, http.StatusOK, status, out)
	return out
}

func (w ownWorld) sheet(who, id string, sheet map[string]any) {
	w.write(who, http.MethodPut, id, "/sheet", map[string]any{"sheet": sheet})
}

func (w ownWorld) set(who, id string, values map[string]any) {
	w.write(who, http.MethodPatch, id, "/properties", map[string]any{"properties": values})
}

func (w ownWorld) node(id string) map[string]any {
	status, node := w.as("ada", http.MethodGet, nodes+"/"+id, nil)
	require.Equal(w.t, http.StatusOK, status, node)
	return node
}

func (w ownWorld) values(id string) map[string]any {
	values, _ := w.read(id)["properties"].(map[string]any)
	return values
}

func (w ownWorld) owned(id string) []any {
	sheet, _ := w.read(id)["sheet"].(map[string]any)
	own, _ := sheet["ownProperties"].([]any)
	return own
}

// TestDocumentAccess_APageAtTheTopWithItsOwnPropertiesIsNoDrawer holds
// that the node API answers the type a page had before it was given a
// property of its own, a drawer with no field among them.
func TestDocumentAccess_APageAtTheTopWithItsOwnPropertiesIsNoDrawer(t *testing.T) {
	w := newOwnWorld(t)
	budget := textField("budget", "Budget")
	cases := []struct {
		title, want string
		values      map[string]any
	}{
		{"Plain", "page", nil},
		{"Task", "todo", map[string]any{"status": "planned"}},
		{"Meeting", "schedule", map[string]any{"when": map[string]any{"start": "2027-01-04"}}},
	}
	for _, c := range cases {
		id := w.page(c.title, "page")["id"].(string)
		if c.values != nil {
			w.set("ada", id, c.values)
		}
		w.sheet("ada", id, ownSheet(budget))
		assert.Equal(t, c.want, w.node(id)["type"], c.title)
		assert.Nil(t, w.node(id)["drawer"], c.title)
		status, versions := w.as("ada", http.MethodGet, nodes+"/"+id+"/versions", nil)
		require.Equal(t, http.StatusOK, status, versions)
		assert.NotContains(t, fmt.Sprint(versions), "drawer", c.title)
	}

	id := w.page("Contracts", "page")["id"].(string)
	marked := ownSheet()
	marked["drawer"] = true
	w.sheet("ada", id, marked)
	with := ownSheet(budget)
	with["drawer"] = true
	w.sheet("ada", id, with)
	assert.Equal(t, "drawer", w.node(id)["type"], "a drawer with no field stays one")
}

// TestDocumentAccess_AValueOfAPagesOwnPropertyComesBack holds that a
// revert and a take-back that bring a property of the page's own back
// bring its value with it, and that neither takes away a property under
// a value someone else wrote.
func TestDocumentAccess_AValueOfAPagesOwnPropertyComesBack(t *testing.T) {
	w := newOwnWorld(t)
	budget := textField("budget", "Budget")
	ada := w.user("ada").String()
	id := w.page("Plans", "page")["id"].(string)
	before := versionOf(w.read(id))
	w.sheet("ada", id, ownSheet(budget))
	w.set("ada", id, map[string]any{"budget": "ten"})
	held := versionOf(w.read(id))
	w.sheet("ada", id, ownSheet())
	require.Empty(t, w.values(id))

	takeBack := func(since any) []any {
		status, out := w.as("ada", http.MethodPost, pages+"/"+id+"/take-back",
			map[string]any{"principal": ada, "since": since})
		require.Equal(t, http.StatusOK, status, out)
		kept, _ := out["kept"].([]any)
		return kept
	}
	assert.Empty(t, takeBack(held))
	assert.Equal(t, "ten", w.values(id)["budget"], "the take-back")

	w.sheet("ada", id, ownSheet())
	status, out := w.as("ada", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": held})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "ten", w.values(id)["budget"], "the revert")
	assert.Equal(t, "page", w.node(id)["type"], "a reverted page is no drawer")

	w.set("bob", id, map[string]any{"budget": "twelve"})
	assert.Contains(t, takeBack(before), "ownProperty:budget")
	assert.Len(t, w.owned(id), 1, "the property stays under bob's value")
	assert.Equal(t, "twelve", w.values(id)["budget"])
}

// TestDocumentAccess_APagesOwnPropertiesUnderAParent holds what a page
// that kept properties of its own has once it is under another: the
// parent's changes take no value of its own, and where both name a
// field alike the node API reads and writes the parent's.
func TestDocumentAccess_APagesOwnPropertiesUnderAParent(t *testing.T) {
	w := newOwnWorld(t)
	id := w.page("Plans", "page")["id"].(string)
	w.sheet("ada", id, ownSheet(textField("budget", "Budget"), textField("note", "Note")))
	w.set("ada", id, map[string]any{"budget": "own", "note": "kept"})

	parent := w.page("Projects", "page")["id"].(string)
	fields := func(f ...any) map[string]any {
		return map[string]any{"properties": append([]any{}, f...), "views": []any{}}
	}
	stage := textField("stage", "Stage")
	cost := textField("cost", "Budget")
	w.sheet("ada", parent, fields(stage, cost))
	status, out := w.as("ada", http.MethodPost, pages+"/"+id+"/move", map[string]any{"parent": parent})
	require.Equal(t, http.StatusOK, status, out)
	w.set("ada", id, map[string]any{"stage": "open", "cost": "parent"})

	for range 8 {
		assert.Equal(t, "parent", w.node(id)["properties"].(map[string]any)["Budget"])
	}
	status, out = w.as("ada", http.MethodPatch, nodes+"/"+id, map[string]any{
		"version": versionOf(w.read(id)), "properties": map[string]any{"Budget": "written"},
	})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "written", w.values(id)["cost"])
	assert.Equal(t, "own", w.values(id)["budget"])

	w.sheet("ada", parent, fields(cost))
	assert.Equal(t, map[string]any{"budget": "own", "note": "kept", "cost": "written"}, w.values(id))
}
