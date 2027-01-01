//go:build policyservice

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/cowork"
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

	outside := func() (mark *bool) {
		t.Helper()
		require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT outside FROM cowork_nodes WHERE id = $1`, open).Scan(&mark))
		return mark
	}
	require.Equal(t, new(false), outside(), "a person's page")
	first := w.accept("bob", w.ask("max", address, "bob"))
	w.moved()
	assert.Equal(t, new(false), outside(), "garam moves the task and writes no words")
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
	require.Len(t, told, 1, "of both that stay")
	assert.Contains(t, told[0], shut)
	assert.Contains(t, told[0], top["page"])
	assert.NotContains(t, told[0], open)
	assert.NotContains(t, told[0], "Secret")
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
	assert.Len(t, w.told("ada", address), 1)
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
	dees, cys, bobs, maxs := give("dee"), give("cy"), give("bob"), give("max")
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moved()
	require.Equal(t, bot.String(), assigneeIn(w.task("ada", dees)))
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, acmeAPI+"/members/"+url.PathEscape(w.user("cy").String()), nil)
	w.listOnly(bobs)
	w.listOnly(maxs)

	w.ok(http.StatusNoContent, "max", http.MethodDelete, seat+"?version=1&bot="+url.QueryEscape(bot.String()), nil)
	w.moved()
	task := w.task("dee", dees)
	last := task["last"].(map[string]any)
	assert.Equal(t, w.user("dee").String(), assigneeIn(task))
	assert.Equal(t, []any{"assign", w.user("max").String(), "The seat this task was given to was deleted."},
		[]any{last["move"], last["by"].(map[string]any)["id"], last["note"]})
	for _, id := range []string{cys, bobs, maxs} {
		page := w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id, nil)
		assert.NotContains(t, page["properties"], "assignee", id)
	}
	assert.Zero(t, w.sharedAlone(bobs), "who deleted the seat may not share it")
	assert.Empty(t, w.told("dee", address))
	for who, id := range map[string]string{"bob": bobs, "max": maxs} {
		told := w.told(who, address)
		require.Len(t, told, 1, "who deletes the seat is asked about as anybody")
		assert.Contains(t, told[0], id)
		assert.NotContains(t, told[0], "Ship")
	}
}

// TestBotSeatAPI_ATaskThatFailsKeepsNoOtherBack has the last move of one
// page not open. The rest go to the bot, and that one does once it opens.
func TestBotSeatAPI_ATaskThatFailsKeepsNoOtherBack(t *testing.T) {
	w := newSeatHTTP(t)
	ctx := t.Context()
	address, _ := w.make("ada", nil)
	var ids []string
	for _, title := range []string{"One", "Two", "Three"} {
		id := w.page(title, "page")["id"].(string)
		status, out := w.assign("ada", id, address)
		require.Equal(t, http.StatusOK, status, out)
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var said []byte
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT said FROM cowork_task_moves WHERE node_id = $1`, ids[0]).Scan(&said))
	execSQL(t, w.pool, `UPDATE cowork_task_moves SET said = set_byte(said, octet_length(said) - 1, get_byte(said, octet_length(said) - 1) # 1) WHERE node_id = $1`, ids[0])
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moving()
	walked := func() bool {
		var n int
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM bot_seat_task_moves WHERE walked AND due_at > now() + interval '30 seconds' AND tries = 1`).Scan(&n))
		return n == 1
	}
	require.Eventually(t, walked, 20*time.Second, 20*time.Millisecond)
	for _, id := range ids[1:] {
		assert.Equal(t, bot.String(), assigneeIn(w.task("ada", id)))
	}
	assert.Empty(t, w.told("ada", address), "it was not refused")

	execSQL(t, w.pool, `UPDATE cowork_task_moves SET said = $2 WHERE node_id = $1`, ids[0], said)
	assert.Equal(t, address, assigneeIn(w.task("ada", ids[0])))
	execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`)
	w.moved()
	assert.Equal(t, bot.String(), assigneeIn(w.task("ada", ids[0])))
}

// stopping is a store of seats that a process cannot write past the
// first page of.
type stopping struct {
	seat.Store
	past int
}

