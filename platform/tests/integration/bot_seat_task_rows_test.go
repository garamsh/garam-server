package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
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
	// A place is no right to what stands there.
	ids, _ = w.listed("ada", "?pageToken="+listfilter.At(time.Now().Add(time.Hour), uuid.NewString()).Token())
	assert.Equal(t, []string{two, one}, ids)
	w.decisions.forbid(w.member("ada"), org.ActionTaskRead)
	ids, _ = w.listed("ada", "")
	assert.Empty(t, ids, "a reader of no task")
	w.decisions.permit(w.member("ada"), org.ActionTaskRead)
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

// SeatedFor names the other one first, and no more than were asked for.
func (s saysOtherwise) SeatedFor(
	ctx context.Context, org grn.GRN, viewer string, whom []string, after *task.Place, limit int,
) ([]task.Seated, error) {
	out, err := s.Repository.SeatedFor(ctx, org, viewer, whom, after, limit)
	if after == nil {
		out = append([]task.Seated{{ID: s.other, MovedAt: time.Now().Add(time.Hour)}}, out...)
	}
	return out[:min(len(out), limit)], err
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
	first := w.give("ada", w.address)
	id := w.give("ada", w.address)
	other := w.give("ada", w.member("ada").String())
	w.api.WithRegistrations(registrationpg.New(w.db, keySpace(t, w.db)))
	w.api.WithTasks(saysOtherwise{
		Repository: taskpg.New(keySpace(t, w.db).Scoped(seal.Tasks)),
		other:      other, asked: w.member("bob").String(),
	})
	ids, _ := w.listed("ada", "")
	assert.Equal(t, []string{id, first}, ids)
	// What is dropped does not leave a page short of those that follow.
	ids, next := w.listed("ada", "?pageSize=1")
	assert.Equal(t, []string{id}, ids)
	assert.NotEmpty(t, next)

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
	other := rowWorld{registrationWorld: registrationWorldIn(t, w.pool, "seatabroad")}
	other.cara = task.Actor{ID: other.sender.String()}
	abroad := other.bot(t).ID
	made := w.given(t, w.bob.ID)
	stays := func(why string, r task.Reseat, told string) {
		t.Helper()
		got, err := w.tasks.Reseat(ctx, w.org, made.ID, r)
		require.NoError(t, err, why)
		assert.Equal(t, told, got, why)
		after, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
		require.NoError(t, err, why)
		assert.Equal(t, made.Last.ID, after.Last.ID, why)
	}
	suspend := func(who string, is bool) {
		t.Helper()
		execSQL(t, w.pool, `UPDATE org_members SET suspended_at = CASE WHEN $3::boolean THEN now() END
			WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), who, is)
	}
	bob := []string{w.bob.ID}
	stays("a bot that is not there", task.Reseat{From: bob, To: gone}, w.ada.ID)
	stays("another organization's bot", task.Reseat{From: bob, To: abroad}, w.ada.ID)
	suspend(w.cara.ID, true)
	stays("one who is suspended", task.Reseat{From: bob, To: w.cara.ID}, w.ada.ID)
	suspend(w.cara.ID, false)
	stays("no longer theirs", task.Reseat{From: []string{w.cara.ID}, To: w.cara.ID}, "")
	stays("nobody is left to take it back", task.Reseat{From: []string{w.bob.ID, w.ada.ID}}, w.ada.ID)
	suspend(w.ada.ID, true)
	got, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: bob})
	require.NoError(t, err)
	assert.Equal(t, w.org.String(), got, "the administrators, where who asked is away")
	suspend(w.ada.ID, false)

	seated, err := w.tasks.Seated(ctx, w.org, []string{w.ada.ID})
	require.NoError(t, err)
	assert.Empty(t, seated, "asking for a task is not having it")

	finished := w.given(t, w.bob.ID)
	w.move(t, w.bob, finished, task.Step{Move: rules.MoveFinish})
	got, err = w.tasks.Reseat(ctx, w.org, finished.ID, task.Reseat{From: bob, To: w.cara.ID})
	require.NoError(t, err)
	assert.Empty(t, got)
	after, err := w.tasks.Read(ctx, w.org, w.ada.ID, finished.ID)
	require.NoError(t, err)
	assert.Equal(t, w.bob.ID, after.Head.Assignee, "one that is done stays")

	got, err = w.tasks.Reseat(ctx, w.org, uuid.NewString(), task.Reseat{From: bob})
	require.NoError(t, err)
	assert.Empty(t, got, "no task is there")
}

// TestSeatRows_ATaskPassedOnIsGaramsWrite takes nobody into a run on it
// whoever confirmed the change of hands, withdraws what the one it leaves
// asked, and drops who confirmed it.
func TestSeatRows_ATaskPassedOnIsGaramsWrite(t *testing.T) {
	ctx := t.Context()
	for name, named := range map[string]bool{"nobody known": false, "an administrator": true} {
		t.Run(name, func(t *testing.T) {
			w := newRowWorld(t, "seatpassed")
			by := ""
			if named {
				by = w.cara.ID
			}
			// bob stays in the task, as who is accountable for it.
			made, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{
				ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID, Accountable: w.bob.ID,
			})
			require.NoError(t, err)
			w.move(t, w.bob, made, task.Step{Move: rules.MoveAsk, To: w.ada.ID, Ask: &rules.Question{Text: "Which?"}})
			execSQL(t, w.pool, `UPDATE tasks SET confirmed_by = $2, confirmed_version = 1 WHERE id = $1`, made.ID, w.ada.ID)
			var run string
			require.NoError(t, w.pool.QueryRow(ctx, `INSERT INTO bot_runs (org_grn, bot_grn, kind, task_id)
				VALUES ($1, $2, 'given', $3) RETURNING id`, w.org.String(),
				grn.New(w.org.Identifier, "registered-bot", uuid.NewString()).String(), made.ID).Scan(&run))

			got, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID}, To: w.cara.ID, By: by})
			require.NoError(t, err)
			assert.Empty(t, got)

			after, err := w.tasks.Read(ctx, w.org, w.ada.ID, made.ID)
			require.NoError(t, err)
			assert.Equal(t, w.cara.ID, after.Head.Assignee)
			assert.Equal(t, by, after.Last.By)
			require.Len(t, after.Questions, 1)
			assert.False(t, after.Questions[0].Open(), "what the one it leaves asked is withdrawn")
			var stopped, confirmed bool
			var askers, garams int
			require.NoError(t, w.pool.QueryRow(ctx, `SELECT stop_at IS NOT NULL OR ended_at IS NOT NULL,
				(SELECT count(*) FROM bot_run_askers WHERE run_id = r.id) FROM bot_runs r WHERE id = $1`, run).Scan(&stopped, &askers))
			assert.False(t, stopped)
			assert.Zero(t, askers)
			require.NoError(t, w.pool.QueryRow(ctx, `SELECT confirmed_by IS NOT NULL OR confirmed_version IS NOT NULL
				FROM tasks WHERE id = $1`, made.ID).Scan(&confirmed))
			assert.False(t, confirmed)
			require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM task_changes WHERE task_id = $1 AND via = 'garam'`,
				made.ID).Scan(&garams))
			assert.Equal(t, 1, garams)
		})
	}
}

