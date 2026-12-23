//go:build policyservice

package integration_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// moving has the server move the tasks of seats until the test ends, or
// until what it answers is called.
func (w seatHTTP) moving() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.srv.MoveSeatTasks(ctx, 20*time.Millisecond) }()
	stop = func() { cancel(); <-done }
	w.t.Cleanup(stop)
	return stop
}

// moved waits until no seat has a task to be moved.
func (w seatHTTP) moved() {
	w.t.Helper()
	require.Eventually(w.t, func() bool {
		var left int
		require.NoError(w.t, w.pool.QueryRow(context.Background(), `SELECT count(*) FROM bot_seat_task_moves`).Scan(&left))
		return left == 0
	}, 20*time.Second, 20*time.Millisecond)
}

// task is the task on a page as who has it.
func (w seatHTTP) task(who, id string) map[string]any {
	w.t.Helper()
	return w.ok(http.StatusOK, who, http.MethodGet, pages+"/"+id+"/task", nil)
}

func assigneeIn(task map[string]any) any {
	who, _ := task["assignee"].(map[string]any)
	return who["id"]
}

// told are the pieces of mail who has from the address of a seat.
func (w seatHTTP) told(who, address string) []string {
	w.t.Helper()
	out := []string{}
	for _, m := range listed(w.ok(http.StatusOK, who, http.MethodGet, "/v1/me/bot-replies", nil)["mail"]) {
		if m["bot"] == address {
			out = append(out, m["body"].(string))
		}
	}
	return out
}

func (w seatHTTP) sharedAlone(id string) int {
	w.t.Helper()
	var n int
	require.NoError(w.t, w.pool.QueryRow(context.Background(), `SELECT count(*) FROM cowork_shares WHERE node_id = $1 AND page_only`, id).Scan(&n))
	return n
}

// edits waits until the policy service has who write the page.
func (w seatHTTP) edits(who, id string) {
	w.t.Helper()
	require.Eventually(w.t, func() bool { return w.roleOf(who, id) == "edit" }, 20*time.Second, 20*time.Millisecond, who)
}

func (w seatHTTP) waitingTasks(seat string) any {
	w.t.Helper()
	return w.ok(http.StatusOK, "ada", http.MethodGet, seat, nil)["waiting"].(map[string]any)["tasks"]
}

func (w seatHTTP) leave(seat string, bot grn.GRN) {
	w.t.Helper()
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"/bot?bot="+url.QueryEscape(bot.String()), nil)
}

