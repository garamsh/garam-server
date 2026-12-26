//go:build policyservice

package integration_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const templates = "/v1/orgs/acme/cowork/templates"

// filled makes a folder of a title, a body and a property, holding one
// value, one comment and one page with a property of its own.
func (w *accessWorld) filled(title string) string {
	w.t.Helper()
	status, made := w.as("ada", http.MethodPost, pages, map[string]any{"title": title, "body": "## Agenda\n", "folder": true})
	require.Equal(w.t, http.StatusCreated, status, made)
	id := made["id"].(string)
	sheet := sheetOf(made)
	sheet["properties"] = []any{map[string]any{"id": "stage", "name": "Stage", "kind": "text"}}
	sheet["ownProperties"] = []any{map[string]any{"id": "owner", "name": "Owner", "kind": "text"}}
	status, out := w.sheet("ada", id, sheet)
	require.Equal(w.t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": versionOf(w.read(id)), "properties": map[string]any{"owner": "ada"}})
	require.Equal(w.t, http.StatusOK, status, out)
	w.child("Inside of "+title, id)
	status, out = w.as("ada", http.MethodPost, nodes+"/"+id+"/comments", map[string]any{"body": "why this"})
	require.Equal(w.t, http.StatusCreated, status, out)
	return id
}

// template saves the page id as a template as who.
func (w *accessWorld) template(who, id string) (int, map[string]any) {
	w.t.Helper()
	return w.as(who, http.MethodPost, pages, map[string]any{"templateOf": id})
}

// saved saves the page id as a template as ada and answers its id.
func (w *accessWorld) saved(id string) string {
	w.t.Helper()
	status, out := w.template("ada", id)
	require.Equal(w.t, http.StatusCreated, status, out)
	return out["id"].(string)
}

// lend lets bob view the template id beside its maker, who manages it.
func (w *accessWorld) lend(id string) {
	w.t.Helper()
	status, out := w.share(id, map[string]any{"shares": []map[string]any{
		{"recipient": w.user("ada").String(), "role": "manage"},
		{"recipient": w.user("bob").String(), "role": "view"},
	}})
	require.Equal(w.t, http.StatusOK, status, out)
}

// templateTitles is what the templates list answers who.
func (w *accessWorld) templateTitles(who, query string) ([]string, string) {
	w.t.Helper()
	status, out := w.as(who, http.MethodGet, templates+query, nil)
	require.Equal(w.t, http.StatusOK, status, out)
	next, _ := out["nextPageToken"].(string)
	return drawerTitles(out), next
}

// TestDocumentAccess_ATemplateIsAPageOfItsOwnAndItsMakers holds
// ADR-0436 decisions 1 to 3: what a template takes of the page it is
// saved from, that it starts as its maker's, and that a page started
// from it is an ordinary one.
func TestDocumentAccess_ATemplateIsAPageOfItsOwnAndItsMakers(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	source := w.filled("Minutes")
	before := w.read(source)

	id := w.saved(source)
	got := w.read(id)
	assert.NotEqual(t, source, id)
	assert.Equal(t, "Minutes", got["title"])
	assert.Equal(t, "## Agenda\n", got["body"], "no comment leaves a mark")
	assert.Equal(t, true, sheetOf(got)["asTemplate"], got)
	assert.NotEqual(t, true, sheetOf(got)["folder"], "a folder is saved not marked folder")
	assert.NotEqual(t, true, sheetOf(got)["drawer"], got)
	assert.Equal(t, sheetOf(before)["properties"], sheetOf(got)["properties"])
	assert.Equal(t, sheetOf(before)["ownProperties"], sheetOf(got)["ownProperties"])
	assert.Empty(t, got["properties"], "no values")
	_, comments := w.as("ada", http.MethodGet, nodes+"/"+id+"/comments", nil)
	assert.Empty(t, comments["comments"], comments)
	_, inside := w.as("ada", http.MethodGet, pages+"?parent="+id, nil)
	assert.Empty(t, drawerTitles(inside), "no pages inside")
	assert.Equal(t, before["version"], w.read(source)["version"], "the page saved from is not written")
	_, old := w.as("ada", http.MethodGet, nodes+"/"+id, nil)
	assert.NotEqual(t, "drawer", old["type"], "its definitions make it no folder to an older app: %v", old)

	status, _ := w.as("bob", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status, "narrowed to its maker")
	names, _ := w.templateTitles("bob", "")
	assert.Empty(t, names)
	status, out := w.as("bob", http.MethodPost, pages, map[string]any{"fromTemplate": id})
	assert.Equal(t, http.StatusNotFound, status, out)
	w.lend(id)
	names, _ = w.templateTitles("bob", "")
	assert.Equal(t, []string{"Minutes"}, names)

	status, started := w.as("bob", http.MethodPost, pages, map[string]any{"fromTemplate": id})
	require.Equal(t, http.StatusCreated, status, started)
	assert.Equal(t, "Minutes", started["title"])
	assert.Equal(t, "## Agenda\n", started["body"])
	assert.Equal(t, sheetOf(before)["properties"], sheetOf(started)["properties"])
	assert.NotEqual(t, true, sheetOf(started)["asTemplate"], started)
	_, listed := w.as("ada", http.MethodGet, pages, nil)
	assert.Equal(t, 2, strings.Count(strings.Join(drawerTitles(listed), " "), "Minutes"), "the page saved from and the one started: %v", listed)

	status, under := w.as("ada", http.MethodPost, pages, map[string]any{"fromTemplate": id, "parent": source})
	require.Equal(t, http.StatusCreated, status, under)
	assert.Equal(t, source, under["parent"])
}

// TestDocumentAccess_WhatMayNotBeSavedOrSentIsRefused holds ADR-0436
// decisions 2 and 4: the pages that are not saved, the callers that may
// not save, the fields that come with neither name, and that nothing
// goes under a template.
func TestDocumentAccess_WhatMayNotBeSavedOrSentIsRefused(t *testing.T) {
	w := newAccessWorld(t)
	w.seatedBot()
	w.defaultRole("edit")
	source := w.filled("Minutes")
	id := w.saved(source)
	refused := func(body map[string]any, why string) {
		status, out := w.as("ada", http.MethodPost, pages, body)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", why, out)
		assert.Equal(t, "cowork.template", out["reason"], "%s: %v", why, out)
	}

	status, file := w.as("ada", http.MethodPost, pages, map[string]any{"title": "Scan", "kind": "file"})
	require.Equal(t, http.StatusCreated, status, file)
	refused(map[string]any{"templateOf": file["id"]}, "a file page")
	_, reserved := w.as("ada", http.MethodGet, "/v1/orgs/acme/cowork/page-tree", nil)
	held := 0
	for _, p := range rows(reserved) {
		if p["reserved"] != nil && p["reserved"] != "" {
			held++
			refused(map[string]any{"templateOf": p["id"]}, "a reserved page")
		}
	}
	for _, extra := range []map[string]any{{"title": "x"}, {"parent": source}, {"body": "x"}, {"fromTemplate": id}} {
		body := map[string]any{"templateOf": source}
		for k, v := range extra {
			body[k] = v
		}
		refused(body, "with templateOf")
	}
	for _, extra := range []map[string]any{{"title": "x"}, {"body": "x"}, {"kind": "page"}, {"folder": true}} {
		body := map[string]any{"fromTemplate": id}
		for k, v := range extra {
			body[k] = v
		}
		refused(body, "with fromTemplate")
	}
	refused(map[string]any{"fromTemplate": source}, "a page that is no template")
	refused(map[string]any{"title": "Under", "parent": id}, "a page under a template")
	refused(map[string]any{"fromTemplate": id, "parent": id}, "started under a template")
	for _, m := range []struct{ page, parent string }{{source, id}, {id, source}} {
		status, out := w.as("ada", http.MethodPost, pages+"/"+m.page+"/move", map[string]any{"parent": m.parent})
		assert.Equal(t, http.StatusBadRequest, status, out)
		assert.Equal(t, "cowork.template", out["reason"], out)
	}

	status, out := w.template("bot", source)
	assert.Equal(t, http.StatusForbidden, status, "only a person saves one: %v", out)

	sheet := sheetOf(w.read(source))
	sheet["asTemplate"] = true
	sheet["properties"] = []any{map[string]any{"id": "later", "name": "Later", "kind": "text"}}
	status, out = w.sheet("ada", source, sheet)
	require.Equal(t, http.StatusOK, status, out)
	assert.NotEqual(t, true, sheetOf(w.read(source))["asTemplate"], "no sheet write makes one")
	sheet = sheetOf(w.read(id))
	delete(sheet, "asTemplate")
	sheet["properties"] = []any{map[string]any{"id": "later", "name": "Later", "kind": "text"}}
	status, out = w.sheet("ada", id, sheet)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, true, sheetOf(w.read(id))["asTemplate"], "nor unmakes one")
}

