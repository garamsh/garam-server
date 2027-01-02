package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

const myInbox = "/v1/me/inbox"

// inbox answers who's Inbox at path and its rows.
func (h *coworkHTTP) inbox(who, path string) (map[string]any, []map[string]any) {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodGet, path, nil)
	require.Equal(h.t, http.StatusOK, status, body)
	var rows []map[string]any
	for _, r := range body["rows"].([]any) {
		rows = append(rows, r.(map[string]any))
	}
	return body, rows
}

// timeIn is the time hours from now, as a request gives one.
func timeIn(hours int) string {
	return time.Now().Add(time.Duration(hours) * time.Hour).UTC().Format(time.RFC3339)
}

// markRows sends marks to path as who and answers the status and the body.
func (h *coworkHTTP) markRows(who, path string, marks map[string]any, rows ...map[string]any) (int, map[string]any) {
	h.t.Helper()
	ids := []any{}
	for _, r := range rows {
		ids = append(ids, r["id"])
	}
	marks["ids"] = ids
	status, _, body := h.do(who, http.MethodPost, path, marks)
	return status, body
}

func (h *coworkHTTP) comment(who, task, body string) string {
	h.t.Helper()
	id := uuid.NewString()
	status, _, said := h.do(who, http.MethodPost, orgTasks+"/"+task+"/comments", map[string]any{"id": id, "body": body})
	require.Equal(h.t, http.StatusCreated, status, said)
	return id
}

