package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// seatRowsHTTP is acme with a seat and its server moving the tasks of
// seats.
type seatRowsHTTP struct {
	*coworkHTTP
	seatWorld
	seat          seat.Seat
	address, path string
}

func newSeatRowsHTTP(t *testing.T) seatRowsHTTP {
	t.Helper()
	h := newCoworkHTTP(t)
	w := seatRowsHTTP{coworkHTTP: h, seatWorld: seatWorld{
		registrationWorld: registrationWorld{pool: h.db, org: h.acme},
		seats:             seatpg.New(h.db, keySpace(t, h.db)),
		admin:             grn.New(grn.RootOwner, user.ServiceType, "ada"),
	}}
	w.seat = w.seatWorld.make(t)
	w.address = w.seat.GRN.String()
	w.path = "/v1/orgs/acme/seats/" + w.seat.GRN.Identifier
	return w
}

func (w seatRowsHTTP) member(name string) grn.GRN {
	return grn.New(grn.RootOwner, user.ServiceType, name)
}

// jsonObjects are the objects of a JSON list.
func jsonObjects(list any) (out []map[string]any) {
	all, _ := list.([]any)
	for _, o := range all {
		object, _ := o.(map[string]any)
		out = append(out, object)
	}
	return out
}

// seats puts a bot of the member in the seat.
func (w seatRowsHTTP) seats(name string) grn.GRN {
	w.coworkHTTP.t.Helper()
	t := w.coworkHTTP.t
	cur, err := w.seatWorld.seats.Get(t.Context(), w.acme, w.seat.GRN)
	require.NoError(t, err)
	return w.fill(t, w.seatWorld.ask(t, cur, w.member(name)), w.member(name)).Bot
}

// moving has the server move the tasks of seats until the test ends.
func (w seatRowsHTTP) moving() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.api.MoveSeatTasks(ctx, 20*time.Millisecond) }()
	w.coworkHTTP.t.Cleanup(func() { cancel(); <-done })
}

func (w seatRowsHTTP) left() (n int) {
	require.NoError(w.coworkHTTP.t, w.db.QueryRow(context.Background(), `SELECT count(*) FROM bot_seat_task_moves`).Scan(&n))
	return n
}

func (w seatRowsHTTP) moved() {
	w.coworkHTTP.t.Helper()
	require.Eventually(w.coworkHTTP.t, func() bool { return w.left() == 0 }, 20*time.Second, 20*time.Millisecond)
}

// give is a task who gives to whom, by its ID.
func (w seatRowsHTTP) give(who, to string) string {
	w.coworkHTTP.t.Helper()
	return w.giveAs(uuid.NewString(), who, to)
}

func (w seatRowsHTTP) giveAs(id, who, to string) string {
	w.coworkHTTP.t.Helper()
	status, _, body := w.do(who, http.MethodPost, orgTasks, map[string]any{
		"id": id, "title": "Count the parcels", "assignee": to, "due": "2027-03-01",
	})
	require.Equal(w.coworkHTTP.t, http.StatusCreated, status, body)
	return id
}

func (w seatRowsHTTP) task(id string) map[string]any { return w.seen("ada", orgTasks+"/"+id) }

func (w seatRowsHTTP) assignee(id string) any {
	return w.task(id)["assignee"].(map[string]any)["id"]
}

// listed are the IDs of the tasks of the seat who is answered.
func (w seatRowsHTTP) listed(who, query string) (ids []string, next string) {
	w.coworkHTTP.t.Helper()
	out := w.seen(who, w.path+"/tasks"+query)
	ids = []string{}
	for _, t := range jsonObjects(out["tasks"]) {
		ids = append(ids, t["page"].(string))
	}
	next, _ = out["nextPageToken"].(string)
	return ids, next
}

// openTasks is how many open tasks the seat is said to have waiting.
func (w seatRowsHTTP) openTasks() any {
	w.coworkHTTP.t.Helper()
	for _, s := range jsonObjects(w.seen("ada", "/v1/orgs/acme/seats")["seats"]) {
		if s["id"] == w.address {
			waiting, _ := s["waiting"].(map[string]any)
			return waiting["tasks"]
		}
	}
	return nil
}