func (s *stopping) TaskPast(ctx context.Context, t *seat.Tasks, p seat.Past) error {
	if s.past++; s.past > 1 {
		return errorx.New(errorx.KindUnavailable, "the database went away")
	}
	return s.Store.TaskPast(ctx, t, p)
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
	w.srv.WithSeats(&stopping{Store: seatpg.New(w.pool, keySpace(t, w.pool))})
	stop := w.moving()
	require.Eventually(t, func() bool { return given() == 2 }, 20*time.Second, 20*time.Millisecond)
	stop()
	assert.Equal(t, 2, given(), "it is held for whoever goes on")

	w.srv.WithSeats(seatpg.New(w.pool, keySpace(t, w.pool)))
	w.moving()
	// The stop may have cut off a take that the database still makes, and
	// that holds the seat anew, so it is made due until it is moved.
	soon := func() bool {
		execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`)
		return given() == 4
	}
	require.Eventually(t, soon, 20*time.Second, 100*time.Millisecond)
	w.moved()
	assert.Equal(t, 4, given())
	for _, id := range ids {
		moves := listed(w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id+"/task/moves", nil)["moves"])
		assert.Len(t, moves, 2, "given to the seat, and once to the bot")
	}
	assert.Empty(t, w.told("ada", address))
}

// given gives a new page to the address as ada, under a page or none.
func (w seatHTTP) given(title, under, address string) string {
	w.t.Helper()
	draft := map[string]any{"title": title, "kind": "page"}
	if under != "" {
		draft["parent"] = under
	}
	id := w.ok(http.StatusCreated, "ada", http.MethodPost, pages, draft)["id"].(string)
	status, out := w.assign("ada", id, address)
	require.Equal(w.t, http.StatusOK, status, out)
	return id
}

// TestBotSeatAPI_ATaskUnderAListedPageIsRefused has the page of a task
// be under one shared only to those listed, which neither the bot that
// comes nor who gave it is. It is no failure to look at again.
func TestBotSeatAPI_ATaskUnderAListedPageIsRefused(t *testing.T) {
	w := newSeatHTTP(t)
	w.moving()
	w.defaultRole("edit")
	address, seat := w.make("ada", nil)
	top := w.page("Board", "page")["id"].(string)
	id := w.ok(http.StatusCreated, "dee", http.MethodPost, tasks, map[string]any{"title": "Plan", "assignee": address, "parent": top})["page"].(string)
	w.listOnly(top)

	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moved()
	assert.Equal(t, address, assigneeIn(w.task("ada", id)))
	told := w.told("dee", address)
	require.Len(t, told, 1)
	assert.Contains(t, told[0], id)

	w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"?version=1&bot="+url.QueryEscape(bot.String()), nil)
	w.moved()
	assert.NotContains(t, w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id, nil)["properties"], "assignee", "the address of no seat")
	assert.Len(t, w.told("dee", address), 2)
}

// crossed is a store of pages that somebody writes to while a page is
// read: the page is as it was before and its last move as it is after.
type crossed struct {
	document.NodeStore
	once  sync.Once
	write func()
}

func (c *crossed) Tasks(ctx context.Context, of grn.GRN, who string, ids []string) ([]document.TaskPage, error) {
	was, err := c.NodeStore.Tasks(ctx, of, who, ids)
	if err != nil || len(was) == 0 {
		return was, err
	}
	c.once.Do(func() {
		c.write()
		var now []document.TaskPage
		if now, err = c.NodeStore.Tasks(ctx, of, who, ids); err == nil && len(now) == len(was) {
			for i := range was {
				was[i].Last = now[i].Last
			}
		}
	})
	return was, err
}

// TestBotSeatAPI_WhoIsGivenATaskMeanwhileKeepsIt has ada give a task to
// dee between the reading of its page and of its last move.
func TestBotSeatAPI_WhoIsGivenATaskMeanwhileKeepsIt(t *testing.T) {
	for _, gone := range []bool{false, true} {
		t.Run(map[bool]string{false: "a bot came", true: "the seat is gone"}[gone], func(t *testing.T) {
			w := newSeatHTTP(t)
			w.defaultRole("edit")
			address, seat := w.make("ada", nil)
			id := w.given("Plan", "", address)
			crossing := &crossed{NodeStore: documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))}
			crossing.write = func() {
				last, err := crossing.NodeStore.Moves(context.Background(), orgRootGRN("acme"), id, "", 1)
				if assert.NoError(t, err) && assert.Len(t, last, 1) {
					assert.NoError(t, crossing.MoveTask(context.Background(), orgRootGRN("acme"), w.user("ada").String(), id,
						document.TaskStep{Move: cowork.MoveAssign, Over: last[0].ID, To: w.user("dee").String()}))
				}
			}
			if gone {
				w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"?version=1", nil)
			} else {
				w.accept("bob", w.ask("ada", address, "bob"))
			}
			w.srv.WithCowork(crossing)
			w.moving()
			w.moved()
			assert.Equal(t, w.user("dee").String(), assigneeIn(w.task("ada", id)))
			moves := listed(w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id+"/task/moves", nil)["moves"])
			assert.Len(t, moves, 2, "to the seat and to dee")
			assert.Empty(t, w.told("ada", address))
		})
	}
}

// TestBotSeatAPI_AStopKeepsNobodyFromBeingTold stops the moving of a
// deleted seat's task after it is with nobody and before that is written
// down.
func TestBotSeatAPI_AStopKeepsNobodyFromBeingTold(t *testing.T) {
	w := newSeatHTTP(t)
	w.defaultRole("edit")
	address, seat := w.make("ada", nil)
	id := w.ok(http.StatusCreated, "dee", http.MethodPost, tasks, map[string]any{"title": "Plan", "assignee": address, "parent": w.page("Board", "page")["id"]})["page"].(string)
	w.listOnly(id)
	w.ok(http.StatusNoContent, "max", http.MethodDelete, seat+"?version=1", nil)
	w.srv.WithSeats(&stopping{Store: seatpg.New(w.pool, keySpace(t, w.pool)), past: 1})
	stop := w.moving()
	nobody := func() bool {
		return w.ok(http.StatusOK, "ada", http.MethodGet, pages+"/"+id, nil)["properties"].(map[string]any)["assignee"] == nil
	}
	require.Eventually(t, nobody, 20*time.Second, 20*time.Millisecond)
	stop()
	assert.Empty(t, w.told("dee", address))

	w.srv.WithSeats(seatpg.New(w.pool, keySpace(t, w.pool)))
	w.moving()
	soon := func() bool {
		execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`)
		return len(w.told("dee", address)) > 0
	}
	require.Eventually(t, soon, 20*time.Second, 100*time.Millisecond)
	w.moved()
	told := w.told("dee", address)
	require.Len(t, told, 1)
	assert.Contains(t, told[0], id)
}

