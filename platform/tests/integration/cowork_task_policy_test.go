//go:build policyservice

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/identity"
)

const tasks = "/v1/orgs/acme/cowork/tasks"

// reason is the reason a refusal carries, or "".
func reason(out map[string]any) string {
	r, _ := out["reason"].(string)
	return r
}

// assign gives the task on a page to whom, over its last move, as who.
func (w *accessWorld) assign(who, id, to string) (int, map[string]any) {
	w.t.Helper()
	over := ""
	if status, out := w.as(who, http.MethodGet, pages+"/"+id+"/task", nil); status == http.StatusOK {
		over = out["last"].(map[string]any)["id"].(string)
	}
	return w.as(who, http.MethodPost, pages+"/"+id+"/task/moves", map[string]any{"move": "assign", "to": to, "over": over})
}

// TestDocumentAccess_ATaskGivenOpensItsPageAlone holds garam ADR-0377's
// sharing against the real policy: who is given a task on a page listed
// to others reads and writes that page, and none under it, beside it or
// above it.
func TestDocumentAccess_ATaskGivenOpensItsPageAlone(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	id := w.page("Merger", "page")["id"].(string)
	under, beside := w.child("Under", id)["id"].(string), w.page("Beside", "page")["id"].(string)
	w.listOnly(id)
	w.listOnly(beside)
	reads := func(page string) int {
		t.Helper()
		status, _ := w.as("bob", http.MethodGet, pages+"/"+page, nil)
		return status
	}
	require.Equal(t, http.StatusNotFound, reads(id), "control")

	status, out := w.assign("ada", id, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "edit", w.roleOf("bob", id))
	assert.Equal(t, http.StatusNotFound, reads(under))
	assert.Equal(t, http.StatusNotFound, reads(beside))
	_, tree := w.as("bob", http.MethodGet, nodes, nil)
	assert.False(t, mentions(tree, "Under") || mentions(tree, "Beside"), "%v", tree)

	// The list of a page above holds whom what is under it may be given
	// to: a task there opens nothing, and is not given.
	status, out = w.assign("ada", under, w.user("cy").String())
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.outside_list", reason(out))
	status, out = w.assign("ada", under, w.user("bob").String())
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, http.StatusNotFound, reads(under), "having the page above alone lists nobody under it")

	// Where everyone reads, only the page given is written.
	w.defaultRole("view")
	open := w.page("Open", "page")["id"].(string)
	low := w.child("Low", open)["id"].(string)
	status, out = w.assign("ada", open, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "edit", w.roleOf("bob", open))
	assert.Equal(t, "view", w.roleOf("bob", low))
}

// TestDocumentAccess_WhoMayNotShareAPageGivesItsTaskOnlyToWhoReachesIt
// holds that giving a task is not a way to share a page one may only
// edit.
func TestDocumentAccess_WhoMayNotShareAPageGivesItsTaskOnlyToWhoReachesIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Merger", "page")["id"].(string)
	w.shareWith(id, w.user("bob"), "edit")
	status, out := w.assign("bob", id, w.user("cy").String())
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.task_unshared", reason(out))
	assert.Equal(t, "view", w.roleOf("cy", id))
	status, out = w.as("bob", http.MethodPost, tasks, map[string]any{"title": "Ship", "parent": id, "assignee": w.user("cy").String()})
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.task_unshared", reason(out))

	status, out = w.assign("bob", id, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	status, out = w.assign("bob", id, w.user("ada").String())
	require.Equal(t, http.StatusOK, status, "ada writes it already: %v", out)
	status, out = w.assign("ada", id, w.user("cy").String())
	require.Equal(t, http.StatusOK, status, "ada may share it: %v", out)
	assert.Equal(t, "edit", w.roleOf("cy", id))
}

