package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

const pageTasks = "/v1/orgs/acme/page-tasks?page="

// madeIn makes a task as who in the page, and answers the status and
// what was answered.
func (h *coworkHTTP) madeIn(who, page, title, to string, more map[string]any) (int, map[string]any) {
	h.t.Helper()
	draft := map[string]any{"id": uuid.NewString(), "title": title, "assignee": to, "madeIn": page}
	for k, v := range more {
		draft[k] = v
	}
	status, _, body := h.do(who, http.MethodPost, orgTasks, draft)
	return status, body
}

// lines are the lines of the tasks made in the page, as who is answered.
func (h *coworkHTTP) lines(who, page string) (int, []map[string]any) {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodGet, pageTasks+page, nil)
	var out []map[string]any
	if status == http.StatusOK {
		for _, one := range body["tasks"].([]any) {
			out = append(out, one.(map[string]any))
		}
	}
	return status, out
}

func titlesOf(lines []map[string]any) []string {
	out := []string{}
	for _, l := range lines {
		out = append(out, l["title"].(string))
	}
	return out
}

// A page's reader is answered the line of a task made in it, and
// nothing else of a task they are not in.
func TestPageTasks_AReaderIsAnsweredTheLineAndNothingMore(t *testing.T) {
	h, open, _ := newReferenceHTTP(t)
	bot := h.credentialedBot().String()
	status, made := h.madeIn("ada", open, "First", bot, map[string]any{
		"text": "Only those in it read this.", "due": "2027-02-01",
		"ask": map[string]any{"text": "Today?", "buttons": []any{map[string]any{"label": "Yes", "kind": "primary"}}},
	})
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, open, made["madeIn"], made)
	status, second := h.madeIn("ada", open, "Second", h.user("ada"), nil)
	require.Equal(t, http.StatusCreated, status, second)

	// A task that only links the page, or is made from it, is not one
	// made in it.
	status, _, body := h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"links": []string{pageLink(open)}}))
	require.Equal(t, http.StatusCreated, status, body)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"origin": "page/" + open}))
	require.Equal(t, http.StatusCreated, status, body)

	status, lines := h.lines("bob", open)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{"First", "Second"}, titlesOf(lines), "the earliest made first")
	var keys []string
	for k := range lines[0] {
		keys = append(keys, k)
	}
	assert.ElementsMatch(t, []string{"id", "title", "status", "assignee", "due", "outside"}, keys)
	assert.Equal(t, made["id"], lines[0]["id"])
	assert.Equal(t, bot, lines[0]["assignee"].(map[string]any)["id"])
	assert.Equal(t, "2027-02-01", lines[0]["due"])

	one := orgTasks + "/" + made["id"].(string)
	for _, path := range []string{one, one + "/comments", one + "/moves", one + "/questions"} {
		status, _, body := h.do("bob", http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", path, body)
	}

	status, _, body = h.do("bob", http.MethodGet, pageTasks+open+"&pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, body)
	require.Len(t, body["tasks"], 1)
	status, _, body = h.do("bob", http.MethodGet,
		pageTasks+open+"&pageSize=1&pageToken="+url.QueryEscape(body["nextPageToken"].(string)), nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, second["id"], body["tasks"].([]any)[0].(map[string]any)["id"])
	assert.NotContains(t, body, "nextPageToken")
}

// The right to read the page is asked on every read, of the list and of
// where a task says it was made.
func TestPageTasks_WhoCannotReadThePageIsToldNothingOfIt(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	ada := h.user("ada")
	bob := h.user("bob")
	status, made := h.madeIn("ada", kept, "Kept", bob, nil)
	require.Equal(t, http.StatusCreated, status, made)
	status, _ = h.lines("bob", kept)
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = h.lines("ada", uuid.NewString())
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = h.lines("ada", "menu")
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = h.lines("eve", kept)
	assert.NotEqual(t, http.StatusOK, status)

	// bob does the task and is not told where it was made.
	_, _, read := h.do("bob", http.MethodGet, orgTasks+"/"+made["id"].(string), nil)
	assert.Equal(t, "Kept", read["title"], read)
	assert.NotContains(t, read, "madeIn")
	_, _, read = h.do("ada", http.MethodGet, orgTasks+"/"+made["id"].(string), nil)
	assert.Equal(t, kept, read["madeIn"], read)

	// A page once read is asked of again.
	status, made = h.madeIn("ada", open, "Open", ada, nil)
	require.Equal(t, http.StatusCreated, status, made)
	status, _ = h.lines("bob", open)
	require.Equal(t, http.StatusOK, status)
	h.decisions.forbidOn(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionDocumentRead,
		grn.New("acme", "document", open))
	status, _ = h.lines("bob", open)
	assert.Equal(t, http.StatusNotFound, status)

	status, _, body := h.do("ada", http.MethodDelete, "/v1/orgs/acme/cowork/pages/"+open, nil)
	require.Less(t, status, http.StatusMultipleChoices, body)
	status, _ = h.lines("ada", open)
	assert.Equal(t, http.StatusNotFound, status, "a deleted page has no list")
	_, _, read = h.do("ada", http.MethodGet, orgTasks+"/"+made["id"].(string), nil)
	assert.NotContains(t, read, "madeIn")
}

// Only who may edit a page makes a task in it.
func TestPageTasks_IsMadeOnlyByWhoMayEditThePage(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.decisions.forbidOn(bob, org.ActionDocumentWrite, grn.New("acme", "document", open))
	for name, page := range map[string]string{
		"read and not written": open, "not read": kept, "no page": uuid.NewString(), "no ID": "menu",
	} {
		status, body := h.madeIn("bob", page, name, bob.String(), nil)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", name, body)
	}
	status, lines := h.lines("ada", open)
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, lines, "nothing was made")
}

// A bot given a task made in a page it cannot read is not told of the
// page, and one that reads it is answered its lines. A personal bot reads
// as its owner does.
func TestPageTasks_ABotIsAReaderToo(t *testing.T) {
	h, open, _ := newReferenceHTTP(t)
	bot := h.credentialedBot()
	status, made := h.madeIn("ada", open, "For the bot", bot.String(), nil)
	require.Equal(t, http.StatusCreated, status, made)
	one := orgTasks + "/" + made["id"].(string)

	status, _, read := h.do("bot", http.MethodGet, one, nil)
	require.Equal(t, http.StatusOK, status, read)
	assert.Equal(t, open, read["madeIn"], "control: the bot reads the page")
	status, lines := h.lines("bot", open)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []string{"For the bot"}, titlesOf(lines))

	h.decisions.forbidOn(grn.New(grn.RootOwner, user.ServiceType, "ada"), org.ActionDocumentRead, grn.New("acme", "document", open))
	status, _, read = h.do("bot", http.MethodGet, one, nil)
	require.Equal(t, http.StatusOK, status, read)
	assert.NotContains(t, read, "madeIn")
	status, _ = h.lines("bot", open)
	assert.Equal(t, http.StatusNotFound, status)
}

// The organization's file of a task names the page it was made in.
func TestPageTasks_TheFileNamesThePage(t *testing.T) {
	w := newHelperWorld(t, "pagefile")
	page := uuid.NewString()
	made, err := w.tasks.Make(w.by(w.ada), w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID, MadeIn: page,
	})
	require.NoError(t, err)
	file := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, w.tasks.WriteTask(t.Context(), w.org, made.ID, file))
	require.Len(t, file.files, 1)
	for _, f := range file.files {
		var out orgexport.Task
		require.NoError(t, json.Unmarshal(f.Bytes(), &out))
		assert.Equal(t, page, out.MadeIn)
	}
}
