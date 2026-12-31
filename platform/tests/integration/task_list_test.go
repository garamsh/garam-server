package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// taskTitles is the titles a list of tasks holds, in its order.
func taskTitles(body map[string]any) []string {
	out := []string{}
	for _, t := range body["tasks"].([]any) {
		out = append(out, t.(map[string]any)["title"].(string))
	}
	return out
}

// task makes a task as who, given to to, and answers it.
func (h *coworkHTTP) task(who, title, to string) map[string]any {
	h.t.Helper()
	status, _, made := h.do(who, http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": title, "assignee": h.user(to),
	})
	require.Equal(h.t, http.StatusCreated, status, made)
	return made
}

// move takes a step on the task made as who.
func (h *coworkHTTP) move(who string, made map[string]any, move string) {
	h.t.Helper()
	one := orgTasks + "/" + made["id"].(string)
	_, _, cur := h.do(who, http.MethodGet, one, nil)
	status, _, body := h.do(who, http.MethodPost, one+"/moves", map[string]any{
		"move": move, "over": cur["last"].(map[string]any)["id"],
	})
	require.Less(h.t, status, http.StatusMultipleChoices, body)
}

func TestTaskList_MineAreByStageAndHoldWhatNamesMe(t *testing.T) {
	h := newCoworkHTTP(t)
	status, _, body := h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
	require.Equal(t, http.StatusServiceUnavailable, status, "no organization of bob's is moved: %v", body)
	h.moveTasks(true)

	first := h.task("ada", "First", "bob")
	second := h.task("ada", "Second", "bob")
	finished := h.task("ada", "Finished", "bob")
	h.task("ada", "Mine alone", "ada")
	h.move("bob", second, "take")
	h.move("bob", finished, "take")
	h.move("bob", finished, "finish")

	status, _, body = h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"First", "Second"}, taskTitles(body), "what bob has not taken up is his turn, before what he does")
	counts := body["counts"].(map[string]any)
	assert.Equal(t, float64(1), counts["yours"], body)
	assert.Equal(t, float64(1), counts["doing"], body)
	assert.Equal(t, float64(1), counts["done"], body)
	assert.Nil(t, body["tasks"].([]any)[0].(map[string]any)["text"], "a list holds no text")
	assert.Equal(t, "read", body["orgs"].([]any)[0].(map[string]any)["state"], body)

	status, _, page := h.do("bob", http.MethodGet, "/v1/me/tasks?pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, page)
	assert.Equal(t, []string{"First"}, taskTitles(page))
	token := page["nextPageToken"].(string)
	status, _, page = h.do("bob", http.MethodGet, "/v1/me/tasks?pageSize=1&pageToken="+url.QueryEscape(token), nil)
	require.Equal(t, http.StatusOK, status, page)
	assert.Equal(t, []string{"Second"}, taskTitles(page))
	assert.Nil(t, page["nextPageToken"])

	status, _, done := h.do("bob", http.MethodGet, "/v1/me/tasks?done=true", nil)
	require.Equal(t, http.StatusOK, status, done)
	assert.Equal(t, []string{"Finished"}, taskTitles(done))
	status, _, done = h.do("bob", http.MethodGet, "/v1/me/tasks?done=true&to=2000-01-01T00:00:00Z", nil)
	require.Equal(t, http.StatusOK, status, done)
	assert.Empty(t, taskTitles(done))

	// eve is of another organization and in none of these.
	status, _, body = h.do("eve", http.MethodGet, "/v1/me/tasks", nil)
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	status, _, body = h.do("eve", http.MethodGet, "/v1/me/tasks?org=acme", nil)
	assert.Equal(t, http.StatusNotFound, status, body)

	// A reader's list is of what they were added to read, and no other.
	status, _, body = h.do("ada", http.MethodPut, orgTasks+"/"+first["id"].(string)+"/readers", map[string]any{
		"readers": []any{h.user("bob")}, "version": first["version"],
	})
	require.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("bob", http.MethodGet, "/v1/me/tasks?as=reader", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Empty(t, taskTitles(body), "bob does First, so does not only read it")

	status, _, body = h.do("ada", http.MethodGet, "/v1/me/tasks", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, taskTitles(body), "Mine alone")
	assert.Equal(t, float64(0), body["counts"].(map[string]any)["yours"],
		"what ada gave themselves and has not begun is not counted: %v", body)
	_, _, own := h.do("ada", http.MethodGet, "/v1/me/tasks", nil)
	alone := own["tasks"].([]any)[0].(map[string]any)
	require.Equal(t, "Mine alone", alone["title"])
	status, _, body = h.do("ada", http.MethodPut, orgTasks+"/"+alone["id"].(string)+"/readers", map[string]any{
		"readers": []any{h.user("bob")}, "version": alone["version"],
	})
	require.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("bob", http.MethodGet, "/v1/me/tasks?as=reader", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Mine alone"}, taskTitles(body))
	_, _, body = h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
	assert.NotContains(t, taskTitles(body), "Mine alone", "a task only read is in no list of bob's own")
}

func TestTaskList_ByIDOrLinkSaysNothingToWhoIsNotInATask(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bobs := h.task("ada", "Bob's", "bob")
	adas := h.task("ada", "Ada's", "ada")
	ids := "?id=" + adas["id"].(string) + "&id=" + uuid.NewString() + "&id=" + bobs["id"].(string)

	status, _, body := h.do("ada", http.MethodGet, orgTasks+ids, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Ada's", "Bob's"}, taskTitles(body), "in the order asked")
	status, _, body = h.do("bob", http.MethodGet, orgTasks+ids, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Bob's"}, taskTitles(body))

	// No route links yet, so the rows are written here.
	const page = "grn:acme/iam/document/shared"
	for _, id := range []any{bobs["id"], adas["id"]} {
		_, err := h.db.Exec(context.Background(), `INSERT INTO task_links (org_grn, task_id, service, target)
			VALUES ($1, $2, 'cowork', $3)`, h.acme.String(), id, page)
		require.NoError(t, err)
	}
	linked := orgTasks + "?link=" + url.QueryEscape(page+"#heading")
	status, _, body = h.do("bob", http.MethodGet, linked, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Bob's"}, taskTitles(body))
	status, _, body = h.do("ada", http.MethodGet, linked+"&pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Ada's"}, taskTitles(body), "the latest move first")
	status, _, body = h.do("ada", http.MethodGet,
		linked+"&pageSize=1&pageToken="+url.QueryEscape(body["nextPageToken"].(string)), nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Bob's"}, taskTitles(body))
	assert.Nil(t, body["nextPageToken"])

	for _, q := range []string{"", ids + "&link=" + url.QueryEscape(page), "?link=nowhere"} {
		status, _, body = h.do("ada", http.MethodGet, orgTasks+q, nil)
		assert.Equal(t, http.StatusBadRequest, status, "%q: %v", q, body)
	}
}

func TestTaskList_ABotsAreReadByItAndItsOwner(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	regs := registrationpg.New(h.db, keySpace(t, h.db))
	h.api.WithRegistrations(regs)
	ada := grn.New(grn.RootOwner, user.ServiceType, "ada")
	requested, err := regs.Request(ctx, h.acme, ada, offer)
	require.NoError(t, err)
	bot, err := regs.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	status, _, made := h.do("bob", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Sweep", "assignee": bot.GRN.String(),
	})
	require.Equal(t, http.StatusCreated, status, made)
	list := "/v1/orgs/acme/bots/" + bot.GRN.Identifier + "/tasks"

	status, _, body := h.do("ada", http.MethodGet, list, nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, []string{"Sweep"}, taskTitles(body))
	assert.Equal(t, "yours", body["tasks"].([]any)[0].(map[string]any)["stage"], "as it stands for the bot")
	assert.Equal(t, float64(1), body["counts"].(map[string]any)["yours"])
	// bob gave it, and owns neither the bot nor its Inbox.
	status, _, body = h.do("bob", http.MethodGet, list, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
}

func TestTaskStore_WhoLeftTheOrganizationIsListedNothing(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasklist")
	w.given(t, w.bob.ID)
	l := task.Listing{Who: w.bob.ID, Max: 10}
	got, err := w.tasks.List(ctx, w.org, l)
	require.NoError(t, err)
	require.Len(t, got.Tasks, 1)

	require.NoError(t, w.orgs.RemoveMember(ctx, w.org, mustGRN(t, w.bob.ID), org.RoleMember))
	got, err = w.tasks.List(ctx, w.org, l)
	require.NoError(t, err)
	assert.Empty(t, got.Tasks)
	assert.Zero(t, got.Counts)
	those, err := w.tasks.Those(ctx, w.org, w.bob.ID, []string{uuid.NewString()})
	require.NoError(t, err)
	assert.Empty(t, those)
}

func TestTaskStore_ABotsOwnerIsListedItsLinkedTaskByTheLinkAlone(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "tasklinked")
	requested, err := w.store.Request(ctx, w.org, grnOf("user", "tasklinked-cara"), offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	made := w.given(t, requested.GRN.String())
	const page = "grn:acme/iam/document/shared"
	_, err = w.pool.Exec(ctx, `INSERT INTO task_links (org_grn, task_id, service, target) VALUES ($1, $2, 'cowork', $3)`,
		w.org.String(), made.ID, page)
	require.NoError(t, err)

	got, err := w.tasks.Linking(ctx, w.org, w.cara.ID, page, nil, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	listed, err := w.tasks.List(ctx, w.org, task.Listing{Who: w.cara.ID, Max: 10})
	require.NoError(t, err)
	assert.Empty(t, listed.Tasks, "a task of their bot's does not name its owner")
}
