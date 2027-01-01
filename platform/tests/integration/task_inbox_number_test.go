package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// yours is the number who's Inbox at path answers.
func (h *coworkHTTP) yours(who, path string) int {
	h.t.Helper()
	body, _ := h.inbox(who, path)
	return int(body["yours"].(float64))
}

// moveSaying takes a step that says something on the task made as who.
func (h *coworkHTTP) moveSaying(who string, made map[string]any, step map[string]any) {
	h.t.Helper()
	one := orgTasks + "/" + made["id"].(string)
	_, _, cur := h.do(who, http.MethodGet, one, nil)
	step["over"] = cur["last"].(map[string]any)["id"]
	status, _, body := h.do(who, http.MethodPost, one+"/moves", step)
	require.Less(h.t, status, http.StatusMultipleChoices, body)
}

// The number is how many lines the reader's turn lists (garam ADR-0499).
func TestTaskInboxNumber_CountsTheTasksTheReaderIsToDo(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)

	begun := h.task("ada", "Begun", "bob")
	h.move("bob", begun, "take")
	assert.Equal(t, 1, h.yours("bob", myInbox), "a task begun, whose row calls for nothing")

	self := h.task("bob", "Self", "bob")
	assert.Equal(t, 2, h.yours("bob", myInbox), "a task given to oneself, which has no row")

	waiting := h.task("ada", "Waiting", "bob")
	h.move("bob", waiting, "take")
	h.moveSaying("bob", waiting, map[string]any{"move": "wait", "note": "For the truck."})
	assert.Equal(t, 3, h.yours("bob", myInbox), "a task that waits")

	reviewed := h.task("ada", "Reviewed", "bob")
	h.move("bob", reviewed, "take")
	h.moveSaying("bob", reviewed, map[string]any{"move": "return", "note": "Look."})
	assert.Equal(t, 3, h.yours("bob", myInbox), "another reviews it")
	assert.Equal(t, 1, h.yours("ada", myInbox), "and it is the reviewer's turn")

	h.comment("ada", begun["id"].(string), "More.")
	h.comment("ada", begun["id"].(string), "And more.")
	_, rows := h.inbox("bob", myInbox)
	var ofBegun []map[string]any
	var ofWaiting map[string]any
	for _, r := range rows {
		switch r["title"] {
		case "Begun":
			ofBegun = append(ofBegun, r)
		case "Waiting":
			ofWaiting = r
		}
	}
	require.Len(t, ofBegun, 3)
	assert.Equal(t, 3, h.yours("bob", myInbox), "one for a task with several rows")
	assert.Equal(t, 3, h.yours("bob", myInbox+"?unread=true"))
	assert.Equal(t, 3, h.yours("bob", myInbox+"?done=true"))

	status, body := h.markRows("bob", myInbox, map[string]any{"done": true}, ofBegun...)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, 3, h.yours("bob", myInbox), "its rows put away, the task still counts")

	status, body = h.markRows("bob", myInbox, map[string]any{"later": timeIn(48)}, ofWaiting)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, 2, h.yours("bob", myInbox), "put off until its time")
	status, body = h.markRows("bob", myInbox, map[string]any{"later": ""}, ofWaiting)
	require.Equal(t, http.StatusNoContent, status, body)
	assert.Equal(t, 3, h.yours("bob", myInbox))

	h.move("bob", self, "take")
	h.move("bob", self, "finish")
	assert.Equal(t, 2, h.yours("bob", myInbox), "a task done")

	h.corrupt("tasks", "head", "id", waiting["id"].(string))
	assert.Equal(t, 1, h.yours("bob", myInbox), "a task that does not open")

	h.decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionTaskRead)
	assert.Equal(t, 0, h.yours("bob", myInbox), "tasks the reader may not read")
}

// A question beyond the first of a link is a line of its own.
func TestTaskInboxNumber_CountsEachFurtherOpenQuestion(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	own := uuid.NewString()
	status, _, said := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": own, "title": "Given twice", "assignee": h.user("bob"), "ask": map[string]any{"text": "Today?"},
	})
	require.Equal(t, http.StatusCreated, status, said)
	assert.Equal(t, 1, h.yours("bob", myInbox))
	h.moveSaying("ada", said, map[string]any{
		"move": "assign", "to": h.user("bob"), "ask": map[string]any{"text": "Tomorrow?"},
	})
	assert.Equal(t, 2, h.yours("bob", myInbox))
}

func TestTaskInboxNumber_ABotsCountsAlike(t *testing.T) {
	h := newCoworkHTTP(t)
	bot := h.credentialedBot()
	h.moveTasks(true)
	status, _, made := h.do("bob", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Sweep", "assignee": bot.String(),
	})
	require.Equal(t, http.StatusCreated, status, made)
	h.move("bot", made, "take")
	assert.Equal(t, 1, h.yours("bot", "/v1/orgs/acme/bots/"+bot.Identifier+"/inbox"))
}