func TestTaskInboxHTTP_AQuestionIsNotPutAwayUntilItIsAnswered(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob").String()
	id := uuid.NewString()
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count the parcels", "assignee": bob,
		"ask": map[string]any{"text": "Today?", "buttons": []any{map[string]any{"label": "Yes", "kind": "primary"}}},
	})
	require.Equal(t, http.StatusCreated, status, made)

	body, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	row := rows[0]
	ask := row["ask"].(map[string]any)
	question := ask["question"].(string)
	assert.Equal(t, "grn:acme/iam/task/"+id+"#question="+question, row["link"])
	assert.Equal(t, "Today?", ask["text"])
	assert.Len(t, ask["buttons"], 1)
	assert.Equal(t, "Count the parcels", row["title"])
	assert.Equal(t, "Today?", row["line"])
	assert.Equal(t, "yours", row["turn"])
	assert.Equal(t, "answer", row["reply"])
	assert.Equal(t, "read", row["preview"])
	assert.Equal(t, "acme", row["org"])
	assert.Equal(t, "move", row["of"].(map[string]any)["type"])
	assert.Equal(t, "assign", row["of"].(map[string]any)["move"])
	assert.Equal(t, "in_org", row["from"].(map[string]any)["standing"])
	assert.Equal(t, float64(1), body["yours"])
	assert.Equal(t, float64(1), body["unread"])
	_, none := h.inbox("ada", myInbox)
	assert.Empty(t, none, "who did it has no row")

	status, refused := h.markRows("bob", myInbox, map[string]any{"done": true, "read": true}, row)
	assert.Equal(t, http.StatusConflict, status, refused)
	assert.Equal(t, "inbox.your_turn", refused["reason"], refused)
	_, rows = h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, false, rows[0]["read"], "nothing is marked")

	// Another's rows are passed over.
	status, _ = h.markRows("ada", myInbox, map[string]any{"read": true}, row)
	assert.Equal(t, http.StatusNoContent, status)
	_, rows = h.inbox("bob", myInbox)
	assert.Equal(t, false, rows[0]["read"])

	status, _, answered := h.do("bob", http.MethodPost, orgTasks+"/"+id+"/questions/"+question+"/answer", map[string]any{"button": 0})
	require.Equal(t, http.StatusOK, status, answered)

	_, rows = h.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	outcome := rows[0]["outcome"].(map[string]any)
	assert.Equal(t, "Yes", outcome["label"])
	assert.Equal(t, false, outcome["takenBack"])
	assert.Equal(t, "in_org", outcome["by"].(map[string]any)["standing"])
	assert.NotContains(t, rows[0], "ask")
	assert.Equal(t, "none", rows[0]["turn"])

	body, back := h.inbox("ada", myInbox)
	require.Len(t, back, 1)
	assert.Equal(t, "answer", back[0]["of"].(map[string]any)["move"])
	assert.Equal(t, "Yes", back[0]["line"])
	assert.Equal(t, "yours", back[0]["turn"])
	assert.Equal(t, float64(1), body["yours"])

	// Put off, it is listed and not counted until it is taken back.
	status, refused = h.markRows("ada", myInbox, map[string]any{"later": "2100-01-01T00:00:00Z"}, back[0])
	assert.Equal(t, http.StatusBadRequest, status, refused)
	status, refused = h.markRows("ada", myInbox, map[string]any{}, back[0])
	assert.Equal(t, http.StatusBadRequest, status, refused)
	status, refused = h.markRows("ada", myInbox, map[string]any{"read": true})
	assert.Equal(t, http.StatusBadRequest, status, refused)
	later := timeIn(48)
	status, refused = h.markRows("ada", myInbox, map[string]any{"later": later}, back[0])
	require.Equal(t, http.StatusNoContent, status, refused)
	body, put := h.inbox("ada", myInbox)
	require.Len(t, put, 1)
	assert.NotEmpty(t, put[0]["later"])
	assert.Equal(t, float64(0), body["yours"])
	assert.Equal(t, float64(0), body["unread"])
	status, _ = h.markRows("ada", myInbox, map[string]any{"later": ""}, back[0])
	require.Equal(t, http.StatusNoContent, status)
	body, _ = h.inbox("ada", myInbox)
	assert.Equal(t, float64(1), body["yours"])

	status, _ = h.markRows("ada", myInbox, map[string]any{"read": true}, back[0])
	require.Equal(t, http.StatusNoContent, status)
	body, unread := h.inbox("ada", myInbox+"?unread=true")
	assert.Empty(t, unread)
	assert.Equal(t, float64(0), body["unread"])
	assert.Equal(t, float64(1), body["yours"], "`unread` does not narrow the number")
	status, _ = h.markRows("ada", myInbox, map[string]any{"read": false}, back[0])
	require.Equal(t, http.StatusNoContent, status)
	_, unread = h.inbox("ada", myInbox+"?unread=true")
	assert.Len(t, unread, 1)

	status, _ = h.markRows("ada", myInbox, map[string]any{"done": true}, back[0])
	require.Equal(t, http.StatusNoContent, status)
	body, open := h.inbox("ada", myInbox)
	assert.Empty(t, open)
	assert.Equal(t, float64(0), body["yours"])
	_, done := h.inbox("ada", myInbox+"?done=true")
	require.Len(t, done, 1)
	assert.Equal(t, true, done[0]["done"])
}

