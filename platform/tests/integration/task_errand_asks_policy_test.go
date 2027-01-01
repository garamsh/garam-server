//go:build policyservice

package integration_test

import (
	"net/http"
	"testing"

	"github.com/garamsh/garam/lib/grn"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// askedToRead has a run ask to read page, and answers the question its
// owner has.
func (r taskRun) askedToRead(page string) map[string]any {
	r.t.Helper()
	status, out := r.asksOwner("/ask", map[string]any{"kind": "read", "page": page, "text": "may I?"})
	require.Equal(r.t, http.StatusNoContent, status, out)
	return r.asked("bob")
}

// A page that is none of the task's is read once the owner lets it, who
// is told which of the task's readers would come to read of it (garam
// ADR-0475 decision 18).
func TestTaskErrandAsks_APageItsOwnerLetsItReadIsRead(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Salaries")
	r.shut("cy", page)
	r.shut("dee", page)
	status, out := r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusForbidden, status, out)
	r.adds("cy")

	q := r.askedToRead(page)
	assert.Equal(t, "read", q["kind"])
	assert.Equal(t, "may I?", q["text"])
	assert.Equal(t, []any{map[string]any{"id": page, "title": "Salaries"}}, q["pages"])
	var told []any
	for _, reader := range q["readers"].([]any) {
		told = append(told, reader.(map[string]any)["id"])
	}
	assert.Equal(t, []any{r.user("cy").String()}, told)
	assert.Equal(t, []any{"let"}, q["presses"])
	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)

	assert.Equal(t, false, r.again()["fresh"])
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, []string{page}, r.read())
	status, out = r.comments()
	assert.Equal(t, http.StatusCreated, status, "cy is among those the owner was told of: %v", out)
	status, out = r.notes(page)
	assert.Equal(t, http.StatusForbidden, status, "a let reads and writes nothing: %v", out)

	r.adds("dee")
	status, out = r.comments()
	assert.Equal(t, http.StatusConflict, status, "dee was not: %v", out)
}

// What a run may not be let read, its owner is given no button for, and
// the bot is told nothing of it.
func TestTaskErrandAsks_APageItsOwnerMayNotReadIsLetByNothing(t *testing.T) {
	for name, asks := range map[string]func(taskRun) string{
		"one the owner may not read": func(r taskRun) string {
			page := r.topPage("Closed")
			r.shut("bob", page)
			return page
		},
		"one that is not there": func(taskRun) string { return uuid.NewString() },
	} {
		t.Run(name, func(t *testing.T) {
			r := newTaskReader(t, map[string]any{"outside": false})
			q := r.askedToRead(asks(r))
			assert.Equal(t, []any{}, q["presses"])
			assert.NotContains(t, q, "readers")
			status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
			assert.NotEqual(t, http.StatusOK, status, out)
			assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_errand_pages WHERE errand_id = $1`, r.errand))
		})
	}
}

// An owner who lost the page since they were asked lets nothing of it.
func TestTaskErrandAsks_AnOwnerLetsOnlyWhatTheyReadWhenTheyPress(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	q := r.askedToRead(page)
	r.shut("bob", page)
	status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	assert.NotEqual(t, http.StatusOK, status, out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_errand_pages WHERE errand_id = $1`, r.errand))
}

// A page the policy service lets no bot of the owner's work on is let by
// no press, though the owner reads it.
func TestTaskErrandAsks_APageNoErrandMayHaveIsNotLet(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	page := r.topPage("Plan")
	q := r.askedToRead(page)
	r.guards("no-errand-on-the-page", `forbid (principal == Iam::User::"`+r.user("bob").String()+
		`", action == Iam::Action::"document.errand", resource == Iam::Document::"`+grn.New("acme", "document", page).String()+`");`)
	status, out := r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	assert.Equal(t, http.StatusForbidden, status, out)
	assert.Zero(t, countRows(t, r.pool, `SELECT count(*) FROM cowork_errand_pages WHERE errand_id = $1`, r.errand))
}

// A run asks to copy a skill or its instructions, of a length its owner
// is told.
func TestTaskErrandAsks_ACopyIsAskedAndLet(t *testing.T) {
	r := newTaskReader(t, map[string]any{"outside": false})
	status, out := r.asksOwner("/ask", map[string]any{"kind": "copy", "skill": "review", "length": 40})
	require.Equal(t, http.StatusNoContent, status, out)
	q := r.asked("bob")
	assert.Equal(t, "copy", q["kind"])
	assert.Equal(t, "review", q["skill"])
	assert.EqualValues(t, 40, q["length"])
	assert.Equal(t, []any{"let"}, q["presses"])
	status, out = r.answers("bob", q["id"].(string), map[string]any{"press": "let"})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, "let", r.asked("bob")["answer"].(map[string]any)["press"])
}