// TestBotSeatAPI_ItsTasksGoToTheBotThatComes holds ADR-0393 decision 8:
// a task waits at an empty seat with its page shared with nobody, and
// goes to the bot that comes as a move of who confirmed it, by their
// right to share the page and not that of the member who accepted.
func TestBotSeatAPI_ItsTasksGoToTheBotThatComes(t *testing.T) {
	w := newSeatHTTP(t)
	w.moving()
	w.defaultRole("view")
	address, seat := w.make("ada", nil)
	open, shut := w.page("Merger", "page")["id"].(string), w.page("Secret", "page")["id"].(string)
	w.shareWith(open, w.user("max"), "manage")
	w.listOnly(shut)
	for _, id := range []string{open, shut} {
		status, given := w.assign("ada", id, address)
		require.Equal(t, http.StatusOK, status, given)
		assert.Equal(t, map[string]any{"id": address, "name": "Reviewer", "bot": true}, given["assignee"])
		assert.Zero(t, w.sharedAlone(id))
	}
	top := w.ok(http.StatusCreated, "ada", http.MethodPost, tasks, map[string]any{"title": "Alone", "assignee": address})
	assert.Equal(t, address, assigneeIn(top))
	assert.EqualValues(t, 3, w.waitingTasks(seat))
	status, out := w.as("ada", http.MethodPost, tasks, map[string]any{"title": "No", "assignee": contact.SeatGRN(orgRootGRN("acme"), "nowhere").String()})
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.task_org", reason(out))
	asks := w.page("Asks", "page")["id"].(string)
	status, own := w.assign("ada", asks, w.user("ada").String())
	require.Equal(t, http.StatusOK, status, own)
	status, out = w.as("ada", http.MethodPost, pages+"/"+asks+"/task/moves", map[string]any{
		"move": "ask", "to": address, "over": own["last"].(map[string]any)["id"], "ask": map[string]any{"text": "Which?", "buttons": []any{}},
	})
	require.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "cowork.task_org", reason(out), "nobody is there to answer")

	first := w.accept("bob", w.ask("max", address, "bob"))
	w.moved()
	task := w.task("ada", open)
	assert.Equal(t, first.String(), assigneeIn(task))
	last := task["last"].(map[string]any)
	assert.Equal(t, []any{"assign", w.user("max").String()}, []any{last["move"], last["by"].(map[string]any)["id"]})
	assert.Equal(t, w.user("ada").String(), task["requestedBy"].(map[string]any)["id"])
	w.edits("bob", open)
	assert.Equal(t, 1, w.sharedAlone(open), "the bot's owner had no more than view")
	assert.Equal(t, address, assigneeIn(w.task("ada", shut)), "who confirmed the bot may not share it")
	assert.Zero(t, w.sharedAlone(shut))
	told := w.told("ada", address)
	require.Len(t, told, 2, "it, and the one listed to ada alone: %v", told)
	assert.Contains(t, told[0]+told[1], shut)
	assert.NotContains(t, told[0]+told[1], "Secret")
	assert.EqualValues(t, 3, w.waitingTasks(seat), "the seat's and its bot's")

	status, given := w.assign("ada", shut, address)
	require.Equal(t, http.StatusOK, status, given)
	assert.Equal(t, first.String(), assigneeIn(given), "a seat with a bot in it is that bot")
	assert.Equal(t, 2, w.sharedAlone(shut))

	w.leave(seat, first)
	assert.Equal(t, first.String(), assigneeIn(w.task("ada", open)), "they stay until the next comes")
	second := w.accept("cy", w.ask("ada", address, "cy"))
	w.moved()
	for _, id := range []string{open, shut, top["page"].(string)} {
		task := w.task("ada", id)
		assert.Equal(t, second.String(), assigneeIn(task))
		assert.Equal(t, w.user("ada").String(), task["last"].(map[string]any)["by"].(map[string]any)["id"])
		w.edits("cy", id)
	}
	assert.Len(t, w.told("ada", address), 2)
}

// TestBotSeatAPI_ADeletedSeatGivesItsTasksBack holds ADR-0393 decision 9:
// each goes back to who gave it with the reason, and is with nobody where
// they are gone or may not have the page.
func TestBotSeatAPI_ADeletedSeatGivesItsTasksBack(t *testing.T) {
	w := newSeatHTTP(t)
	w.moving()
	w.defaultRole("edit")
	address, seat := w.make("ada", nil)
	give := func(who string) string {
		return w.ok(http.StatusCreated, who, http.MethodPost, tasks,
			map[string]any{"title": "Ship " + who, "assignee": address, "parent": w.page("For "+who, "page")["id"]})["page"].(string)
	}
	dees, cys, bobs := give("dee"), give("cy"), give("bob")
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moved()
	require.Equal(t, bot.String(), assigneeIn(w.task("ada", dees)))
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, acmeAPI+"/members/"+url.PathEscape(w.user("cy").String()), nil)
	w.listOnly(bobs)

	w.ok(http.StatusNoContent, "max", http.MethodDelete, seat+"?version=1&bot="+url.QueryEscape(bot.String()), nil)
	w.moved()
	task := w.task("dee", dees)
	last := task["last"].(map[string]any)
	assert.Equal(t, w.user("dee").String(), assigneeIn(task))
	assert.Equal(t, []any{"assign", w.user("max").String(), "The seat this task was given to was deleted."},
		[]any{last["move"], last["by"].(map[string]any)["id"], last["note"]})
	for _, id := range []string{cys, bobs} {
		page := w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id, nil)
		assert.NotContains(t, page["properties"], "assignee", id)
	}
	assert.Zero(t, w.sharedAlone(bobs), "who deleted the seat may not share it")
	assert.Empty(t, w.told("dee", address))
	told := w.told("bob", address)
	require.Len(t, told, 1)
	assert.Contains(t, told[0], bobs)
	assert.NotContains(t, told[0], "Ship")
}

// stopping is a store of seats that a process cannot write past the
// first page of.
type stopping struct {
	seat.Store
	past int
}

func (s *stopping) TaskPast(ctx context.Context, t *seat.Tasks, page string, n *seat.Notice) error {
	if s.past++; s.past > 1 {
		return errorx.New(errorx.KindUnavailable, "the database went away")
	}
	return s.Store.TaskPast(ctx, t, page, n)
}

