//go:build policyservice

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam/lib/grn"
)

// newTaskReader is newTaskRunSaying with a token that reads documents
// too.
func newTaskReader(t *testing.T, said map[string]any) taskRun {
	t.Helper()
	return reading(t, newTaskRunSaying(t, said))
}

// reading is r with a token that reads and writes documents too.
func reading(t *testing.T, r taskRun) taskRun {
	t.Helper()
	r.srv.WithService(orgservice.Cowork, r.store)
	status, out := r.exchanges(taskScopes+" iam:document.read iam:document.write", r.signing)
	require.Equal(t, http.StatusOK, status, out)
	r.held = heldToken{token: out["access_token"].(string), key: r.signing}
	return r
}

// topPage makes a page at the top as ada and answers its ID.
func (r taskRun) topPage(title string) string {
	r.t.Helper()
	status, out := r.as("ada", http.MethodPost, pages, map[string]any{"title": title})
	require.Equal(r.t, http.StatusCreated, status, out)
	return out["id"].(string)
}

// links has the task link the pages ids, as the move leaves a task. The
// server takes no link of a request yet.
func (r taskRun) links(ids ...string) {
	r.t.Helper()
	for _, id := range ids {
		execSQL(r.t, r.pool, `INSERT INTO task_links (org_grn, task_id, service, target) VALUES ($1, $2, 'cowork', $3)`,
			orgRootGRN("acme").String(), r.task, grn.New("acme", "document", id).String())
	}
}

// read is what the run has read under its task.
func (r taskRun) read() []string {
	r.t.Helper()
	rows, err := r.pool.Query(context.Background(),
		`SELECT page_id::text FROM cowork_errand_reads WHERE node_id = $1 ORDER BY page_id`, r.task)
	require.NoError(r.t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		require.NoError(r.t, rows.Scan(&id))
		out = append(out, id)
	}
	require.NoError(r.t, rows.Err())
	return out
}

// shown is the state of each preview getTask answers the run, by the
// page it links.
func (r taskRun) shown() map[string]any {
	r.t.Helper()
	status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	states := map[string]any{}
	for _, p := range out["previews"].([]any) {
		preview := p.(map[string]any)
		link, err := grn.Parse(preview["link"].(string))
		require.NoError(r.t, err)
		states[link.Identifier] = preview["state"]
	}
	return states
}

// TestTaskErrandPages_ARunReadsWhatItsTaskLinksAndEverybodyInItMay holds
// garam ADR-0475 decision 18.
func TestTaskErrandPages_ARunReadsWhatItsTaskLinksAndEverybodyInItMay(t *testing.T) {
	r := newTaskReader(t, nil)
	linked, apart, narrow := r.topPage("Plan"), r.topPage("Apart"), r.topPage("Narrow")
	under := r.child("Under", linked)["id"].(string)
	// Ada, who asked for the task, is in it, and is not on this list.
	r.listOnly(narrow, "bob")
	_, now := r.as("ada", http.MethodGet, r.of(r.task), nil)
	status, out := r.as("ada", http.MethodPut, r.of(r.task)+"/readers",
		map[string]any{"version": now["version"], "readers": []string{r.user("cy").String()}})
	require.Equal(t, http.StatusOK, status, out)
	r.listOnly(r.child("Some", linked)["id"].(string), "bob")
	r.links(linked, narrow)
	assert.Empty(t, r.read(), "nothing is read before it is asked for")

	assert.Equal(t, map[string]any{linked: "read", narrow: "hidden"}, r.shown())
	assert.Equal(t, []string{linked}, r.read(), "a page it was shown counts as read")

	for _, id := range []string{linked, under} {
		status, out = r.asRun(http.MethodGet, pages+"/"+id, nil)
		assert.Equal(t, http.StatusOK, status, out)
	}
	for name, id := range map[string]string{
		"a page the task links that cy may not read": narrow,
		"a page it does not link":                    apart,
		"a page there is none of":                    uuid.NewString(),
	} {
		status, out = r.asRun(http.MethodGet, pages+"/"+id, nil)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", name, out)
	}
	assert.ElementsMatch(t, []string{linked, under}, r.read())

	status, out = r.asRun(http.MethodGet, pages+"?parent="+linked, nil)
	require.Equal(t, http.StatusOK, status, out)
	titles := []any{}
	for _, p := range out["pages"].([]any) {
		titles = append(titles, p.(map[string]any)["title"])
	}
	assert.Equal(t, []any{"Under"}, titles)

	// A policy of the organization's own shuts one in the task out.
	r.guards("cy-reads-no-under", `forbid (principal == Iam::User::"`+r.user("cy").String()+
		`", action == Iam::Action::"document.read", resource == Iam::Document::"`+grn.New("acme", "document", under).String()+`");`)
	status, out = r.as("cy", http.MethodGet, pages+"/"+under, nil)
	require.NotEqual(t, http.StatusOK, status, "control: the guardrail holds: %v", out)
	status, out = r.asRun(http.MethodGet, pages+"/"+under, nil)
	assert.Equal(t, http.StatusForbidden, status, out)
}

// A comment on a page is words of it that its own mark says nothing of.
func TestTaskErrandPages_ACommentWithOutsideWordsMarksTheRunThatReadsIt(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	r.links(page)
	status, out := r.as("ada", http.MethodPost, nodes+"/"+page+"/comments", map[string]any{"body": "from elsewhere"})
	require.Equal(t, http.StatusCreated, status, out)
	execSQL(t, r.pool, `UPDATE cowork_nodes SET outside = false WHERE id = $1`, page)
	execSQL(t, r.pool, `UPDATE cowork_comments SET outside = true WHERE node_id = $1`, page)
	status, out = r.asRun(http.MethodGet, nodes+"/"+page+"/comments", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.True(t, r.writesMarked())
}

// TestTaskErrandPages_APageWithOutsideWordsMarksTheRunThatReadsIt holds
// that what garam knows is not said away by the PC (ADR-0481).
func TestTaskErrandPages_APageWithOutsideWordsMarksTheRunThatReadsIt(t *testing.T) {
	for name, mark := range map[string]string{
		"a marked page":    `UPDATE cowork_nodes SET outside = true WHERE id = $1`,
		"a page not known": `UPDATE cowork_nodes SET outside = NULL WHERE id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newTaskReader(t, map[string]any{"outside": false})
			page := r.topPage("Plan")
			r.links(page)
			execSQL(t, r.pool, `UPDATE cowork_nodes SET outside = false WHERE id = $1`, page)
			status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
			require.Equal(t, http.StatusOK, status, out)
			assert.False(t, r.writesMarked(), "control: a page without the mark")
			execSQL(t, r.pool, mark, page)
			status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
			require.Equal(t, http.StatusOK, status, out)
			assert.True(t, r.writesMarked())
		})
	}
}
