package integration_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mayAll answers that everyone reads, and but those named.
func mayAll(but ...string) document.MayRead {
	return func(_ context.Context, _ grn.GRN, _ string, who []string) (map[string]bool, []string, error) {
		out := map[string]bool{}
		for _, w := range who {
			out[w] = !slices.Contains(but, w)
		}
		return out, nil, nil
	}
}

// diesAt is a move whose program ends at a task past the first n.
type diesAt struct {
	*taskpg.Store
	n int
}

var errDied = errors.New("the program ended")

func (d *diesAt) Import(ctx context.Context, t pgx.Tx, keys seal.PageKeys, org grn.GRN, in task.Incoming) error {
	if d.n == 0 {
		return errDied
	}
	d.n--
	return d.Store.Import(ctx, t, keys, org, in)
}

// oldTask makes a task as it was kept before, as ada, and answers its ID.
func (h *coworkHTTP) oldTask(draft map[string]any) string {
	h.t.Helper()
	status, _, made := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", draft)
	require.Equal(h.t, http.StatusCreated, status, made)
	return made["page"].(string)
}

func (h *coworkHTTP) seen(who, path string) map[string]any {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodGet, path, nil)
	require.Equal(h.t, http.StatusOK, status, "%s: %v", path, body)
	return body
}

// unmarked takes out of questions the mark the new form says of words:
// those of a person are their own, which the old form did not say.
func unmarked(t *testing.T, questions any) any {
	t.Helper()
	for _, q := range questions.([]any) {
		q := q.(map[string]any)
		for _, of := range []any{q, q["answer"]} {
			if of, ok := of.(map[string]any); ok {
				assert.NotEqual(t, true, of["outside"], of)
				delete(of, "outside")
			}
		}
	}
	return questions
}

// shownAs is what a task says of itself, in either form.
func shownAs(of map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"title", "status", "assignee", "requestedBy", "accountable", "questions", "last", "due"} {
		out[k] = of[k]
	}
	return out
}

