package integration_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// draftOf is a task to be made with what more says of it.
func draftOf(more map[string]any) map[string]any {
	more["id"], more["title"] = uuid.NewString(), "Count"
	return more
}

// links is the links the task answered holds.
func linksOf(t map[string]any) []string {
	out := []string{}
	for _, l := range t["links"].([]any) {
		out = append(out, l.(string))
	}
	return out
}

// newReferenceHTTP is the API with the tasks moved, ada and bob in acme
// and a page bob may not read.
func newReferenceHTTP(t *testing.T) (h *coworkHTTP, open, kept string) {
	t.Helper()
	h = newPreviewHTTP(t)
	h.moveTasks(true)
	open = h.page("Menu", "page")["id"].(string)
	kept = h.page("Pay", "page")["id"].(string)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.decisions.forbidOn(bob, org.ActionDocumentRead, grn.New("acme", "document", kept))
	return h, open, kept
}

// A task is linked to what its writer may read now. One they may not
// read and one that is not there are refused alike.
func TestTaskLinks_OnlyWhatTheWriterMayRead(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	mine := h.task("ada", "Mine", "bob")["id"].(string)
	theirs := h.task("ada", "Theirs", "ada")["id"].(string)

	status, _, made := h.do("bob", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(open) + "#block=b1", pageLink(open), taskLink(mine)},
	}))
	require.Equal(t, http.StatusCreated, status, made)
	want := []string{pageLink(open) + "#block=b1", pageLink(open), taskLink(mine)}
	assert.ElementsMatch(t, want, linksOf(made))
	_, _, read := h.do("bob", http.MethodGet, orgTasks+"/"+made["id"].(string), nil)
	assert.ElementsMatch(t, want, linksOf(read))
	assert.NotContains(t, read, "unshared")

	var refused []map[string]any
	for name, links := range map[string][]string{
		"unreadable page":        {pageLink(kept)},
		"no page":                {pageLink(uuid.NewString())},
		"one of several":         {pageLink(open), pageLink(kept)},
		"another organization":   {"grn:globex/iam/document/" + open},
		"a task one is not in":   {taskLink(theirs)},
		"no task":                {taskLink(uuid.NewString())},
		"neither page nor task":  {"grn:acme/iam/bot/" + uuid.NewString()},
		"no ID":                  {pageLink("menu")},
		"a page beside its task": {pageLink(open), taskLink(theirs)},
	} {
		draft := draftOf(map[string]any{"links": links})
		status, _, body := h.do("bob", http.MethodPost, orgTasks, draft)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", name, body)
		refused = append(refused, body)
		status, _, _ = h.do("bob", http.MethodGet, orgTasks+"/"+draft["id"].(string), nil)
		assert.Equal(t, http.StatusNotFound, status, "%s: nothing is made", name)
	}
	for _, body := range refused {
		assert.Equal(t, refused[0], body, "no refusal says which link or why")
	}

	for name, links := range map[string][]string{
		"no GRN":             {"menu"},
		"words in the place": {pageLink(open) + "#block=b1 and more"},
		"a personal copy":    {copyLink(open)},
		"twice":              {pageLink(open), pageLink(open)},
		"too many":           strings.Fields(strings.Repeat(pageLink(open)+" ", 21)),
	} {
		status, _, body := h.do("bob", http.MethodPost, orgTasks, draftOf(map[string]any{"links": links}))
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, body)
		assert.Equal(t, "task.links", body["reason"], "%s: %v", name, body)
	}
}