// TestSeatRows_ATaskIsNotPassedWhereNoPersonWouldBeInIt leaves one that
// an organization's bot that nobody owns asked for, and tells its
// administrators.
func TestSeatRows_ATaskIsNotPassedWhereNoPersonWouldBeInIt(t *testing.T) {
	ctx := t.Context()
	w := newRowWorld(t, "seatnoperson")
	company := grn.New(w.org.Identifier, "bot", "seatnoperson-company").String()
	execSQL(t, w.pool, `INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at,
		name, provisioning_since, runtime_since) VALUES ($1, $2, 'ready', 'connected', now(), now(), 'Company', now(), now())`,
		company, w.org.String())
	bot := task.Actor{ID: company, Bot: true, Messages: true}
	made, err := w.tasks.Make(ctx, w.org, bot, task.Draft{ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID})
	require.NoError(t, err)

	got, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID}})
	require.NoError(t, err)
	assert.Equal(t, w.org.String(), got)
	after, err := w.tasks.Read(ctx, w.org, w.bob.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, w.bob.ID, after.Head.Assignee)
}

// TestSeatRows_ATaskWithoutWhoAskedGoesBackToWhoIsAccountable passes
// over who it is taken from.
func TestSeatRows_ATaskWithoutWhoAskedGoesBackToWhoIsAccountable(t *testing.T) {
	ctx := t.Context()
	w := newRowWorld(t, "seataccountable")
	made, err := w.tasks.Make(ctx, w.org, w.ada, task.Draft{
		ID: uuid.NewString(), Title: "Count", Assignee: w.bob.ID, Accountable: w.cara.ID,
	})
	require.NoError(t, err)

	got, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID, w.ada.ID}})
	require.NoError(t, err)
	assert.Empty(t, got)
	after, err := w.tasks.Read(ctx, w.org, w.cara.ID, made.ID)
	require.NoError(t, err)
	assert.Equal(t, w.cara.ID, after.Head.Assignee)
}