// TestDocumentAccess_NoListOfPagesHoldsOne holds ADR-0436 decision 4
// against every list a released app fills its screens from, and that
// the templates list and the trash do.
func TestDocumentAccess_NoListOfPagesHoldsOne(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	source := w.filled("Minutes")
	id := w.saved(source)
	w.lend(id)
	status, renamed := w.as("ada", http.MethodPatch, pages+"/"+id,
		map[string]any{"version": versionOf(w.read(id)), "title": "Form"})
	require.Equal(t, http.StatusOK, status, renamed)
	w.lend(source)
	for _, page := range []string{id, source} {
		status, out := w.as("ada", http.MethodPut, nodes+"/"+page+"/pin", nil)
		require.Less(t, status, 300, out)
	}

	for _, path := range []string{
		pages, "/v1/orgs/acme/cowork/page-tree", pages + "?recent=true", "/v1/orgs/acme/cowork/pins", "/v1/orgs/acme/cowork/pinned-pages",
		"/v1/orgs/acme/cowork/page-search?q=Agenda", "/v1/orgs/acme/cowork/search?q=Agenda", nodes, "/v1/orgs/acme/cowork/tree",
	} {
		status, _, out := w.do("ada", http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, status, "%s: %v", path, out)
		raw := toJSON(t, out)
		assert.Contains(t, raw, source, "%s shows the page saved from", path)
		assert.NotContains(t, raw, id, "%s", path)
	}
	status, out := w.as("bob", http.MethodGet, "/v1/me/cowork/shared", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Contains(t, toJSON(t, out), "Minutes", "the page shared is shared with bob")
	assert.NotContains(t, toJSON(t, out), "Form", "and the template is not")

	other := w.child("Another", "")
	status, out = w.template("ada", other["id"].(string))
	require.Equal(t, http.StatusCreated, status, out)
	first, next := w.templateTitles("ada", "?pageSize=1")
	require.NotEmpty(t, next)
	second, end := w.templateTitles("ada", "?pageSize=1&pageToken="+next)
	assert.Equal(t, []string{"Another", "Form"}, append(first, second...), "by title")
	assert.Empty(t, end)
	_, listed := w.as("ada", http.MethodGet, templates, nil)
	for _, p := range rows(listed) {
		assert.Empty(t, p["body"], "without bodies")
	}

	status, out = w.as("ada", http.MethodDelete, pages+"/"+id, nil)
	require.Less(t, status, 300, out)
	names, _ := w.templateTitles("ada", "")
	assert.Equal(t, []string{"Another"}, names)
	_, trash := w.as("ada", http.MethodGet, pages+"?trashed=true", nil)
	assert.Contains(t, toJSON(t, trash), id, "found in trash")
}

// toJSON is out as the answer wrote it.
func toJSON(t *testing.T, out map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	return string(raw)
}

// TestDocumentAccess_ATemplateListTokenNamesOnlyWhatItsReaderReads
// pages a list mixed with templates the caller may not read.
func TestDocumentAccess_ATemplateListTokenNamesOnlyWhatItsReaderReads(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	var hidden []string
	var lent []string
	want := []string{}
	for _, title := range []string{"A secret", "B secret", "C lent", "D secret", "E lent", "F secret", "G secret", "H lent", "I secret"} {
		page := w.child(title, "")
		id := w.saved(page["id"].(string))
		if strings.HasSuffix(title, "lent") {
			w.lend(id)
			lent = append(lent, id)
			want = append(want, title)
		} else {
			hidden = append(hidden, id, title)
		}
	}

	var got, tokens []string
	for query := "?pageSize=1"; ; {
		names, next := w.templateTitles("bob", query)
		got = append(got, names...)
		if next == "" {
			break
		}
		tokens = append(tokens, next)
		query = "?pageSize=1&pageToken=" + next
		require.Less(t, len(tokens), 10, "the list ends")
	}
	assert.Equal(t, want, got, "every one bob reads")
	require.NotEmpty(t, tokens)
	for _, token := range tokens {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		require.NoError(t, err)
		for _, secret := range hidden {
			assert.NotContains(t, string(raw), secret)
		}
		assert.NotContains(t, string(raw), "lent", "no title at all")
	}

	// The page a token names is gone, so the caller starts again.
	_, next := w.templateTitles("bob", "?pageSize=1")
	status, out := w.as("ada", http.MethodDelete, pages+"/"+lent[0], nil)
	require.Less(t, status, 300, out)
	status, out = w.as("bob", http.MethodGet, templates+"?pageSize=1&pageToken="+next, nil)
	assert.Equal(t, http.StatusBadRequest, status, out)
}