func (w seatRowsHTTP) rowsOf(who string) (n int) {
	require.NoError(w.coworkHTTP.t, w.db.QueryRow(context.Background(), `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1`, who).Scan(&n))
	return n
}

// TestSeatRows_ATaskFollowsWhoeverIsInTheSeat holds ADR-0467 decision 11:
// one that waits on an empty
// seat goes to the bot that comes, one of a bot that left to the next,
// and one of a deleted seat back to who asked for it.
func TestSeatRows_ATaskFollowsWhoeverIsInTheSeat(t *testing.T) {
	ctx := t.Context()
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	id := w.give("ada", w.address)
	require.Equal(t, w.address, w.assignee(id))
	assert.EqualValues(t, 1, w.openTasks())
	w.moving()

	first := w.seats("bob")
	w.moved()
	assert.Equal(t, first.String(), w.assignee(id))
	assert.Equal(t, w.member("ada").String(), w.task(id)["last"].(map[string]any)["by"].(map[string]any)["id"], "in the name of who confirmed it")
	assert.Equal(t, 1, w.rowsOf(first.String()), "it comes to the bot as any task given does")
	assert.EqualValues(t, 1, w.openTasks())

	require.NoError(t, w.seatWorld.seats.Remove(ctx, w.acme, w.seat.GRN, w.admin, first))
	assert.Equal(t, first.String(), w.assignee(id), "it waits for the next")
	assert.EqualValues(t, 1, w.openTasks())
	second := w.seats("bob")
	w.moved()
	assert.Equal(t, second.String(), w.assignee(id))

	require.NoError(t, w.seatWorld.seats.Delete(ctx, w.acme, w.seat.GRN, w.admin, 1, second))
	w.moved()
	ada := w.member("ada").String()
	assert.Equal(t, ada, w.assignee(id))
	assert.Equal(t, "The seat this task was given to was deleted.", w.task(id)["last"].(map[string]any)["note"])
}

// TestSeatRows_TheListAndTheCountTellOnlyOfTheOpenOnesOfTheSeat lists, to
// each reader, those they are in.
func TestSeatRows_TheListAndTheCountTellOnlyOfTheOpenOnesOfTheSeat(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	one := w.give("ada", w.address)
	other := w.give("bob", w.address)
	two := w.give("ada", w.address)
	w.give("ada", w.member("ada").String())
	done := w.give("ada", w.address)
	over := w.task(done)["last"].(map[string]any)["id"]
	status, _, body := w.do("ada", http.MethodPost, orgTasks+"/"+done+"/moves", map[string]any{"move": "finish", "over": over})
	require.Equal(t, http.StatusOK, status, body)

	assert.EqualValues(t, 3, w.openTasks())
	ids, next := w.listed("ada", "?pageSize=1")
	assert.Equal(t, []string{two}, ids, "the latest first")
	require.NotEmpty(t, next)
	ids, next = w.listed("ada", "?pageSize=1&pageToken="+next)
	assert.Equal(t, []string{one}, ids)
	assert.Empty(t, next, "another's follows for nobody")
	ids, _ = w.listed("bob", "")
	assert.Equal(t, []string{other}, ids)
	got := jsonObjects(w.seen("ada", w.path+"/tasks")["tasks"])[0]
	assert.Equal(t, map[string]any{"start": "2027-03-01"}, got["due"])
	assert.Equal(t, "Count the parcels", got["title"])
	assert.Equal(t, w.address, got["assignee"].(map[string]any)["id"])
	status, _, body = w.do("ada", http.MethodGet, w.path+"/tasks?pageToken=x", nil)
	assert.Equal(t, http.StatusBadRequest, status, body)
	status, _, body = w.do("ada", http.MethodGet, "/v1/orgs/acme/seats/nowhere/tasks", nil)
	assert.Equal(t, http.StatusNotFound, status, body)
}

