//go:build policyservice

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// notes has the run comment on a page.
func (r taskRun) notes(page string) (int, map[string]any) {
	r.t.Helper()
	return r.asRun(http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "noted"})
}

// A page everybody of the organization reads is wider than the task, so
// what the run writes there is asked of its owner first, once for the
// readers they were shown (garam ADR-0475 decision 18).
func TestTaskErrandWrites_TheTaskCountsAsReadForAPagesReaders(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)

	status, out := r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	require.Equal(t, "cowork.errand_readers", out["reason"])
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_comments`))
	q := r.asked("bob")
	assert.Equal(t, "readers", q["kind"])
	_, task := r.as("ada", http.MethodGet, r.of(r.task), nil)
	assert.Equal(t, true, q["task"], "%v", task["title"])
	assert.NotContains(t, q, "pages", "the task is no page")
	readers := q["readers"].([]any)
	require.Len(t, readers, 1)
	assert.Equal(t, "organization", readers[0].(map[string]any)["kind"])
	assert.Equal(t, []any{"let", "start_over"}, q["presses"])

	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	run := r.again()
	assert.Equal(t, false, run["fresh"])
	status, out = r.notes(page)
	require.Equal(t, http.StatusCreated, status, out)
	said := out
	require.NotNil(t, said["for"], "the comment says whom its bot wrote for: %v", said)
	_, listed := r.as("ada", http.MethodGet, nodes+"/"+page+"/comments", nil)
	comments := listed["comments"].([]any)
	require.Len(t, comments, 1)
	for _, field := range []string{"for", "name", "look", "bot"} {
		assert.Equal(t, said[field], comments[0].(map[string]any)[field], "%s, as it is read later", field)
	}
	status, out = r.as("ada", http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "how many?"})
	require.Equal(t, http.StatusCreated, status, out)
	status, out = r.asRun(http.MethodPost, nodes+"/"+page+"/comments",
		map[string]any{"thread": out["id"], "body": "counted"})
	require.Equal(t, http.StatusCreated, status, out)
	_, inbox := r.as("ada", http.MethodGet, "/v1/me/cowork/notices", nil)
	told := inbox["notices"].([]any)
	require.NotEmpty(t, told)
	by := told[0].(map[string]any)["by"].(map[string]any)
	assert.Equal(t, "Scout", by["name"], "%v", by)
	assert.Equal(t, said["look"], by["look"], "%v", by)
	assert.Equal(t, 2, countRows(t, r.pool, `SELECT count(*) FROM cowork_comments WHERE errand_id = $1`, r.errand))

	// An edit and a new page are the bot's too, and say whose.
	status, out = r.asRun(http.MethodPost, pages+"/"+page+"/edits", map[string]any{"version": 1, "blocks": []map[string]any{{"text": "found"}}})
	require.Equal(t, http.StatusOK, status, out)
	require.Equal(t, "applied", out["outcome"], out)
	status, out = r.asRun(http.MethodPost, pages, map[string]any{"parent": page, "title": "Notes", "body": "found"})
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, r.bot, out["author"])
	_, out = r.as("ada", http.MethodGet, pages+"/"+page+"/versions", nil)
	kept := out["versions"].([]any)[0].(map[string]any)
	require.Len(t, kept["errands"], 1, kept)
	on := kept["errands"].([]any)[0].(map[string]any)
	assert.Equal(t, said["for"], on["for"])
	assert.Equal(t, map[string]any{"id": r.bot, "name": "Scout", "bot": true, "look": said["look"]}, on["bot"])
	_, out = r.as("ada", http.MethodGet, pages+"/"+page+"/versions/"+fmt.Sprint(kept["version"]), nil)
	assert.Equal(t, kept["errands"], out["errands"], "one version, read alone")

	// A page under a linked one that some of the task's readers do not
	// read is none of the run's to write on.
	status, made := r.as("ada", http.MethodPost, pages, map[string]any{"parent": page, "title": "Narrow"})
	require.Equal(t, http.StatusCreated, status, made)
	narrow := made["id"].(string)
	r.adds("cy")
	status, out = r.as("ada", http.MethodPut, nodes+"/"+narrow+"/sharing", map[string]any{"listedOnly": true, "shares": []map[string]any{
		{"recipient": r.user("ada").String(), "role": "manage"}, {"recipient": r.user("bob").String(), "role": "edit"},
	}})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.notes(narrow)
	assert.Equal(t, http.StatusForbidden, status, out)
}

// A run writes on no page but those its task links and those under
// them, and on none its errand is over for.
func TestTaskErrandWrites_ARunWritesOnItsTasksPagesAlone(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page, other := r.topPage("Plan"), r.topPage("Other")
	r.links(page)
	status, out := r.notes(other)
	assert.Equal(t, http.StatusForbidden, status, out)

	// What a page it read is kept from is asked about with the task.
	r.shut("cy", page)
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.notes(page)
	require.Equal(t, http.StatusConflict, status, out)
	status, out = r.notes(page)
	assert.NotEqual(t, http.StatusCreated, status, "the run is over: %v", out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_comments`))
}

// beforeHold has then happen once a write is let through and before it
// is held to its task.
type beforeHold struct {
	task.Repository
	then func()
}

func (b beforeHold) HoldErrandRun(ctx context.Context, tx any, org grn.GRN, w task.ErrandWord) (task.ErrandHeld, error) {
	b.then()
	return b.Repository.HoldErrandRun(ctx, tx, org, w)
}

// A write is held, as it is kept, to what the task links then.
func TestTaskErrandWrites_AWriteIsHeldToItsTaskAsItIsKept(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)

	// The link is gone once the request's own checks passed.
	r.srv.WithTasks(beforeHold{Repository: r.tasks, then: func() {
		execSQL(t, r.pool, `DELETE FROM task_links WHERE task_id = $1`, r.task)
	}})
	status, out = r.asRun(http.MethodPost, pages+"/"+page+"/edits", map[string]any{"version": 1, "blocks": []map[string]any{{"text": "found"}}})
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_changes WHERE errand_id = $1`, r.errand))
}
