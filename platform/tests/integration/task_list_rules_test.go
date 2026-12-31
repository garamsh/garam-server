package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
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

// pagedIDs reads every page of list two at a time as who and answers the
// IDs it held.
func (h *coworkHTTP) pagedIDs(who, list string) []string {
	h.t.Helper()
	var out []string
	next := list + "?pageSize=2"
	for range 10 {
		status, _, body := h.do(who, http.MethodGet, next, nil)
		require.Equal(h.t, http.StatusOK, status, body)
		for _, one := range body["tasks"].([]any) {
			out = append(out, one.(map[string]any)["id"].(string))
		}
		token, ok := body["nextPageToken"].(string)
		if !ok {
			return out
		}
		next = list + "?pageSize=2&pageToken=" + url.QueryEscape(token)
	}
	h.t.Fatal("the list does not end")
	return nil
}

// botOfAda registers a bot of ada's and answers it with its task list.
func (h *coworkHTTP) botOfAda() (grn.GRN, string) {
	h.t.Helper()
	ctx := context.Background()
	regs := registrationpg.New(h.db, keySpace(h.t, h.db))
	h.api.WithRegistrations(regs)
	requested, err := regs.Request(ctx, h.acme, grn.New(grn.RootOwner, user.ServiceType, "ada"), offer)
	require.NoError(h.t, err)
	bot, err := regs.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(h.t, err)
	return bot.GRN, "/v1/orgs/acme/bots/" + bot.GRN.Identifier + "/tasks"
}

// A page that ends in a task whose text does not open goes on from where
// that task was put in order.
func TestTaskList_ATaskThatDoesNotOpenSkipsNoneAfterIt(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bot, botList := h.botOfAda()
	for name, to := range map[string]struct{ assignee, who, list string }{
		"one's own": {grn.New(grn.RootOwner, user.ServiceType, "bob").String(), "bob", "/v1/me/tasks"},
		"a bot's":   {bot.String(), "ada", botList},
	} {
		var made []string
		for range 4 {
			status, _, one := h.do("ada", http.MethodPost, orgTasks, map[string]any{
				"id": uuid.NewString(), "title": "Count", "assignee": to.assignee,
			})
			require.Equal(t, http.StatusCreated, status, one)
			made = append(made, one["id"].(string))
		}
		// The latest is listed first, so this one ends the first page.
		_, err := h.db.Exec(context.Background(), `UPDATE tasks
			SET text = set_byte(text, octet_length(text) - 1, (get_byte(text, octet_length(text) - 1) + 1) % 256)
			WHERE id = $1`, made[2])
		require.NoError(t, err)

		assert.ElementsMatch(t, made, h.pagedIDs(to.who, to.list), name)
	}
}

func TestTaskList_HoldsNoneForWhomThePolicyLetsReadNone(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	bot, botList := h.botOfAda()
	h.task("ada", "Count", "bob")
	status, _, one := h.do("bob", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Sweep", "assignee": bot.String(),
	})
	require.Equal(t, http.StatusCreated, status, one)

	h.decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "bob"), org.ActionTaskRead)
	status, _, body := h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Empty(t, body["tasks"])

	h.decisions.forbid(bot, org.ActionTaskRead)
	h.decisions.forbid(grn.New(grn.RootOwner, user.ServiceType, "ada"), org.ActionTaskRead)
	status, _, body = h.do("ada", http.MethodGet, botList, nil)
	assert.Equal(t, http.StatusForbidden, status, body)
}

func TestTaskList_IsShutForABotOfAnOrganizationNotMovedAndBounded(t *testing.T) {
	h := newCoworkHTTP(t)
	_, botList := h.botOfAda()
	status, _, body := h.do("ada", http.MethodGet, botList, nil)
	assert.Equal(t, http.StatusNotFound, status, body)
	h.moveTasks(true)
	status, _, body = h.do("ada", http.MethodGet, botList, nil)
	assert.Equal(t, http.StatusOK, status, body)

	ids := func(n int) string {
		return orgTasks + "?id=" + strings.Repeat(uuid.NewString()+"&id=", n-1) + uuid.NewString()
	}
	status, _, body = h.do("ada", http.MethodGet, ids(100), nil)
	assert.Equal(t, http.StatusOK, status, body)
	status, _, body = h.do("ada", http.MethodGet, ids(101), nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
}

func TestTaskList_AListSaysOfNoTaskWhoIsInIt(t *testing.T) {
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	made := h.task("ada", "Count", "bob")
	assert.NotEmpty(t, made["people"])

	status, _, body := h.do("bob", http.MethodGet, "/v1/me/tasks", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, body["tasks"].([]any)[0], "people")
	status, _, body = h.do("bob", http.MethodGet, orgTasks+"?id="+made["id"].(string), nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, body["tasks"].([]any)[0], "people")
}

// A task the viewer is not in takes no place in a page of those that
// link a thing, so neither a short page nor its token tells of one.
func TestTaskStore_ATaskOneIsNotInTakesNoPlaceAmongThoseThatLinkAThing(t *testing.T) {
	ctx := context.Background()
	w := newRowWorld(t, "taskhidden")
	const page = "grn:acme/iam/document/shared"
	link := func(to string) task.State {
		made := w.given(t, to)
		_, err := w.pool.Exec(ctx, `INSERT INTO task_links (org_grn, task_id, service, target) VALUES ($1, $2, 'cowork', $3)`,
			w.org.String(), made.ID, page)
		require.NoError(t, err)
		return made
	}
	own := link(w.cara.ID)
	for range 3 {
		link(w.bob.ID)
	}

	got, err := w.tasks.Linking(ctx, w.org, w.cara.ID, page, nil, 2)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, own.ID, got[0].ID)
}
