//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
)

// The cases here hold ADR-0380 against the real policy service: the
// operations that change a page by its blocks and take changes back ask
// for the pages they change.

func TestDocumentAccess_AReaderReadsBlocksAndChangesNothing(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Plans", "page")
	path := pages + "/" + page["id"].(string)
	status, out := w.as("bob", http.MethodGet, path+"/blocks", nil)
	require.Equal(t, http.StatusOK, status, out)
	calls := []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, "/edits", map[string]any{"version": 1, "blocks": []any{map[string]any{"text": "x"}}}},
		{http.MethodPost, "/revert", map[string]any{"version": 1}},
		{http.MethodPost, "/take-back", map[string]any{"principal": w.user("ada").String(), "since": 1}},
		{http.MethodPut, "/versions/1/name", map[string]any{"name": "mine"}},
	}
	for _, c := range calls {
		status, _ = w.as("bob", c.method, path+c.path, c.body)
		refused(t, status, c.path)
	}
	w.defaultRole("edit")
	for _, c := range calls {
		status, out = w.as("bob", c.method, path+c.path, c.body)
		assert.Equal(t, http.StatusOK, status, "%s: %v", c.path, out)
	}
	hidden := w.page("Hidden budget", "page")
	w.listOnly(hidden["id"].(string))
	status, _ = w.as("bob", http.MethodGet, pages+"/"+hidden["id"].(string)+"/blocks", nil)
	refused(t, status, "a page not shared with them")
}

// TestDocumentAccess_ARevertOverARestrictedPageIsRefusedWithoutItsTitle
// holds that taking a page back with what is under it follows the rule
// its trash does: a page under it the caller may not write stops it.
func TestDocumentAccess_ARevertOverARestrictedPageIsRefusedWithoutItsTitle(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	top := w.page("Plans", "page")
	id := top["id"].(string)
	hidden := w.child("Hidden budget", id)
	hiddenID := hidden["id"].(string)
	w.listOnly(hiddenID)
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id, map[string]any{"version": 1, "body": "later"})
	require.Equal(t, http.StatusOK, status, out)
	at := out["changedAt"]

	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1, "under": true})
	refused(t, status, "a page under it is not theirs to take back")
	assert.False(t, mentions(out, "Hidden budget"), "the refusal names no title")
	assert.False(t, mentions(out, hiddenID), "nor its id")
	_, out = w.as("ada", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, "later", out["body"], "nothing went back")

	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1})
	require.Equal(t, http.StatusOK, status, "the page alone is theirs: %v", out)
	assert.False(t, mentions(out, hiddenID))
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"version": 1, "under": true})
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(out, hiddenID), "ada may write it, and it was made since")

	// One in the trash is still not theirs to bring back.
	status, _ = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", map[string]any{"at": at, "under": true})
	refused(t, status, "a restricted page in the trash")
}

// TestDocumentAccess_ASheetGoesBackOnlyOverChildrenTheCallerMayWrite
// holds that a parent's sheet taken back erases no value of a restricted
// child the caller may not write, that neither way back says there is
// one, and that the value is shown again once a column reads it.
func TestDocumentAccess_ASheetGoesBackOnlyOverChildrenTheCallerMayWrite(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	top := w.page("Plans", "page")
	id := top["id"].(string)
	hidden := w.child("Hidden budget", id)
	hiddenID := hidden["id"].(string)
	column := func() {
		t.Helper()
		_, page := w.as("bob", http.MethodGet, pages+"/"+id, nil)
		status, out := w.as("bob", http.MethodPut, pages+"/"+id+"/sheet", map[string]any{"version": versionOf(page), "sheet": map[string]any{
			"properties": []any{map[string]any{"id": "size", "name": "Size", "kind": "text"}}, "views": []any{},
		}})
		require.Equal(t, http.StatusOK, status, out)
	}
	child := func() (int, any) {
		t.Helper()
		_, page := w.as("ada", http.MethodGet, pages+"/"+hiddenID, nil)
		return versionOf(page), page["properties"].(map[string]any)["size"]
	}
	column()
	status, out := w.as("ada", http.MethodPatch, pages+"/"+hiddenID+"/properties",
		map[string]any{"version": 1, "properties": map[string]any{"size": "L"}})
	require.Equal(t, http.StatusOK, status, out)
	w.listOnly(hiddenID)
	version, size := child()
	require.Equal(t, "L", size)

	calls := map[string]map[string]any{
		"/revert":    {"version": 1},
		"/take-back": {"principal": w.user("bob").String(), "since": 1},
	}
	for path, body := range calls {
		status, out = w.as("bob", http.MethodPost, pages+"/"+id+path, body)
		require.Equal(t, http.StatusOK, status, "%s: %v", path, out)
		assert.False(t, mentions(out, "Hidden budget") || mentions(out, hiddenID), "%v", out)
		now, size := child()
		assert.Nil(t, size, "%s: no column reads it", path)
		assert.Equal(t, version, now, "%s: the page is not touched", path)
		column()
		_, size = child()
		assert.Equal(t, "L", size, "%s: the column back, the value is", path)
	}
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/revert", calls["/revert"])
	require.Equal(t, http.StatusOK, status, "ada may write both: %v", out)
	column()
	now, size := child()
	assert.Nil(t, size, "what was erased stays erased")
	assert.Greater(t, now, version, "as a version")
}

