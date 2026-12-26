package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// TestCoworkFolder_TheOldNameAloneIsStillTaken holds that an app from
// before ADR-0439, which says drawer alone, marks, unmarks and is told
// apart by the old name, and that every answer carries both.
func TestCoworkFolder_TheOldNameAloneIsStillTaken(t *testing.T) {
	h := newCoworkHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true})
	require.Equal(t, http.StatusCreated, status, made)
	id := made["id"].(string)
	assert.Equal(t, true, sheetOf(made)["drawer"], made)
	assert.Equal(t, true, sheetOf(made)["folder"], made)

	status, out := h.mark("ada", id, false)
	require.Equal(t, http.StatusOK, status, out)
	assert.False(t, isMarked(h.read(id)))
	assert.NotEqual(t, true, sheetOf(h.read(id))["folder"])
	status, out = h.mark("ada", id, true)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, true, sheetOf(h.read(id))["folder"])

	_, _, list := h.do("ada", http.MethodGet, drawerPages, nil)
	assert.Equal(t, true, list["drawers"], list)
	assert.Equal(t, true, list["folders"], list)

	file := h.page("Scan", "file")["id"].(string)
	status, _, out = h.do("ada", http.MethodPost, drawerPages, map[string]any{"drawer": true, "parent": file})
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.drawer", out["reason"], out)
	status, _, out = h.do("ada", http.MethodPost, drawerPages, map[string]any{"folder": true, "parent": file})
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.folder", out["reason"], out)
}

// TestCoworkFolder_TwoNamesThatDifferAreRefused holds that neither a new
// page nor a written sheet is settled by one of two differing names.
func TestCoworkFolder_TwoNamesThatDifferAreRefused(t *testing.T) {
	h := newCoworkHTTP(t)
	for _, body := range []map[string]any{{"folder": true, "drawer": false}, {"folder": false, "drawer": true}} {
		status, _, out := h.do("ada", http.MethodPost, drawerPages, body)
		assert.Equal(t, http.StatusBadRequest, status, "%v: %v", body, out)
		assert.Equal(t, "cowork.folder", out["reason"], out)
	}

	id := h.page("Contracts", "page")["id"].(string)
	sheet := sheetOf(h.read(id))
	sheet["folder"], sheet["drawer"] = true, false
	status, out := h.sheet("ada", id, sheet)
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.folder", out["reason"], out)
	assert.False(t, isMarked(h.read(id)), "nothing was written")
}

// TestCoworkFolder_AnOldVersionIsPutBack holds that taking back a
// marking takes the mark off under both names, and that taking back an
// unmarking puts it on under both.
func TestCoworkFolder_AnOldVersionIsPutBack(t *testing.T) {
	h := newCoworkHTTP(t)
	id := h.page("Contracts", "page")["id"].(string)
	takeBack := func(since int) {
		t.Helper()
		ada := grn.New(grn.RootOwner, user.ServiceType, "ada").String()
		status, _, out := h.do("ada", http.MethodPost, drawerPages+"/"+id+"/take-back",
			map[string]any{"principal": ada, "since": since})
		require.Equal(t, http.StatusOK, status, out)
	}
	mark := func(on bool) int {
		t.Helper()
		sheet := sheetOf(h.read(id))
		if sheet == nil {
			sheet = map[string]any{}
		}
		delete(sheet, "drawer")
		sheet["folder"] = on
		status, out := h.sheet("ada", id, sheet)
		require.Equal(t, http.StatusOK, status, out)
		return versionOf(out)
	}

	unmarked := versionOf(h.read(id))
	marked := mark(true)
	takeBack(unmarked)
	assert.NotEqual(t, true, sheetOf(h.read(id))["folder"])
	assert.NotEqual(t, true, sheetOf(h.read(id))["drawer"])

	marked = mark(true)
	mark(false)
	takeBack(marked)
	assert.Equal(t, true, sheetOf(h.read(id))["folder"])
	assert.Equal(t, true, sheetOf(h.read(id))["drawer"])
}

// TestCoworkFolder_StandsAtAnyDepth holds that a folder is made and
// marked under a page, and that the latest pages leave out a folder at
// any depth and keep a file that lies in one (ADR-0439 decision 6).
func TestCoworkFolder_StandsAtAnyDepth(t *testing.T) {
	h := newCoworkHTTP(t)
	top := h.page("Contracts", "page")["id"].(string)
	status, _, made := h.do("ada", http.MethodPost, drawerPages, map[string]any{"folder": true, "parent": top})
	require.Equal(t, http.StatusCreated, status, made)
	inner := made["id"].(string)
	assert.True(t, isMarked(h.read(inner)))

	status, _, plain := h.do("ada", http.MethodPost, drawerPages, map[string]any{"parent": inner})
	require.Equal(t, http.StatusCreated, status, plain)
	marked := plain["id"].(string)
	status, out := h.mark("ada", marked, true)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, isMarked(h.read(marked)))

	status, _, kept := h.do("ada", http.MethodPost, drawerPages, map[string]any{"parent": inner, "title": "Notes"})
	require.Equal(t, http.StatusCreated, status, kept)

	status, _, list := h.do("ada", http.MethodGet, drawerPages+"?recent=true", nil)
	require.Equal(t, http.StatusOK, status, list)
	ids := []string{}
	for _, p := range list["pages"].([]any) {
		ids = append(ids, p.(map[string]any)["id"].(string))
	}
	assert.NotContains(t, ids, inner)
	assert.NotContains(t, ids, marked)
	assert.Contains(t, ids, kept["id"])
}