// TestBotSeatAPI_ATaskThatNeverMovesEnds has two pages fail at the last
// look too, one whose last move and one whose values do not open. Who
// gave or made them is told, and nothing is looked at any more.
func TestBotSeatAPI_ATaskThatNeverMovesEnds(t *testing.T) {
	w := newSeatHTTP(t)
	address, seatPath := w.make("ada", nil)
	const spoilt = ` = set_byte(%[1]s, octet_length(%[1]s) - 1, get_byte(%[1]s, octet_length(%[1]s) - 1) # 1) WHERE `
	move, values, fine := w.given("Move", "", address), w.given("Values", "", address), w.given("Fine", "", address)
	execSQL(t, w.pool, `UPDATE cowork_task_moves SET said`+fmt.Sprintf(spoilt, "said")+`node_id = $1`, move)
	execSQL(t, w.pool, `UPDATE cowork_nodes SET properties_sealed`+fmt.Sprintf(spoilt, "properties_sealed")+`id = $1`, values)
	listing := listed(w.ok(http.StatusOK, "ada", http.MethodGet, seatPath+"/tasks", nil)["tasks"])
	require.Len(t, listing, 1, "one that does not open is not listed, and hides no other")
	assert.Equal(t, fine, listing[0]["page"])
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moving()
	left := func() (n int) {
		require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT count(*) FROM bot_seat_task_left l JOIN bot_seat_task_moves m USING (seat_grn) WHERE l.again AND m.walked`).Scan(&n))
		return n
	}
	require.Eventually(t, func() bool { return left() == 2 }, 20*time.Second, 20*time.Millisecond)
	assert.Equal(t, bot.String(), assigneeIn(w.task("ada", fine)))
	assert.Empty(t, w.told("ada", address))
	execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now(), tries = $1`, seat.MaxTaskLooks-1)
	w.moved()
	told := w.told("ada", address)
	require.Len(t, told, 1)
	assert.Contains(t, told[0], move)
	assert.Contains(t, told[0], values)
	assert.NotContains(t, told[0], fine)
}