// TestDocumentAccess_ASuspendedMemberIsRefusedAPagesPastAndTheirInbox
// holds that a suspended member makes none of the operations on a
// page's blocks and its past, whatever the page gives them, and is told
// nothing of it.
func TestDocumentAccess_ASuspendedMemberIsRefusedAPagesPastAndTheirInbox(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	w.shareWith(id, w.user("bob"), "manage")
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": 1, "properties": map[string]any{"assignee": w.user("bob").String()}})
	require.Equal(t, http.StatusOK, status, out)
	calls := []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodGet, "/blocks", nil},
		{http.MethodPost, "/edits", map[string]any{"version": 2, "blocks": []any{map[string]any{"text": "x"}}}},
		{http.MethodPost, "/revert", map[string]any{"version": 1}},
		{http.MethodPost, "/take-back", map[string]any{"principal": w.user("ada").String(), "since": 1}},
		{http.MethodPut, "/versions/1/name", map[string]any{"name": "mine"}},
	}
	for _, c := range calls {
		status, out = w.as("bob", c.method, pages+"/"+id+c.path, c.body)
		require.Equal(t, http.StatusOK, status, "control: %s: %v", c.path, out)
	}
	_, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	require.True(t, mentions(out, "Merger"), "control: %v", out)
	_, before := w.as("ada", http.MethodGet, pages+"/"+id, nil)

	_, err := orgpg.New(w.pool).SuspendMember(context.Background(), orgRootGRN("acme"), w.user("bob"), org.RoleMember)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond,
		"the service holds the suspension")
	for _, c := range calls {
		status, out = w.as("bob", c.method, pages+"/"+id+c.path, c.body)
		refused(t, status, c.path)
		assert.False(t, mentions(out, "Merger"), "%v", out)
	}
	_, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	assert.False(t, mentions(out, "Merger") || mentions(out, id), "%v", out)
	_, after := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, before["version"], after["version"], "nothing was changed")
}

// TestDocumentAccess_ABotsOwnerTakesItsMemoryBack holds garam's
// ADR-0363 decision 10 against the real policy: the member who
// registered a bot reads the past of a page of its memory and takes it
// back, and another member, an owner of the organization among them, is
// told of no such page.
func TestDocumentAccess_ABotsOwnerTakesItsMemoryBack(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	ctx, acme := context.Background(), orgRootGRN("acme")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	was, now := "prefers mornings\n", "prefers evenings\n"
	page, err := store.Remember(ctx, acme, w.bot.GRN, document.NodeDraft{Title: "Lesson", Body: &was})
	require.NoError(t, err)
	_, err = store.ChangeMemory(ctx, acme, w.bot.GRN, page.ID, document.NodeChange{Body: &now, Version: 1})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond,
		"the service holds the bot's home")

	path := pages + "/" + page.ID
	for _, who := range []string{"bob", "oli"} {
		for _, c := range [][2]string{{http.MethodGet, "/versions"}, {http.MethodGet, "/blocks"}} {
			status, _ := w.as(who, c[0], path+c[1], nil)
			assert.Equal(t, http.StatusNotFound, status, who+c[1])
		}
		status, _ := w.as(who, http.MethodPost, path+"/revert", map[string]any{"version": 1})
		assert.Equal(t, http.StatusNotFound, status, who)
	}
	status, out := w.as("ada", http.MethodGet, path+"/versions", nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("ada", http.MethodPost, path+"/revert", map[string]any{"version": 1})
	require.Equal(t, http.StatusOK, status, out)
	n, err := store.MemoryNode(ctx, acme, w.bot.GRN, page.ID)
	require.NoError(t, err)
	assert.Equal(t, was, n.Body)
	assert.Equal(t, w.user("ada").String(), n.Editor)
}

// TestDocumentAccess_AnInboxItemGoesWithThePagesRead holds that a
// page's title reaches the inbox only while its reader may read the
// page.
func TestDocumentAccess_AnInboxItemGoesWithThePagesRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": 1, "properties": map[string]any{"assignee": w.user("bob").String()}})
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(out, "You are named on Merger"), "%v", out)

	w.listOnly(id)
	status, out = w.as("bob", http.MethodGet, "/v1/me/org-mail", nil)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, mentions(out, "Merger"), "%v", out)
	assert.False(t, mentions(out, id))
}