// TestSeatRows_APassWaitsForAMembersRemoval reads whom it names as they
// stand after it.
func TestSeatRows_APassWaitsForAMembersRemoval(t *testing.T) {
	ctx := t.Context()
	w := newRowWorld(t, "seatlocked")
	made := w.given(t, w.bob.ID)
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.org.String())
	require.NoError(t, err)
	type answer struct {
		stayed string
		err    error
	}
	done := make(chan answer, 1)
	go func() {
		stayed, err := w.tasks.Reseat(ctx, w.org, made.ID, task.Reseat{From: []string{w.bob.ID}, To: w.cara.ID})
		done <- answer{stayed, err}
	}()
	awaitLockWaiters(t, w.pool, tx, 1)
	_, err = tx.Exec(ctx, `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`,
		w.org.String(), w.cara.ID)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	assert.Equal(t, answer{stayed: w.ada.ID}, <-done)
}

// told are the notes who has been sent.
func (w seatRowsHTTP) told(who string) (bodies []string) {
	w.coworkHTTP.t.Helper()
	for _, m := range jsonObjects(w.seen(who, "/v1/me/bot-replies")["mail"]) {
		bodies = append(bodies, m["body"].(string))
	}
	return bodies
}

// TestSeatRows_TheLastLookTellsWhoAsked leaves no task that never moves
// without a word.
func TestSeatRows_TheLastLookTellsWhoAsked(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	id := w.give("ada", w.address)
	w.seats("bob")
	execSQL(t, w.db, `UPDATE bot_seat_task_moves SET tries = $1`, seat.MaxTaskLooks-1)
	w.api.WithRegistrations(registrationpg.New(w.db, keySpace(t, w.db)))
	w.api.WithTasks(failing{
		Repository: taskpg.New(keySpace(t, w.db).Scoped(seal.Tasks)), err: errorx.New(errorx.KindInternal, "no"),
	})
	w.moving()
	w.moved()
	told := w.told("ada")
	require.Len(t, told, 1)
	assert.Contains(t, told[0], id)
	assert.Empty(t, w.told("bob"))
}

// TestSeatRows_ATaskThatDoesNotOpenIsToldToTheAdministrators whose it is
// cannot be read.
func TestSeatRows_ATaskThatDoesNotOpenIsToldToTheAdministrators(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	id := w.give("ada", w.address)
	other := w.give("ada", w.member("ada").String())
	execSQL(t, w.db, `UPDATE tasks SET head = o.head FROM tasks o WHERE o.id = $1 AND tasks.id = $2`, other, id)
	assert.EqualValues(t, 0, w.openTasks(), "which seat it is of is not known")
	w.api.WithRegistrations(registrationpg.New(w.db, keySpace(t, w.db)))
	w.seats("bob")
	w.moving()
	w.moved()
	for _, admin := range []string{"ada", "bob"} {
		told := w.told(admin)
		require.Len(t, told, 1, admin)
		assert.Contains(t, told[0], id)
		assert.NotContains(t, told[0], other)
	}
}

// TestSeatRows_TheListSaysGaramOfAMoveNobodyMade names garam there, and
// nobody else.
func TestSeatRows_TheListSaysGaramOfAMoveNobodyMade(t *testing.T) {
	w := newSeatRowsHTTP(t)
	w.moveTasks(true)
	w.give("ada", w.address)
	movedBy := func() any {
		t.Helper()
		got := jsonObjects(w.seen("ada", w.path+"/tasks")["tasks"])
		require.Len(t, got, 1)
		return got[0]["last"].(map[string]any)["by"]
	}
	assert.Equal(t, w.member("ada").String(), movedBy().(map[string]any)["id"], "who gave it")

	w.seats("bob")
	execSQL(t, w.db, `UPDATE bot_seat_task_moves SET by_grn = NULL`)
	w.moving()
	w.moved()
	assert.Equal(t, map[string]any{"id": "", "name": "garam", "bot": false}, movedBy())
}