// TestSeatRows_AnOrganizationWithoutTasksHasNoneOnItsSeats answers
// nothing and ends the work of a seat.
func TestSeatRows_AnOrganizationWithoutTasksHasNoneOnItsSeats(t *testing.T) {
	for name, moving := range map[string]bool{"not moved": false, "being moved": true} {
		t.Run(name, func(t *testing.T) {
			w := newSeatRowsHTTP(t)
			w.oldTask(map[string]any{"title": "Old", "assignee": w.address})
			if moving {
				w.moveTasks(false)
			}
			assert.EqualValues(t, 0, w.openTasks())
			ids, _ := w.listed("ada", "")
			assert.Empty(t, ids)
			w.seats("bob")
			require.Equal(t, 1, w.left())
			w.moving()
			w.moved()
		})
	}
}

// TestSeatRows_MoreThanOnePassTakesAll moves more tasks than one pass
// takes.
func TestSeatRows_MoreThanOnePassTakesAll(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	var ids []string
	for range 51 {
		ids = append(ids, w.give("ada", w.address))
	}
	bot := w.seats("bob")
	w.moving()
	w.moved()
	for _, id := range ids {
		assert.Equal(t, bot.String(), w.assignee(id))
	}
}

// TestSeatRows_WorkGoesOnAfterTheLastTaskPassed leaves what another
// process passed before it stopped.
func TestSeatRows_WorkGoesOnAfterTheLastTaskPassed(t *testing.T) {
	const (
		passed = "00000000-0000-4000-8000-000000000001"
		ahead  = "ffffffff-0000-4000-8000-000000000001"
	)
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	w.giveAs(passed, "ada", w.address)
	w.giveAs(ahead, "ada", w.address)
	bot := w.seats("bob")
	execSQL(t, w.db, `UPDATE bot_seat_task_moves SET after_page = $1`, passed)
	w.moving()
	w.moved()
	assert.Equal(t, w.address, w.assignee(passed))
	assert.Equal(t, bot.String(), w.assignee(ahead))
}

// saysOtherwise is a store whose answers are no longer what is so: it
// names a task among a seat's that is not, and gives none to a bot.
type saysOtherwise struct {
	task.Repository
	other, asked string
}

func (s saysOtherwise) Seated(ctx context.Context, org grn.GRN, whom []string) ([]task.Seated, error) {
	out, err := s.Repository.Seated(ctx, org, whom)
	return append(out, task.Seated{ID: s.other, Assignee: whom[0]}), err
}

func (s saysOtherwise) Reseat(context.Context, grn.GRN, string, task.Reseat) (string, error) {
	return s.asked, nil
}

// TestSeatRows_TheListDropsWhatWasGivenOnAndWhoAskedIsTold lists no task
// that left the seat since it was read, and tells who asked for one that
// stays.
func TestSeatRows_TheListDropsWhatWasGivenOnAndWhoAskedIsTold(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	id := w.give("ada", w.address)
	other := w.give("ada", w.member("ada").String())
	w.api.WithRegistrations(registrationpg.New(w.db, keySpace(t, w.db)))
	w.api.WithTasks(saysOtherwise{
		Repository: taskpg.New(keySpace(t, w.db).Scoped(seal.Tasks)),
		other:      other, asked: w.member("bob").String(),
	})
	ids, _ := w.listed("ada", "")
	assert.Equal(t, []string{id}, ids)

	w.seats("bob")
	w.moving()
	w.moved()
	told := jsonObjects(w.seen("bob", "/v1/me/bot-replies")["mail"])
	require.Len(t, told, 1)
	assert.Contains(t, told[0]["body"], "The tasks:\n- ")
	assert.Contains(t, told[0]["body"], id)
}

// failing is a store that cannot move a task.
type failing struct {
	task.Repository
	err error
}

func (f failing) Reseat(context.Context, grn.GRN, string, task.Reseat) (string, error) {
	return "", f.err
}

