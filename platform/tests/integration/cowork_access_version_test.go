//go:build policyservice

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	relaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam/lib/grn"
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
	_, held := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	status, out = w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": versionOf(held), "properties": map[string]any{"assignee": w.user("bob").String()}})
	require.Equal(t, http.StatusOK, status, "the calls took the page back: %v", out)
	w.mention(w.user("bob"), "Merger terms")
	tasks, notices := w.inbox("bob")
	require.True(t, mentions(tasks, "Merger"), "control: %v", tasks)
	require.True(t, mentions(notices, "Merger terms"), "control: %v", notices)
	require.Equal(t, float64(1), notices["unread"], "control")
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
	w.emptyInbox("bob")
	_, after := w.as("ada", http.MethodGet, pages+"/"+id, nil)
	assert.Equal(t, before["version"], after["version"], "nothing was changed")
}

// TestDocumentAccess_ABotsOwnerTakesItsMemoryBack holds garam's
// ADR-0363 decision 10 against the real policy: the member who
// registered a bot reads the past of a page of its memory and takes it
// back, and another member, an owner of the organization among them, is
// told of no such page, also where a permit lets them watch the bot.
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

	// The organization permits its owner to watch the bot, which opens
	// nothing of its memory (ADR-0393 decision 10).
	relay, at := relaygrpc.New(w.rp.client), policyrelay.Write{Writer: w.user("oli"), Org: acme, ID: "watch-the-bot"}
	require.NoError(t, relay.Create(ctx, at, "watch-the-bot", policyrelay.Body{Kind: policyrelay.KindPermit, Text: fmt.Sprintf(
		`permit (principal == Iam::User::%q, action == Iam::Action::"bot.watch", resource == Iam::Bot::%q);`, w.user("oli").String(), w.bot.GRN.String())}))
	require.NoError(t, relay.Activate(ctx, at))
	require.Eventually(t, func() bool {
		d, err := w.rp.asked.Evaluate(ctx, policydecision.Question{Subject: w.user("oli"), Action: org.ActionBotWatch, Resource: w.bot.GRN, Current: true})
		return err == nil && d.Allowed
	}, 10*time.Second, 50*time.Millisecond, "the control: they may watch it")

	path := pages + "/" + page.ID
	memory := "/v1/orgs/acme/cowork/memory-pages/" + w.bot.GRN.Identifier
	for _, at := range []string{memory, memory + "?q=mornings", memory + "/" + page.ID} {
		status, out := w.as("ada", http.MethodGet, at, nil)
		assert.Equal(t, http.StatusOK, status, "its owner: %s %v", at, out)
		for _, who := range []string{"bob", "oli"} {
			status, _ = w.as(who, http.MethodGet, at, nil)
			assert.Equal(t, http.StatusNotFound, status, who+" "+at)
		}
	}
	for _, who := range []string{"bob", "oli"} {
		status, _ := w.as(who, http.MethodGet, nodes+"/"+page.ID+"/export?format=markdown", nil)
		assert.Equal(t, http.StatusNotFound, status, who+" exports it")
		status, _ = w.as(who, http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, status, who+" reads it as a page")
		for _, c := range [][2]string{{http.MethodGet, "/versions"}, {http.MethodGet, "/blocks"}} {
			status, _ := w.as(who, c[0], path+c[1], nil)
			assert.Equal(t, http.StatusNotFound, status, who+c[1])
		}
		status, _ = w.as(who, http.MethodPost, path+"/revert", map[string]any{"version": 1})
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
// page's title reaches the inbox, as a task or as a notice, and is
// counted there, only while its reader may read the page.
func TestDocumentAccess_AnInboxItemGoesWithThePagesRead(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Merger", "page")
	id := page["id"].(string)
	status, out := w.as("ada", http.MethodPatch, pages+"/"+id+"/properties",
		map[string]any{"version": 1, "properties": map[string]any{"assignee": w.user("bob").String()}})
	require.Equal(t, http.StatusOK, status, out)
	named := w.mention(w.user("bob"), "Merger terms")
	tasks, notices := w.inbox("bob")
	assert.True(t, mentions(tasks, id), "%v", tasks)
	assert.True(t, mentions(notices, named) && mentions(notices, "mentioned"), "%v", notices)
	assert.False(t, mentions(notices, id), "what waits on bob is a task and no notice: %v", notices)
	assert.Equal(t, float64(1), notices["unread"])

	w.listOnly(id)
	tasks, notices = w.inbox("bob")
	assert.False(t, mentions(tasks, "Merger") || mentions(tasks, id), "%v", tasks)
	assert.True(t, mentions(notices, named), "control: the other page is still read: %v", notices)
	w.listOnly(named)
	w.emptyInbox("bob")
}

// mention makes a page ada writes that names who, and answers its ID.
func (w *accessWorld) mention(who grn.GRN, title string) string {
	w.t.Helper()
	status, out := w.as("ada", http.MethodPost, pages, map[string]any{"title": title, "body": "[@who](person:" + who.String() + ")\n"})
	require.Equal(w.t, http.StatusCreated, status, out)
	return out["id"].(string)
}

// inbox answers the open tasks and the notices of who.
func (w *accessWorld) inbox(who string) (tasks, notices map[string]any) {
	w.t.Helper()
	status, tasks := w.as(who, http.MethodGet, "/v1/me/cowork/tasks", nil)
	require.Equal(w.t, http.StatusOK, status, tasks)
	status, notices = w.as(who, http.MethodGet, "/v1/me/cowork/notices", nil)
	require.Equal(w.t, http.StatusOK, status, notices)
	return tasks, notices
}

// emptyInbox holds that nothing is listed to who, nor counted.
func (w *accessWorld) emptyInbox(who string) {
	w.t.Helper()
	tasks, notices := w.inbox(who)
	assert.Empty(w.t, tasks["tasks"])
	for name, n := range tasks["counts"].(map[string]any) {
		assert.Zero(w.t, n, name)
	}
	assert.Empty(w.t, notices["notices"])
	assert.Zero(w.t, notices["unread"])
}

// TestDocumentAccess_AMemorysPagesAreInNoTrash holds that a page of a
// bot's memory that goes with a revert of the one it is under is in
// neither trash list, whoever asks, comes back by a version alone, and
// is as one that is not there on the file's view.
func TestDocumentAccess_AMemorysPagesAreInNoTrash(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	ctx, acme := context.Background(), orgRootGRN("acme")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	was, now := "prefers mornings\n", "prefers evenings\n"
	page, err := store.Remember(ctx, acme, w.bot.GRN, document.NodeDraft{Title: "Lesson", Body: &was})
	require.NoError(t, err)
	child, err := store.Remember(ctx, acme, w.bot.GRN, document.NodeDraft{Title: "Later", Parent: page.ID})
	require.NoError(t, err)
	_, err = store.ChangeMemory(ctx, acme, w.bot.GRN, page.ID, document.NodeChange{Body: &now, Version: 1})
	require.NoError(t, err)
	mine := w.page("Mine", "page")["id"].(string)
	status, _ := w.as("ada", http.MethodDelete, pages+"/"+mine, nil)
	require.Equal(t, http.StatusOK, status)
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond,
		"the service holds the bot's home")

	path := pages + "/" + page.ID
	status, out := w.as("ada", http.MethodPost, path+"/revert", map[string]any{"version": 1, "under": true})
	require.Equal(t, http.StatusOK, status, out)
	_, err = store.MemoryNode(ctx, acme, w.bot.GRN, child.ID)
	require.ErrorIs(t, err, document.ErrUnknownNode, "the revert took it")

	for _, who := range []string{"ada", "bob", "oli"} {
		for at, rows := range map[string]string{pages + "?trashed=true": "pages", nodes + "?parent=/.trash": "nodes"} {
			status, out := w.as(who, http.MethodGet, at, nil)
			require.Equal(t, http.StatusOK, status, out)
			listed := []any{}
			for _, row := range out[rows].([]any) {
				listed = append(listed, row.(map[string]any)["id"])
			}
			assert.Equal(t, []any{mine}, listed, "%s %s", who, at)
		}
		status, _ = w.as(who, http.MethodPost, pages+"/"+child.ID+"/restore", map[string]any{})
		assert.Equal(t, http.StatusNotFound, status, who+" takes it out of a trash")
		missing, none := w.as(who, http.MethodPost, pages+"/"+uuid.NewString()+"/file/view", nil)
		status, out := w.as(who, http.MethodPost, path+"/file/view", nil)
		assert.Equal(t, missing, status, who)
		assert.Equal(t, http.StatusNotFound, status, who)
		if who != "ada" {
			assert.Equal(t, none, out, who+" is told nothing of it")
		}
	}
	status, out = w.as("ada", http.MethodPost, path+"/revert", map[string]any{"version": 2, "under": true})
	require.Equal(t, http.StatusOK, status, out)
	back, err := store.MemoryNode(ctx, acme, w.bot.GRN, child.ID)
	require.NoError(t, err, "a version brings it back")
	assert.Equal(t, "Later", back.Title)
}