func TestTaskInboxHTTP_ARowSaysOfItsTaskWhatItsReaderMayReadNow(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	id := h.task("ada", "Count", "bob")["id"].(string)
	link := "grn:acme/iam/task/" + id
	comment := h.comment("ada", id, "By noon, [@Bob](person:"+bob.String()+").\nThe rest is long.")

	_, rows := h.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, link+"#comment="+comment, rows[0]["link"], "the newest is on top")
	assert.Equal(t, "By noon, [@Bob](person:"+bob.String()+").", rows[0]["line"])
	assert.Equal(t, true, rows[0]["of"].(map[string]any)["mentioned"])
	assert.Equal(t, "comment", rows[0]["reply"])
	assert.Equal(t, false, rows[0]["edited"])

	h.decisions.forbid(bob, org.ActionTaskWrite)
	_, rows = h.inbox("bob", myInbox)
	assert.Equal(t, "comment", rows[0]["reply"], "who reads a task may comment on it")
	clear(h.decisions.forbidden)

	status, _, body := h.do("ada", http.MethodPatch, orgTasks+"/"+id+"/comments/"+comment, map[string]any{"body": "Tomorrow."})
	require.Equal(t, http.StatusOK, status, body)
	_, rows = h.inbox("bob", myInbox)
	assert.Equal(t, "Tomorrow.", rows[0]["line"])
	assert.Equal(t, true, rows[0]["edited"])
	assert.Equal(t, false, rows[0]["of"].(map[string]any)["mentioned"])

	status, _, body = h.do("ada", http.MethodDelete, orgTasks+"/"+id+"/comments/"+comment, nil)
	require.Equal(t, http.StatusNoContent, status, body)
	_, rows = h.inbox("bob", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, true, rows[0]["deleted"])
	assert.NotContains(t, rows[0], "line")

	hidden := func(rows []map[string]any) {
		t.Helper()
		require.Len(t, rows, 2)
		for _, row := range rows {
			assert.Equal(t, "hidden", row["preview"])
			assert.Equal(t, "none", row["turn"])
			assert.Equal(t, "none", row["reply"])
			assert.NotContains(t, row, "title")
			assert.NotContains(t, row, "line")
			assert.NotContains(t, row, "from")
			assert.NotContains(t, row, "outcome")
		}
	}
	h.decisions.forbid(bob, org.ActionTaskRead)
	body, rows = h.inbox("bob", myInbox)
	hidden(rows)
	assert.Equal(t, float64(0), body["yours"])
	clear(h.decisions.forbidden)

	// The task goes to who gave it, which leaves bob out of it.
	status, _, one := h.do("ada", http.MethodGet, orgTasks+"/"+id, nil)
	require.Equal(t, http.StatusOK, status, one)
	status, _, body = h.do("ada", http.MethodPost, orgTasks+"/"+id+"/moves", map[string]any{
		"move": "assign", "over": one["last"].(map[string]any)["id"], "to": grn.New(grn.RootOwner, user.ServiceType, "ada").String(),
	})
	require.Equal(t, http.StatusOK, status, body)
	body, rows = h.inbox("bob", myInbox)
	hidden(rows)
	assert.Equal(t, float64(0), body["yours"])
}

func TestTaskInboxHTTP_IsPagedByLink(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	var links []string
	var first string
	for range 3 {
		id := h.task("ada", "Count", "bob")["id"].(string)
		links = append(links, "grn:acme/iam/task/"+id)
		if first == "" {
			first = id
		}
	}
	for range 20 {
		h.comment("ada", first, "More.")
	}

	// The first task's latest comment makes its link the newest.
	body, rows := h.inbox("bob", myInbox+"?pageSize=1")
	require.Len(t, rows, 20)
	assert.Equal(t, []any{links[0]}, body["more"])
	var seen []string
	next := body["nextPageToken"].(string)
	for range 5 {
		body, rows = h.inbox("bob", myInbox+"?pageSize=1&pageToken="+url.QueryEscape(next))
		require.Len(t, rows, 1)
		assert.NotContains(t, body, "more")
		seen = append(seen, rows[0]["link"].(string))
		token, ok := body["nextPageToken"].(string)
		if !ok {
			break
		}
		next = token
	}
	assert.Equal(t, []string{links[2], links[1]}, seen)

	of := myInbox + "?link=" + url.QueryEscape(links[0]+"#comment=x") + "&pageSize=15"
	body, rows = h.inbox("bob", of)
	require.Len(t, rows, 15)
	assert.NotContains(t, body, "more")
	_, rest := h.inbox("bob", of+"&pageToken="+url.QueryEscape(body["nextPageToken"].(string)))
	require.Len(t, rest, 6)
	ids := map[any]bool{}
	for _, r := range append(rows, rest...) {
		ids[r["id"]] = true
	}
	assert.Len(t, ids, 21)

	_, none := h.inbox("bob", myInbox+"?link="+url.QueryEscape("grn:acme/iam/document/x"))
	assert.Empty(t, none)
}

// credentialedBot is ada's bot with a credential of its own, which the
// token "bot" presents.
func (h *coworkHTTP) credentialedBot() grn.GRN {
	h.t.Helper()
	bot, _ := h.botOfAda()
	h.api.WithBotRecords(botrecordpg.New(h.db), botpg.New(h.db, keySpace(h.t, h.db))).WithBotRuns(botrunpg.New(h.db))
	credential, err := registration.NewCredential()
	require.NoError(h.t, err)
	require.NoError(h.t, registrationpg.New(h.db, keySpace(h.t, h.db)).IssueCredential(context.Background(), bot, credential.Hash))
	h.tokens["bot"] = credential.Token
	return bot
}