// A link is added and taken off by who writes the task, against the
// version they read.
func TestTaskLinks_AddedAndTakenOff(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	made := h.task("ada", "Count", "bob")
	one := orgTasks + "/" + made["id"].(string)
	add := func(who, link string, version int) (int, map[string]any) {
		status, _, body := h.do(who, http.MethodPost, one+"/links", map[string]any{"link": link, "version": version})
		return status, body
	}

	status, body := add("bob", pageLink(kept), versionOf(made))
	assert.Equal(t, http.StatusNotFound, status, body)
	status, body = add("bob", pageLink(open), versionOf(made)+7)
	assert.Equal(t, http.StatusConflict, status, body)
	status, body = add("bob", pageLink(open), 0)
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, body = add("bob", pageLink(open), versionOf(made))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{pageLink(open)}, linksOf(body))
	// Said again it is answered as it is, whatever may be read by then.
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.decisions.forbidOn(bob, org.ActionDocumentRead, grn.New("acme", "document", open))
	status, body = add("bob", pageLink(open), versionOf(made))
	require.Equal(t, http.StatusOK, status, body)

	// ada reads the page bob added and the assignee no longer does.
	status, body = add("ada", pageLink(kept), versionOf(body))
	require.Equal(t, http.StatusOK, status, body)
	assert.ElementsMatch(t, []any{
		map[string]any{"link": pageLink(open), "mayShare": true},
		map[string]any{"link": pageLink(kept), "mayShare": true},
	}, body["unshared"])

	off := func(who, link string, version int) (int, map[string]any) {
		status, _, body := h.do(who, http.MethodDelete,
			one+"/links?version="+strconv.Itoa(version)+"&link="+url.QueryEscape(link), nil)
		return status, body
	}
	// What is taken off need not be read.
	status, body = off("bob", pageLink(open), versionOf(body))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{pageLink(kept)}, linksOf(body))
}

// An assignee who cannot read a linked page is said of when the task is
// given to them.
func TestTaskLinks_SaysWhatTheAssigneeCannotRead(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	status, _, made := h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(open), pageLink(kept)}, "assignee": h.user("bob"),
	}))
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, []any{map[string]any{"link": pageLink(kept), "mayShare": true}}, made["unshared"])
	_, _, read := h.do("ada", http.MethodGet, orgTasks+"/"+made["id"].(string), nil)
	assert.NotContains(t, read, "unshared", "a read says nothing of it")

	h.decisions.forbidOn(grn.New(grn.RootOwner, user.ServiceType, "ada"), org.ActionDocumentManage,
		grn.New("acme", "document", kept))
	status, _, made = h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(kept)}, "assignee": h.user("bob"),
	}))
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, []any{map[string]any{"link": pageLink(kept), "mayShare": false}}, made["unshared"])
}

// A bot's call links what its owner may read.
func TestTaskLinks_ABotLinksForItsOwner(t *testing.T) {
	h, open, _ := newReferenceHTTP(t)
	h.serviceBot()
	status, _, made := h.do("bot", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(open)},
	}))
	require.Equal(t, http.StatusCreated, status, made)
	assert.Equal(t, []string{pageLink(open)}, linksOf(made))
	ada := grn.New(grn.RootOwner, user.ServiceType, "ada")
	h.decisions.forbidOn(ada, org.ActionDocumentRead, grn.New("acme", "document", open))
	status, _, body := h.do("bot", http.MethodPost, orgTasks, draftOf(map[string]any{
		"links": []string{pageLink(open)},
	}))
	assert.Equal(t, http.StatusNotFound, status, body)
}

type silentService struct{ orgservice.Service }

func (silentService) Previews(context.Context, grn.GRN, []string) (map[string]orgservice.Preview, error) {
	return nil, errors.New("no answer")
}

// A service that does not answer is no "not there", and one the
// organization has off is refused as off. A link to a task asks neither.
func TestTaskLinks_ASilentServiceAndOneThatIsOff(t *testing.T) {
	h, open, _ := newReferenceHTTP(t)
	mine := h.task("ada", "Mine", "ada")["id"].(string)
	h.api.WithService(orgservice.Cowork, silentService{h.store})
	status, _, body := h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"links": []string{pageLink(open)}}))
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"links": []string{taskLink(mine)}}))
	assert.Equal(t, http.StatusCreated, status, body)

	h.api.WithService(orgservice.Cowork, h.store)
	h.turnCowork(false)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"links": []string{pageLink(open)}}))
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, "service.off", body["reason"], body)
	status, _, body = h.do("ada", http.MethodPost, orgTasks, draftOf(map[string]any{"links": []string{taskLink(mine)}}))
	assert.Equal(t, http.StatusCreated, status, body)
}