// revoking takes the right to share from who moves a seat's tasks once
// the first is moved.
type revoking struct {
	seat.Store
	once   sync.Once
	revoke func()
}

func (r *revoking) TaskPast(ctx context.Context, t *seat.Tasks, p seat.Past) error {
	r.once.Do(r.revoke)
	return r.Store.TaskPast(ctx, t, p)
}

// TestBotSeatAPI_ARightThatIsGoneSharesNoMorePages holds that the right
// to share is asked for each page before it is shared, though the pages
// were asked about together.
func TestBotSeatAPI_ARightThatIsGoneSharesNoMorePages(t *testing.T) {
	w := newSeatHTTP(t)
	w.defaultRole("view")
	address, _ := w.make("ada", nil)
	ids := []string{w.given("One", "", address), w.given("Two", "", address), w.given("Three", "", address)}
	slices.Sort(ids)
	bot := w.accept("bob", w.ask("oli", address, "bob"))
	w.srv.WithSeats(&revoking{Store: seatpg.New(w.pool, keySpace(t, w.pool)), revoke: func() {
		w.ok(http.StatusOK, "ada", http.MethodPatch, acmeAPI+"/members/"+url.PathEscape(w.user("oli").String()), map[string]any{"role": "member"})
	}})
	w.moving()
	w.moved()
	assert.Equal(t, bot.String(), assigneeIn(w.task("ada", ids[0])))
	for _, id := range ids[1:] {
		assert.Equal(t, address, assigneeIn(w.task("ada", id)))
		assert.Zero(t, w.sharedAlone(id))
	}
	require.Len(t, w.told("ada", address), 1)
}

// away is a store of pages whose database is away for one move.
type away struct {
	document.NodeStore
	once sync.Once
	gone chan struct{}
}

func (a *away) MoveTask(ctx context.Context, of grn.GRN, who, id string, step document.TaskStep) (err error) {
	a.once.Do(func() {
		err = errorx.New(errorx.KindUnavailable, "the database went away")
		close(a.gone)
	})
	if err != nil {
		return err
	}
	return a.NodeStore.MoveTask(ctx, of, who, id, step)
}

// TestBotSeatAPI_ADatabaseThatIsAwayCountsAsNoLook has the database be
// away at the last look at a page, which is moved once it is back.
func TestBotSeatAPI_ADatabaseThatIsAwayCountsAsNoLook(t *testing.T) {
	w := newSeatHTTP(t)
	address, _ := w.make("ada", nil)
	id := w.given("Plan", "", address)
	bot := w.accept("bob", w.ask("ada", address, "bob"))
	execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET tries = $1`, seat.MaxTaskLooks-1)
	pages := &away{NodeStore: documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)), gone: make(chan struct{})}
	w.srv.WithCowork(pages)
	w.moving()
	select {
	case <-pages.gone:
	case <-time.After(20 * time.Second):
		require.Fail(t, "the page was not looked at")
	}
	// The seat is held for a minute from when it was taken. The moving
	// goes on, since a stop may cut off a take that the database still
	// makes, and that would hold the seat for another minute.
	execSQL(t, w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`)
	w.moved()
	assert.Equal(t, bot.String(), assigneeIn(w.task("ada", id)))
	assert.Empty(t, w.told("ada", address))
}