// TestDocumentAccess_ATaskTellsNothingToWhoMayNotReadIt holds that the
// title, the state and the assignee of a task reach nobody who may not
// read its page: not through a page that lists it, the tree, the task
// itself or where another task is made from it.
func TestDocumentAccess_ATaskTellsNothingToWhoMayNotReadIt(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	task := func(title string) string {
		t.Helper()
		status, out := w.as("ada", http.MethodPost, tasks, map[string]any{"title": title, "parent": w.page("Home", "page")["id"], "assignee": w.user("ada").String()})
		require.Equal(t, http.StatusCreated, status, out)
		return out["page"].(string)
	}
	hidden, open := task("Hidden budget"), task("Ship")
	w.listOnly(hidden)
	status, out := w.as("ada", http.MethodPost, pages, map[string]any{"title": "Plan", "body": "[](node:" + hidden + ")\n\n[](node:" + open + ")\n"})
	require.Equal(t, http.StatusCreated, status, out)
	path := pages + "/" + out["id"].(string) + "/tasks"

	_, out = w.as("ada", http.MethodGet, path, nil)
	require.True(t, mentions(out, "Hidden budget") && mentions(out, "Ship"), "control: %v", out)
	status, out = w.as("bob", http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, mentions(out, "Ship"), "%v", out)
	assert.False(t, mentions(out, "Hidden budget") || mentions(out, hidden), "%v", out)
	status, out = w.as("bob", http.MethodGet, nodes, nil)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, mentions(out, "Hidden budget") || mentions(out, hidden), "%v", out)
	status, out = w.as("bob", http.MethodGet, pages+"/"+hidden+"/task", nil)
	assert.Equal(t, http.StatusNotFound, status, out)

	from := func(page string) (int, map[string]any) {
		status, out := w.as("bob", http.MethodPost, tasks, map[string]any{"title": "Next", "origin": "page/" + page})
		delete(out, "requestId")
		return status, out
	}
	status, unread := from(hidden)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "cowork.origin", reason(unread))
	_, absent := from(uuid.NewString())
	assert.Equal(t, absent, unread, "one bob may not read is one that is not there")
	status, out = from(open)
	assert.Equal(t, http.StatusCreated, status, "control: %v", out)
}

// TestDocumentAccess_ABotAnswersNothingAskedOfItsOwner holds garam
// ADR-0377 decision 4: a bot that acts for its owner answers as itself.
func TestDocumentAccess_ABotAnswersNothingAskedOfItsOwner(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	status, out := w.as("bob", http.MethodPost, tasks, map[string]any{
		"title": "Ship", "assignee": w.user("ada").String(), "parent": w.page("Home", "page")["id"],
		"ask": map[string]any{"text": "Which?", "buttons": []any{map[string]any{"label": "A", "kind": "primary"}}},
	})
	require.Equal(t, http.StatusCreated, status, out)
	path := pages + "/" + out["page"].(string) + "/questions"
	_, out = w.as("bob", http.MethodGet, path, nil)
	path += "/" + out["questions"].([]any)[0].(map[string]any)["id"].(string) + "/answer"
	status, raw := w.asBot(http.MethodPost, path, map[string]any{"button": 0}, "iam:document.read", "iam:document.write")
	require.Equal(t, http.StatusForbidden, status, raw)
	var refusal map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &refusal))
	assert.Equal(t, "cowork.task_party", reason(refusal))
	status, out = w.as("ada", http.MethodPost, path, map[string]any{"button": 0})
	assert.Equal(t, http.StatusOK, status, "control: %v", out)
}