// TestSeatRows_ATaskThatFailsIsLookedAtAgain keeps one that fails by
// itself for later, and counts no look where nothing can be written.
func TestSeatRows_ATaskThatFailsIsLookedAtAgain(t *testing.T) {
	for name, c := range map[string]struct {
		kind  errorx.Kind
		again int
	}{"by itself": {errorx.KindInternal, 1}, "nothing is written now": {errorx.KindUnavailable, 0}} {
		t.Run(name, func(t *testing.T) {
			w := newSeatRowsHTTP(t)
			w.moveTasks(true)
			w.give("ada", w.address)
			w.seats("bob")
			w.api.WithTasks(failing{
				Repository: taskpg.New(keySpace(t, w.db).Scoped(seal.Tasks)), err: errorx.New(c.kind, "no"),
			})
			w.moving()
			require.Eventually(t, func() bool {
				var taken bool
				require.NoError(t, w.db.QueryRow(context.Background(),
					`SELECT due_at > now() FROM bot_seat_task_moves`).Scan(&taken))
				return taken
			}, 20*time.Second, 20*time.Millisecond)
			time.Sleep(200 * time.Millisecond)
			var again int
			require.NoError(t, w.db.QueryRow(context.Background(),
				`SELECT count(*) FROM bot_seat_task_left WHERE again`).Scan(&again))
			assert.Equal(t, c.again, again)
			assert.Equal(t, 1, w.left(), "the work is kept")
		})
	}
}

// TestSeatRows_ATaskThatMayNotGoStaysAndTellsWhoAsked holds what the
// store does with a task whose bot, or whose giver, is not there to take
// it.
func TestSeatRows_ATaskThatMayNotGoStaysAndTellsWhoAsked(t *testing.T) {
	ctx := t.Context()
	w := newRowWorld(t, "seatrows")
	gone := grn.New(w.org.Identifier, "registered-bot", uuid.NewString()).String()
	made := w.given(t, w.bob.ID)

	got, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID}, To: gone})
	require.NoError(t, err)
	assert.Equal(t, w.ada.ID, got)

	got, err = w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.cara.ID}, To: w.cara.ID})
	require.NoError(t, err)
	assert.Empty(t, got, "no longer theirs")
	after, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, made.Last.ID, after.Last.ID, "neither moved it")

	// A run on it takes nobody in when garam passes the task on, and is
	// not stopped: nobody worded or asked anything.
	var run string
	require.NoError(t, w.pool.QueryRow(ctx, `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id)
		VALUES ($1, $2, 'given', $3) RETURNING id`, w.org.String(), gone, made.ID).Scan(&run))

	// Who asked for it is of those it is taken from, and nobody else
	// answers for it.
	got, err = w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID, w.ada.ID}})
	require.NoError(t, err)
	assert.Empty(t, got)
	after, err = w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, w.bob.ID, after.Head.Assignee, "nobody is left to take it back")
	seated, err := w.tasks.Seated(ctx, w.org, []string{w.ada.ID})
	require.NoError(t, err)
	assert.Empty(t, seated, "asking for a task is not having it")

	got, err = w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID}})
	require.NoError(t, err)
	assert.Empty(t, got)
	after, err = w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, w.ada.ID, after.Head.Assignee)
	assert.Empty(t, after.Last.By, "garam's, where nobody is known")
	var stopped bool
	var askers int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT stop_at IS NOT NULL OR ended_at IS NOT NULL,
		(SELECT count(*) FROM bot_run_askers WHERE run_id = r.id) FROM bot_runs r WHERE id = $1`, run).Scan(&stopped, &askers))
	assert.False(t, stopped)
	assert.Zero(t, askers)

	var nobodys int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM task_moves WHERE task_id = $1 AND by_grn IS NULL`, made.ID).Scan(&nobodys))
	assert.Equal(t, 1, nobodys)

	finished := w.given(t, w.bob.ID)
	w.move(t, w.bob, finished, task.Step{Move: rules.MoveFinish})
	got, err = w.tasks.Reseat(ctx, w.org, finished.ID, task.Reseat{From: []string{w.bob.ID}, To: w.cara.ID})
	require.NoError(t, err)
	assert.Empty(t, got)
	after, err = w.tasks.Read(ctx, w.org, w.ada.ID, finished.ID)
	require.NoError(t, err)
	assert.Equal(t, w.bob.ID, after.Head.Assignee, "one that is done stays")

	got, err = w.tasks.Reseat(ctx, w.org, uuid.NewString(), task.Reseat{From: []string{w.bob.ID}})
	require.NoError(t, err)
	assert.Empty(t, got, "no task is there")
}