// TestBotSeatAPI_AStopMovesNoTaskTwice stops the moving after a task was
// moved and before that was written down, and has it go on.
func TestBotSeatAPI_AStopMovesNoTaskTwice(t *testing.T) {
	w := newSeatHTTP(t)
	address, _ := w.make("ada", nil)
	var ids []string
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		id := w.page(title, "page")["id"].(string)
		status, out := w.assign("ada", id, address)
		require.Equal(t, http.StatusOK, status, out)
		ids = append(ids, id)
	}
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	given := func() (n int) {
		for _, id := range ids {
			if assigneeIn(w.task("ada", id)) == bot.String() {
				n++
			}
		}
		return n
	}
	w.srv.WithSeats(&stopping{Store: seatpg.New(w.pool)})
	stop := w.moving()
	require.Eventually(t, func() bool { return given() == 2 }, 20*time.Second, 20*time.Millisecond)
	stop()
	assert.Equal(t, 2, given(), "it is held for whoever goes on")

	w.srv.WithSeats(seatpg.New(w.pool))
	execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`)
	w.moving()
	w.moved()
	assert.Equal(t, 4, given())
	for _, id := range ids {
		moves := listed(w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id+"/task/moves", nil)["moves"])
		assert.Len(t, moves, 2, "given to the seat, and once to the bot")
	}
	assert.Empty(t, w.told("ada", address))
}

// TestBotSeatAPI_ItsTaskListTellsNothingOfWhatOneMayNotRead has the list
// of a seat's tasks hold those its reader may read, page by page, and
// nothing that says there are others: no short page, no token after the
// last of theirs, and none of the others named in one.
func TestBotSeatAPI_ItsTaskListTellsNothingOfWhatOneMayNotRead(t *testing.T) {
	w := newSeatHTTP(t)
	w.moving()
	w.defaultRole("view")
	address, seat := w.make("ada", nil)
	list := func(who, query string) ([]string, string) {
		out := w.ok(http.StatusOK, who, http.MethodGet, seat+"/tasks"+query, nil)
		for k := range out {
			assert.Contains(t, []string{"tasks", "nextPageToken"}, k)
		}
		ids := []string{}
		for _, task := range listed(out["tasks"]) {
			ids = append(ids, task["page"].(string))
		}
		next, _ := out["nextPageToken"].(string)
		return ids, next
	}
	give := func(title string, hidden bool) string {
		id := w.page(title, "page")["id"].(string)
		if hidden {
			w.listOnly(id)
		}
		status, out := w.assign("ada", id, address)
		require.Equal(t, http.StatusOK, status, out)
		return id
	}
	ids, next := list("dee", "")
	assert.Empty(t, ids)
	assert.Empty(t, next)

	h1 := give("Hidden 1", true)
	one := give("One", false)
	h2 := give("Hidden 2", true)
	two := give("Two", false)
	h3 := give("Hidden 3", true)
	require.Eventually(t, func() bool { ids, _ := list("dee", ""); return len(ids) == 2 }, 20*time.Second, 20*time.Millisecond)

	ids, next = list("ada", "")
	assert.Equal(t, []string{h3, two, h2, one, h1}, ids, "the latest move first")
	assert.Empty(t, next)
	ids, next = list("dee", "?pageSize=1")
	assert.Equal(t, []string{two}, ids, "a page is filled with what they may read")
	token, err := base64.RawURLEncoding.DecodeString(next)
	require.NoError(t, err)
	assert.Contains(t, string(token), two)
	for _, id := range []string{h1, h2, h3} {
		assert.NotContains(t, string(token), id)
	}
	ids, next = list("dee", "?pageSize=1&pageToken="+url.QueryEscape(next))
	assert.Equal(t, []string{one}, ids)
	assert.Empty(t, next, "what is left is not theirs to read")
	status, out := w.as("dee", http.MethodGet, seat+"/tasks?pageToken=x", nil)
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = w.as("dee", http.MethodGet, acmeAPI+"/seats/nowhere/tasks", nil)
	assert.Equal(t, http.StatusNotFound, status, out)

	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moved()
	w.leave(seat, bot)
	ids, _ = list("dee", "")
	assert.ElementsMatch(t, []string{two, one}, ids, "those of a bot that left are the seat's still")
}