// TestDocumentAccess_AClustersBotReadsAndWorksItsOwnTasks holds a bot
// declared on a cluster to its own Inbox: by the token of its
// organization it lists the tasks given to it and moves them, and is
// told of no other bot's.
func TestDocumentAccess_AClustersBotReadsAndWorksItsOwnTasks(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	place := registrationWorld{pool: w.pool, org: orgRootGRN("acme")}
	cluster := instancesOf(t, w.pool, installConnector(t, place), 1)[0]
	runner, other := declareClusterBot(t, place, cluster, "runner"), declareClusterBot(t, place, cluster, "other")
	require.Eventually(t, func() bool { return len(outboxMarks(t, w.pool)) == 0 }, 10*time.Second, 50*time.Millisecond,
		"the service holds the bots")
	as := func(method, path string, body any, scope ...string) (int, map[string]any) {
		t.Helper()
		status, raw := w.asDelegated(identity.Delegation{Owner: place.org, Bot: runner, ClientID: cluster.String(), Scope: scope}, method, path, body)
		out := map[string]any{}
		require.NoError(t, json.Unmarshal([]byte(raw), &out), raw)
		return status, out
	}
	const read, write, send = "iam:document.read", "iam:document.write", "iam:message.send"
	list := func(bot string) string { return "/v1/orgs/acme/registered-bots/" + bot + "/cowork/tasks" }

	mine, theirs := w.page("Mine", "page")["id"].(string), w.page("Theirs", "page")["id"].(string)
	for id, bot := range map[string]string{mine: runner.String(), theirs: other.String()} {
		w.listOnly(id)
		status, out := w.assign("ada", id, bot)
		require.Equal(t, http.StatusOK, status, out)
	}
	status, out := as(http.MethodGet, list("runner"), nil, read)
	require.Equal(t, http.StatusOK, status, out)
	require.Len(t, out["tasks"], 1)
	task := out["tasks"].([]any)[0].(map[string]any)
	assert.Equal(t, mine, task["page"])
	assert.Equal(t, "yours", task["stage"])
	status, out = as(http.MethodGet, list("other"), nil, read)
	assert.Equal(t, http.StatusNotFound, status, "another bot's list: %v", out)
	assert.False(t, mentions(out, "Theirs"), "%v", out)
	status, out = as(http.MethodGet, list("runner"), nil, send)
	assert.Equal(t, http.StatusForbidden, status, "a token for messages alone: %v", out)

	status, out = as(http.MethodPost, pages+"/"+mine+"/task/moves",
		map[string]any{"move": "take", "over": task["last"].(map[string]any)["id"]}, write)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "doing", out["status"])
	status, _ = as(http.MethodGet, pages+"/"+theirs+"/task", nil, read)
	assert.Equal(t, http.StatusNotFound, status)

	// Its task's page is shared with it alone, so it puts nothing under
	// it; under a page shared with what is under it, it gives a task. It
	// has no person to give one for, or to manage one under no page.
	give := map[string]any{"title": "Look at it", "assignee": w.user("ada").String()}
	status, out = as(http.MethodPost, tasks, give, write, send)
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.no_manager", reason(out))
	give["parent"] = mine
	status, out = as(http.MethodPost, tasks, give, write, send)
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.page_only", reason(out))
	open := w.page("Open", "page")["id"].(string)
	w.shareWith(open, runner, "edit")
	give["parent"] = open
	status, out = as(http.MethodPost, tasks, give, write, send)
	require.Equal(t, http.StatusCreated, status, out)
	give["forOwner"] = true
	status, out = as(http.MethodPost, tasks, give, write, send)
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.for_owner", reason(out))
}

// TestDocumentAccess_ARevertGivesAPageBackOnlyAsAShareWould holds
// that a revert which sets an assignee opens the page to them, where
// whoever reverts may share it, and is refused where they may not.
func TestDocumentAccess_ARevertGivesAPageBackOnlyAsAShareWould(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("view")
	id := w.page("Merger", "page")["id"].(string)
	w.shareWith(id, w.user("bob"), "edit")
	status, out := w.assign("ada", id, w.user("cy").String())
	require.Equal(t, http.StatusOK, status, out)
	_, out = w.as("ada", http.MethodGet, pages+"/"+id, nil)
	was := out["version"]
	status, out = w.assign("ada", id, w.user("ada").String())
	require.Equal(t, http.StatusOK, status, out)
	w.shareWith(id, w.user("bob"), "edit")
	require.Equal(t, "view", w.roleOf("cy", id), "control")

	back := map[string]any{"version": was}
	status, out = w.as("bob", http.MethodPost, pages+"/"+id+"/revert", back)
	require.Equal(t, http.StatusForbidden, status, out)
	assert.Equal(t, "cowork.task_unshared", reason(out))
	assert.Equal(t, "view", w.roleOf("cy", id))
	status, out = w.as("ada", http.MethodPost, pages+"/"+id+"/revert", back)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "edit", w.roleOf("cy", id))
	_, out = w.as("cy", http.MethodGet, pages+"/"+id+"/task", nil)
	assert.Equal(t, w.user("cy").String(), out["assignee"].(map[string]any)["id"], "%v", out)
}