// Every shape a task had is the same task once moved (garam-server
// ADR-0467 decision 17).
func TestTaskMove_EveryTaskIsTheSameTaskAfterwards(t *testing.T) {
	h := newServiceHTTP(t)
	const pages = "/v1/orgs/acme/cowork/pages/"
	bob := h.user("bob")
	ask := map[string]any{"text": "Which?", "buttons": []any{map[string]any{"label": "A", "kind": "primary"}}}

	asked := h.oldTask(map[string]any{"title": "Asked", "assignee": bob, "ask": ask})
	answered := h.oldTask(map[string]any{"title": "Answered", "assignee": bob, "ask": ask})
	q := h.seen("bob", pages+answered+"/questions")["questions"].([]any)[0].(map[string]any)["id"].(string)
	status, _, out := h.do("bob", http.MethodPost, pages+answered+"/questions/"+q+"/answer", map[string]any{"button": 0})
	require.Equal(t, http.StatusOK, status, out)
	done := h.oldTask(map[string]any{"title": "Done", "assignee": h.user("ada")})
	over := h.seen("ada", pages+done+"/task")["last"].(map[string]any)["id"]
	status, _, out = h.do("ada", http.MethodPost, pages+done+"/task/moves", map[string]any{"move": "finish", "over": over})
	require.Equal(t, http.StatusOK, status, out)
	unassigned := h.oldTask(map[string]any{"title": "Nobody's"})
	trashed := h.oldTask(map[string]any{"title": "Trashed", "assignee": bob})
	status, _, out = h.do("ada", http.MethodDelete, "/v1/orgs/acme/cowork/nodes/"+trashed, nil)
	require.Less(t, status, http.StatusBadRequest, out)

	errand := uuid.NewString()
	execSQL(t, h.db, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, state,
		runs, session_id, run_key, heard_at, conversation)
		VALUES ($1, $2, $3, $4, $5, 'Scout', 'working', 1, $6, repeat('a', 43), now(), 1)`,
		bob, errand, h.acme.String(), asked, "grn:acme/iam/registered-bot/"+uuid.NewString(), uuid.NewString())

	open := []string{asked, answered, done, unassigned}
	before := map[string][3]map[string]any{}
	for _, id := range open {
		before[id] = [3]map[string]any{
			shownAs(h.seen("ada", pages+id+"/task")),
			h.seen("ada", pages+id+"/task/moves"),
			h.seen("ada", pages+id+"/questions"),
		}
	}

	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	// Who may read is the policy service's answer.
	may := h.api.MoveReads(func(ctx context.Context, org grn.GRN) ([]document.ErrandReader, error) {
		return h.store.OrgReaders(ctx, org, 100)
	})
	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, may))
	// A move that ran already makes nothing twice.
	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, mayAll()))

	for _, id := range open {
		one := orgTasks + "/" + id
		assert.Equal(t, before[id][0], shownAs(h.seen("ada", one)), id)
		assert.Equal(t, before[id][1]["moves"], h.seen("ada", one+"/moves")["moves"], id)
		assert.Equal(t, before[id][2]["questions"], unmarked(t, h.seen("ada", one+"/questions")["questions"]), id)
	}
	status, _, out = h.do("ada", http.MethodGet, orgTasks+"/"+trashed, nil)
	assert.Equal(t, http.StatusNotFound, status, "a task in the trash is held: %v", out)

	count := func(sql string, args ...any) (n int) {
		t.Helper()
		require.NoError(t, h.db.QueryRow(context.Background(), sql, args...).Scan(&n))
		return n
	}
	assert.Equal(t, 5, count(`SELECT count(*) FROM tasks WHERE org_grn = $1`, h.acme.String()))
	assert.Equal(t, 1, count(`SELECT count(*) FROM task_held WHERE task_id = $1`, trashed))
	// No run goes on over the move.
	assert.Equal(t, 1, count(`SELECT count(*) FROM task_errands
		WHERE id = $1 AND task_id = $2 AND state = 'stopped' AND stopped_why = 'cut_off'`, errand, asked))
	assert.Equal(t, 1, count(`SELECT count(*) FROM task_errand_events WHERE errand_id = $1 AND why = 'cut_off'`, errand))
}

// Nobody reads by the move what they could not read before it (garam-server
// ADR-0467 decision 17).
func TestTaskMove_WhoMayNotReadIsLeftOut(t *testing.T) {
	h := newServiceHTTP(t)
	bob := h.user("bob")
	id := h.oldTask(map[string]any{"title": "Secret", "assignee": bob, "ask": map[string]any{
		"text": "Which?", "buttons": []any{map[string]any{"label": "A", "kind": "primary"}},
	}})
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, mayAll(bob)))

	shown := h.seen("ada", orgTasks+"/"+id)
	assert.Equal(t, "review", shown["status"], shown)
	assert.Contains(t, fmt.Sprint(shown["last"].(map[string]any)["to"]), "ada", "who asked takes it back")
	status, _, out := h.do("bob", http.MethodGet, orgTasks+"/"+id, nil)
	assert.Equal(t, http.StatusNotFound, status, out)
	var withdrawn bool
	require.NoError(t, h.db.QueryRow(context.Background(),
		`SELECT withdrawn_at IS NOT NULL FROM task_questions WHERE task_id = $1`, id).Scan(&withdrawn))
	assert.True(t, withdrawn, "a question nobody can answer is withdrawn")
}

// A move that ends half way goes on where it stopped, and the tasks open
// only once it is whole (garam-server ADR-0467 decision 18).
func TestTaskMove_AMoveThatDiedGoesOn(t *testing.T) {
	h := newServiceHTTP(t)
	const many = 103
	var last string
	for i := range many {
		last = h.oldTask(map[string]any{"title": fmt.Sprintf("Task %d", i)})
	}
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	err := h.store.MoveTasks(context.Background(), h.acme, &diesAt{Store: to, n: 101}, mayAll())
	require.ErrorIs(t, err, errDied)
	var n int
	count := func() int {
		require.NoError(t, h.db.QueryRow(context.Background(),
			`SELECT count(*) FROM tasks WHERE org_grn = $1`, h.acme.String()).Scan(&n))
		return n
	}
	assert.Equal(t, 100, count(), "what was whole is kept")
	status, _, out := h.do("ada", http.MethodGet, orgTasks+"/"+last, nil)
	assert.Equal(t, http.StatusServiceUnavailable, status, out)

	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, mayAll()))
	assert.Equal(t, many, count())
	h.seen("ada", orgTasks+"/"+last)
}

// The notices of a mention or a reply are rows of the Inbox once moved,
// those of no organization too, each once and read where it was (garam-
// server ADR-0467 decision 17).
func TestTaskMove_NoticesBecomeRowsOfTheInbox(t *testing.T) {
	h := newServiceHTTP(t)
	page := h.page("Menu", "page")["id"].(string)
	comments := "/v1/orgs/acme/cowork/nodes/" + page + "/comments"
	status, _, first := h.do("bob", http.MethodPost, comments, map[string]any{"body": "when?"})
	require.Equal(t, http.StatusCreated, status, first)
	status, _, out := h.do("ada", http.MethodPost, comments, map[string]any{"body": "now", "thread": first["id"]})
	require.Equal(t, http.StatusCreated, status, out)
	count := func(sql string) (n int) {
		t.Helper()
		require.NoError(t, h.db.QueryRow(context.Background(), sql).Scan(&n))
		return n
	}
	kept := count(`SELECT count(*) FROM cowork_notices WHERE kind IN ('mentioned', 'replied')`)
	require.NotZero(t, kept)
	last := count(`SELECT nextval(pg_get_serial_sequence('cowork_events', 'number'))`)

	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	for range 2 {
		require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, mayAll()))
		require.NoError(t, h.store.MoveOwnNotices(context.Background(), to))
	}
	assert.Equal(t, kept, count(`SELECT count(*) FROM inbox_rows WHERE of_type = 'event' AND event_kind = 'replied'
		AND owner_grn = 'grn:root/iam/user/bob' AND locator LIKE 'comment=%' AND read_at IS NULL`))
	assert.Greater(t, count(`SELECT min(event) FROM inbox_rows WHERE of_type = 'event'`), last,
		"under numbers of the events' own sequence")
	assert.Equal(t, 1, count(`SELECT count(*) FROM notice_moving WHERE moved_at IS NOT NULL`))
}

// The move asks the policy service who reads each page, and who manages
// one stands in for whom it leaves out (garam-server ADR-0467 decision
// 17).
func TestTaskMove_ThePolicyServiceSaysWhoReads(t *testing.T) {
	h := newServiceHTTP(t)
	page := h.page("Plans", "page")["id"].(string)
	may := h.api.MoveReads(func(ctx context.Context, org grn.GRN) ([]document.ErrandReader, error) {
		return h.store.OrgReaders(ctx, org, 100)
	})
	eve := h.user("eve")
	read, managers, err := may(context.Background(), h.acme, page, []string{h.user("ada"), eve})
	require.NoError(t, err)
	assert.True(t, read[h.user("ada")])
	assert.False(t, read[eve], "one of no membership reads nothing")
	assert.Contains(t, managers, h.user("ada"))
	assert.NotContains(t, managers, eve)
}

// From the organization's mark on, every old operation on tasks answers
// that the app is to be updated, and the old lists of every organization
// say so once the tasks left each of the caller's (garam-server ADR-0467
// decision 21).
func TestTaskMove_TheOldOperationsAreGone(t *testing.T) {
	h := newServiceHTTP(t)
	page := h.oldTask(map[string]any{"title": "Sweep"})
	const cowork = "/v1/orgs/acme/cowork"
	old := []struct{ method, path string }{
		{http.MethodPost, cowork + "/tasks"},
		{http.MethodGet, cowork + "/pages/" + page + "/task"},
		{http.MethodGet, cowork + "/pages/" + page + "/tasks"},
		{http.MethodGet, cowork + "/pages/" + page + "/task/moves"},
		{http.MethodGet, cowork + "/pages/" + page + "/questions"},
		{http.MethodPut, cowork + "/pages/" + page + "/task/later"},
		{http.MethodPut, cowork + "/tasks/" + page + "/errand"},
		{http.MethodGet, "/v1/me/cowork/tasks"},
		{http.MethodGet, "/v1/me/cowork/tasks/done"},
		{http.MethodGet, "/v1/me/cowork/notices"},
	}
	h.moveTasks(true)
	for _, op := range old {
		status, _, out := h.do("ada", op.method, op.path, map[string]any{"title": "Mop"})
		assert.Equal(t, http.StatusGone, status, "%s %s: %v", op.method, op.path, out)
		assert.Equal(t, "app.update_needed", out["reason"], "%s %s", op.method, op.path)
	}
	status, _, out := h.do("eve", http.MethodGet, cowork+"/pages/"+page+"/task", nil)
	assert.NotEqual(t, http.StatusGone, status, "who may not ask is told nothing of the move: %v", out)
}

// An organization made since the move has nothing kept where tasks were
// before, so it is marked moved as it is made.
func TestTaskMove_ANewOrganizationIsMovedFromTheStart(t *testing.T) {
	h := newCoworkHTTP(t)
	ctx := context.Background()
	later := orgRootGRN("later")
	require.NoError(t, h.orgs.CreateOrg(ctx, org.NewOrganization(later, "later")))
	ada := grn.New(grn.RootOwner, user.ServiceType, "ada")
	require.NoError(t, h.orgs.AddMember(ctx, org.NewMembership(later, ada, org.RoleOwner)))

	status, _, body := h.do("ada", http.MethodPost, "/v1/orgs/later/tasks",
		map[string]any{"id": uuid.NewString(), "title": "Count"})
	assert.Equal(t, http.StatusCreated, status, body)
	status, _, body = h.do("ada", http.MethodPost, "/v1/orgs/later/cowork/tasks",
		map[string]any{"title": "Count"})
	assert.Equal(t, http.StatusGone, status, body)
}

// Once tasks are rows of their own, what is written on a page says
// nothing of a task (garam-server ADR-0467 decision 18).
func TestTaskMove_APagesValuesMakeNoTaskAfterwards(t *testing.T) {
	h := newServiceHTTP(t)
	const pages = "/v1/orgs/acme/cowork/pages"
	page := h.oldTask(map[string]any{"title": "Sweep"})
	kept := func() (n int) {
		t.Helper()
		require.NoError(t, h.db.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM cowork_tasks)
			+ (SELECT count(*) FROM cowork_task_people) + (SELECT count(*) FROM cowork_task_moves)
			+ (SELECT count(*) FROM cowork_questions)`).Scan(&n))
		return n
	}
	mine := func() (n int) {
		t.Helper()
		for _, list := range []string{"/my-todos", "/agenda/assigned"} {
			got := h.seen("ada", "/v1/orgs/acme/cowork"+list)
			of := map[string]string{"/my-todos": "nodes", "/agenda/assigned": "entries"}[list]
			n += len(got[of].([]any))
		}
		return n
	}
	status, _, out := h.do("ada", http.MethodPost, pages,
		map[string]any{"title": "Mine", "properties": map[string]any{"assignee": h.user("ada")}})
	require.Equal(t, http.StatusCreated, status, out)
	require.NotZero(t, mine())
	before := kept()
	h.moveTasks(true)
	// A page that was a task is no to-do of anybody's any more.
	assert.Zero(t, mine())

	values := map[string]any{"assignee": h.user("bob"), "status": "done"}
	status, _, out = h.do("ada", http.MethodPost, pages, map[string]any{"title": "Mop", "properties": values})
	require.Equal(t, http.StatusCreated, status, out)
	// No rule of tasks fills in who asked.
	status, _, out = h.do("ada", http.MethodPost, pages,
		map[string]any{"title": "Dust", "properties": map[string]any{"assignee": values["assignee"]}})
	require.Equal(t, http.StatusCreated, status, out)
	assert.NotContains(t, out["properties"], string(cowork.PropertyRequestedBy))
	was := h.seen("ada", pages+"/"+page)
	status, _, out = h.do("ada", http.MethodPatch, pages+"/"+page+"/properties",
		map[string]any{"version": was["version"], "properties": values})
	require.Equal(t, http.StatusOK, status, out)

	assert.Equal(t, before, kept(), "%v", out["properties"])
}