func TestTaskInboxHTTP_ABotsIsReadByItAndItsOwnerAndMarkedByItAlone(t *testing.T) {
	h := newCoworkHTTP(t)
	bot := h.credentialedBot()
	list := "/v1/orgs/acme/bots/" + bot.Identifier + "/inbox"

	status, _, body := h.do("ada", http.MethodGet, list, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	status, _, body = h.do("bob", http.MethodGet, myInbox, nil)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	h.moveTasks(true)

	status, _, made := h.do("bob", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Sweep", "assignee": bot.String(),
	})
	require.Equal(t, http.StatusCreated, status, made)

	for _, who := range []string{"ada", "bot"} {
		got, rows := h.inbox(who, list)
		require.Len(t, rows, 1, who)
		assert.Equal(t, "Sweep", rows[0]["title"])
		assert.Equal(t, "yours", rows[0]["turn"])
		assert.Equal(t, false, rows[0]["started"])
		assert.Equal(t, float64(1), got["yours"])
	}
	// The owner is asked for with the bot as the actor, and a no is a no.
	h.decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "ada"), org.ActionTaskRead)
	status, _, body = h.do("ada", http.MethodGet, list, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
	clear(h.decisions.forbidden)
	_, waiting := h.inbox("bot", list+"?started=false")
	assert.Len(t, waiting, 1, "no run was started for it")
	_, started := h.inbox("bot", list+"?started=true")
	assert.Empty(t, started)
	status, _, body = h.do("bob", http.MethodGet, list, nil)
	assert.Equal(t, http.StatusNotFound, status, body)

	_, rows := h.inbox("bot", list)
	status, body = h.markRows("ada", list, map[string]any{"read": true}, rows[0])
	assert.Equal(t, http.StatusForbidden, status, body)
	_, rows = h.inbox("ada", list)
	assert.Equal(t, false, rows[0]["read"])
	status, body = h.markRows("bot", list, map[string]any{"read": true}, rows[0])
	require.Equal(t, http.StatusNoContent, status, body)
	_, rows = h.inbox("ada", list)
	assert.Equal(t, true, rows[0]["read"])
}

// The rows that started none are read before the list is paged, and each
// says whether outside words are in it.
func TestTaskInboxHTTP_ABotsRowsThatStartedNoneArePagedAmongThemselves(t *testing.T) {
	h := newCoworkHTTP(t)
	bot := h.credentialedBot()
	list := "/v1/orgs/acme/bots/" + bot.Identifier + "/inbox"
	h.moveTasks(true)
	older := uuid.NewString()
	for i, title := range []string{"Older", "Newer"} {
		id := []string{older, uuid.NewString()}[i]
		status, _, made := h.do("bob", http.MethodPost, orgTasks, map[string]any{
			"id": id, "title": title, "assignee": bot.String(),
		})
		require.Equal(t, http.StatusCreated, status, made)
	}
	_, rows := h.inbox("ada", list)
	require.Len(t, rows, 2)
	assert.Equal(t, [2]any{false, false}, [2]any{rows[0]["started"], rows[0]["outside"]})

	execSQL(t, h.db, `UPDATE inbox_rows SET started = true WHERE id = $1`, rows[0]["id"])
	execSQL(t, h.db, `UPDATE tasks SET outside = true WHERE id = $1`, older)

	got, waiting := h.inbox("ada", list+"?started=false&pageSize=1")
	require.Len(t, waiting, 1)
	assert.Equal(t, [3]any{"Older", false, true}, [3]any{waiting[0]["title"], waiting[0]["started"], waiting[0]["outside"]})
	assert.Nil(t, got["nextPageToken"])
	_, began := h.inbox("ada", list+"?started=true")
	require.Len(t, began, 1)
	assert.Equal(t, [2]any{"Newer", true}, [2]any{began[0]["title"], began[0]["started"]})
}