// A moved organization's old rows say what they said when it moved, and
// no more than has to go on until they are dropped (garam-server ADR-0467
// decision 19).
func TestTaskMove_TheOldRowsAreFrozen(t *testing.T) {
	h := newServiceHTTP(t)
	ctx := context.Background()
	bob := h.user("bob")
	page := h.oldTask(map[string]any{"title": "Sweep", "assignee": bob,
		"ask": map[string]any{"text": "Which?"}})
	errand := uuid.NewString()
	execSQL(t, h.db, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, state,
		runs, session_id, run_key, heard_at, conversation)
		VALUES ($1, $2, $3, $4, $5, 'Scout', 'working', 1, $6, repeat('a', 43), now(), 1)`,
		bob, errand, h.acme.String(), page, "grn:acme/iam/registered-bot/"+uuid.NewString(), uuid.NewString())
	h.moveTasks(true)

	refused := func(query string, args ...any) {
		t.Helper()
		_, err := h.db.Exec(ctx, query, args...)
		assert.ErrorContains(t, err, "keeps what it held when tasks moved", query)
	}
	refused(`UPDATE cowork_tasks SET done_at = now()`)
	refused(`UPDATE cowork_task_people SET moved_at = now()`)
	refused(`UPDATE cowork_task_moves SET said = '\x00'`)
	refused(`UPDATE cowork_questions SET withdrawn_at = now()`)
	refused(`INSERT INTO cowork_task_people (node_id, who_grn, moved_at) VALUES ($1, 'x', now())`, page)
	refused(`INSERT INTO cowork_notices (node_id, by_grn, kind, at) VALUES ($1, 'x', 'mention', now())`, page)
	refused(`UPDATE cowork_errands SET node_id = gen_random_uuid()`)

	through := func(query string, args ...any) {
		t.Helper()
		tag, err := h.db.Exec(ctx, query, args...)
		require.NoError(t, err, query)
		assert.Positive(t, tag.RowsAffected(), query)
	}
	tx, err := h.db.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT set_config('garam.resealing', 'on', true)`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE cowork_task_moves SET said = said || '\x00'::bytea`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	through(`UPDATE cowork_errands SET bot_name = '', bot_look = NULL`)
	through(`UPDATE cowork_nodes SET trashed_at = now() WHERE id = $1`, page)
	var state string
	require.NoError(t, h.db.QueryRow(ctx, `SELECT state FROM cowork_errands`).Scan(&state))
	assert.Equal(t, "over", state, "the trash still ends the errand")
	through(`DELETE FROM org_members WHERE user_grn = $1`, bob)
	through(`DELETE FROM cowork_nodes WHERE id = $1`, page)
}

// The way back deletes what the move made and lets the old rows be
// written, and refuses where anything was changed since, unless that is
// to be lost (garam-server ADR-0467 decision 19).
func TestTaskMove_IsTakenBack(t *testing.T) {
	h := newServiceHTTP(t)
	ctx := context.Background()
	page := h.oldTask(map[string]any{"title": "Sweep", "assignee": h.user("bob")})
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	move := func() { require.NoError(t, h.store.MoveTasks(ctx, h.acme, to, mayAll())) }
	count := func(table string) (n int) {
		t.Helper()
		require.NoError(t, h.db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n))
		return n
	}
	back := func(lose bool) error {
		t.Helper()
		pages, err := h.store.TaskPagesChanged(ctx)
		require.NoError(t, err)
		if err := to.Back(ctx, pages, lose, h.store.ForgetEvents); err != nil {
			return err
		}
		return h.store.ForgetTaskPageChanges(ctx)
	}

	move()
	require.NoError(t, back(false), "right after the move")
	assert.Zero(t, count("tasks")+count("task_moving")+count("inbox_rows"))
	status, _, out := h.do("ada", http.MethodPut, "/v1/orgs/acme/cowork/tasks/"+page+"/errand", map[string]any{})
	assert.NotEqual(t, http.StatusGone, status, "%v", out)
	execSQL(t, h.db, `UPDATE cowork_tasks SET done_at = now()`)
	execSQL(t, h.db, `UPDATE cowork_tasks SET done_at = NULL`)

	// A page that went to the trash counts, and so does a new task.
	move()
	status, _, out = h.do("ada", http.MethodDelete, "/v1/orgs/acme/cowork/nodes/"+page, nil)
	require.Less(t, status, http.StatusBadRequest, out)
	status, _, out = h.do("ada", http.MethodPost, "/v1/orgs/acme/tasks",
		map[string]any{"id": uuid.NewString(), "title": "Mop"})
	require.Equal(t, http.StatusCreated, status, out)
	var changed taskpg.ChangedError
	require.ErrorAs(t, back(false), &changed)
	assert.EqualValues(t, 2, changed.Count)
	assert.Equal(t, 1, count("task_moving"), "nothing was taken back")
	require.NoError(t, back(true))
	assert.Zero(t, count("tasks")+count("task_moving")+count("cowork_task_page_changes"))
}

// A page that did not open is listed until it is let go (garam-server
// ADR-0467 decision 20).
func TestTaskMove_APageThatDidNotOpenIsListedUntilLetGo(t *testing.T) {
	h := newServiceHTTP(t)
	ctx := context.Background()
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	page := uuid.NewString()
	execSQL(t, h.db, `INSERT INTO task_move_unopened (org_grn, page_id) VALUES ($1, $2)`, h.acme.String(), page)

	listed, err := to.UnopenedPages(ctx)
	require.NoError(t, err)
	assert.Equal(t, []taskpg.Unopened{{Org: h.acme, Page: page}}, listed)
	left, err := to.Leave(ctx, h.acme, page)
	require.NoError(t, err)
	assert.True(t, left)
	left, err = to.Leave(ctx, h.acme, page)
	require.NoError(t, err)
	assert.False(t, left)
}

// What the owner of an errand was asked, what they answered and what
// they let by it are the task's once moved.
func TestTaskMove_WhatAnErrandAskedIsMovedWithIt(t *testing.T) {
	ctx := context.Background()
	w := newRunWorld(t, "errand-asks-moved")
	page, _, word := w.taken()
	about := w.give(w.ada, w.bob, nil)
	require.NoError(t, w.asksToRead(word, page, about))
	read := w.asked(page).ID
	require.NoError(t, w.answer(page, document.ErrandAnswer{Press: document.ErrandLet}))
	_, word = w.again(page)
	require.NoError(t, w.asks(word, page, document.ErrandQuestion{Kind: document.ErrandAsksQuestion, Asks: cowork.Question{
		Text: "Which one?", Buttons: []cowork.Button{{Label: "This", Kind: cowork.ButtonPrimary, Note: "the first"}, {Label: "That", Kind: cowork.ButtonDefault}},
	}}))
	one := 1
	require.NoError(t, w.answer(page, document.ErrandAnswer{Button: &one}))
	before := w.asked(page)

	to := taskpg.New(keySpace(t, w.w.pool).Scoped(seal.Tasks))
	require.NoError(t, w.store.MoveTasks(ctx, w.w.org, to, mayAll()))

	got, err := to.Read(ctx, w.w.org, w.bob, page)
	require.NoError(t, err)
	require.NotNil(t, got.Errand)
	require.NotNil(t, got.Errand.Question)
	after := got.Errand.Question
	assert.Equal(t, before.ID, after.ID)
	assert.Equal(t, "Which one?", after.Asks.Text)
	assert.Len(t, after.Asks.Buttons, 2)
	assert.Equal(t, "the first", after.Asks.Buttons[0].Note)
	assert.Equal(t, before.Conversation, after.Conversation)
	assert.WithinDuration(t, before.At, after.At, 0)
	require.NotNil(t, after.Answer)
	assert.Equal(t, &one, after.Answer.Button)
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		require.NoError(t, w.w.pool.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	assert.Equal(t, 2, count(`SELECT count(*) FROM task_errand_questions WHERE task_id = $1`, page))
	assert.Equal(t, 2, count(`SELECT count(*) FROM task_errand_answers WHERE task_id = $1`, page))
	assert.Equal(t, 1, count(`SELECT count(*) FROM cowork_errand_pages WHERE question_id = $1`, read))
}

// A task held for its page in the trash opens when the page comes back,
// for those who may read it then, and goes when the page is deleted for
// good; one nobody could read opens once somebody may (garam-server
// ADR-0467 decision 17).
func TestTaskMove_AHeldTaskOpensOrGoesWithItsPage(t *testing.T) {
	h := newServiceHTTP(t)
	const nodes = "/v1/orgs/acme/cowork/nodes/"
	bob := h.user("bob")
	ask := map[string]any{"text": "Which?", "buttons": []any{map[string]any{"label": "A", "kind": "primary"}}}
	back := h.oldTask(map[string]any{"title": "Back", "assignee": bob, "ask": ask})
	gone := h.oldTask(map[string]any{"title": "Gone", "assignee": bob, "ask": ask})
	unread := h.oldTask(map[string]any{"title": "Unread"})
	for _, id := range []string{back, gone} {
		status, _, out := h.do("ada", http.MethodDelete, nodes+id, nil)
		require.Less(t, status, http.StatusBadRequest, out)
	}
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	// Nobody reads the third page yet.
	nobody := func(ctx context.Context, org grn.GRN, page string, who []string) (map[string]bool, []string, error) {
		if page == unread {
			return map[string]bool{}, nil, nil
		}
		return mayAll()(ctx, org, page, who)
	}
	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, nobody))
	count := func(sql, id string) (n int) {
		t.Helper()
		require.NoError(t, h.db.QueryRow(context.Background(), sql, id).Scan(&n))
		return n
	}
	const held = `SELECT count(*) FROM task_held WHERE task_id = $1`
	for _, id := range []string{back, gone, unread} {
		require.Equal(t, 1, count(held, id), id)
	}

	// Who may not read at the time of the restore is left out of it.
	h.store.WithHeldTasks(to, mayAll(bob))
	status, _, out := h.do("ada", http.MethodPost, nodes+back+"/restore", nil)
	require.Less(t, status, http.StatusBadRequest, out)
	assert.Zero(t, count(held, back))
	h.seen("ada", orgTasks+"/"+back)
	status, _, out = h.do("bob", http.MethodGet, orgTasks+"/"+back, nil)
	assert.Equal(t, http.StatusNotFound, status, out)

	status, _, out = h.do("ada", http.MethodPost, nodes+gone+"/purge", nil)
	require.Less(t, status, http.StatusBadRequest, out)
	assert.Zero(t, count(`SELECT count(*) FROM tasks WHERE id = $1`, gone))
	assert.Zero(t, count(`SELECT count(*) FROM task_gone WHERE task_id = $1`, gone), "nobody saw it")

	require.NoError(t, h.store.OpenHeld(context.Background(), h.acme))
	assert.Zero(t, count(held, unread), "somebody may read it now")
	h.seen("ada", orgTasks+"/"+unread)
}
