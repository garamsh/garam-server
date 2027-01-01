//go:build policyservice

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

const taskScopes = "iam:task.read iam:task.write"

// taskRun is a run of a task's errand of Bob's on his PC, with the token
// his desktop exchanged for it.
type taskRun struct {
	deskRun
	task, other string
	key         string
	device      *dpoptest.Key
	// signing is the key the run was taken with.
	signing *dpoptest.Key
}

// exchanges asks for a token of the run as the desktop that took it,
// bound to key.
func (r taskRun) exchanges(scope string, key *dpoptest.Key) (int, map[string]any) {
	r.t.Helper()
	return r.exchangeFor(scope, "bob", r.device, key, r.bot, r.errand)
}

// newTaskRun has Bob give his bot a task Ada made him, beside another of
// his, take the run and exchange for its token.
func newTaskRun(t *testing.T) taskRun {
	t.Helper()
	return newTaskRunSaying(t, nil)
}

// newTaskRunSaying is newTaskRun whose take says also said.
func newTaskRunSaying(t *testing.T, said map[string]any) taskRun {
	t.Helper()
	w := newAccessWorld(t)
	w.db = w.pool
	w.moveTasks(true)
	return newTaskRunOf(t, w, w.task("ada", "Count the parcels", "bob"), said)
}

// newTaskRunOf is newTaskRunSaying of made, a task of w's that ada made
// and gave to bob.
func newTaskRunOf(t *testing.T, w *accessWorld, made map[string]any, said map[string]any) taskRun {
	t.Helper()
	execSQL(t, w.pool, `DELETE FROM task_errands`)
	bot, _, err := botrecord.DeclarePersonal(context.Background(), botrecordpg.New(w.pool), w.user("bob"),
		botrecord.Declaration{Name: "Scout", PC: errandDesk,
			Look: botlook.Look{Color: "mint", Head: "beret"}})
	require.NoError(t, err)
	r := taskRun{deskRun: deskRun{accessWorld: w, errand: uuid.NewString(), bot: bot.GRN.String()}}
	r.task, r.other = made["id"].(string), w.task("ada", "Count the boxes", "bob")["id"].(string)
	status, out := w.as("bob", http.MethodPut, orgTasks+"/"+r.task+"/errand",
		map[string]any{"id": r.errand, "bot": r.bot, "over": made["last"].(map[string]any)["id"]})
	require.Equal(t, http.StatusOK, status, out)
	device, key := w.signsIn("bob"), dpoptest.NewKey(t)
	r.key, r.device, r.signing = key.Thumbprint(t), device, key
	take := map[string]any{"pc": errandDesk, "key": r.key}
	maps.Copy(take, said)
	status, out = w.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take", take)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.exchanges(taskScopes, dpoptest.NewKey(t))
	require.Equal(t, http.StatusBadRequest, status, "a key that did not take the run: %v", out)
	status, out = r.exchanges(taskScopes, key)
	require.Equal(t, http.StatusOK, status, out)
	r.held = heldToken{token: out["access_token"].(string), key: key}
	return r
}

func (r taskRun) of(id string) string { return orgTasks + "/" + id }

func (r taskRun) last() string {
	r.t.Helper()
	status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	return out["last"].(map[string]any)["id"].(string)
}

// writesMarked has the run comment on its task and answers whether the
// comment bears the mark of outside words, or is not known to be without
// it.
func (r taskRun) writesMarked() bool {
	r.t.Helper()
	id := uuid.NewString()
	status, out := r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{"id": id, "body": "counted"})
	require.Equal(r.t, http.StatusCreated, status, out)
	var marked bool
	require.NoError(r.t, r.pool.QueryRow(context.Background(),
		`SELECT outside IS NOT FALSE FROM task_comments WHERE id = $1`, id).Scan(&marked))
	return marked
}

func (r taskRun) keeps(body any) int {
	r.t.Helper()
	status, _ := r.asRun(http.MethodPost, "/v1/me/errands/"+r.errand+"/keep", body)
	return status
}

// TestTaskErrandToken_ARunWritesWithoutTheMarkWhereItsPCAndGaramSaySo
// holds what a run says of outside words (ADR-0481).
func TestTaskErrandToken_ARunWritesWithoutTheMarkWhereItsPCAndGaramSaySo(t *testing.T) {
	none := map[string]any{"outside": false}
	t.Run("a take that says nothing is marked", func(t *testing.T) {
		r := newTaskRun(t)
		assert.True(t, r.writesMarked())
	})
	t.Run("a take that says there are", func(t *testing.T) {
		r := newTaskRunSaying(t, map[string]any{"outside": true})
		assert.True(t, r.writesMarked())
	})
	t.Run("raised in the run and never lowered", func(t *testing.T) {
		r := newTaskRunSaying(t, none)
		assert.False(t, r.writesMarked())
		assert.Equal(t, http.StatusNoContent, r.keeps(nil))
		assert.Equal(t, http.StatusNoContent, r.keeps(map[string]any{}))
		assert.False(t, r.writesMarked(), "a word that says nothing of it")
		assert.Equal(t, http.StatusBadRequest, r.keeps(none))
		assert.Equal(t, http.StatusNoContent, r.keeps(map[string]any{"outside": true}))
		assert.Equal(t, http.StatusNoContent, r.keeps(map[string]any{"outside": true}))
		assert.Equal(t, http.StatusNoContent, r.keeps(nil))
		assert.True(t, r.writesMarked())
		status, out := r.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take",
			map[string]any{"pc": errandDesk, "key": r.key, "outside": false})
		require.Equal(t, http.StatusOK, status, out)
		assert.True(t, r.writesMarked(), "the same run taken again")
	})
	t.Run("the same run taken again saying nothing", func(t *testing.T) {
		r := newTaskRunSaying(t, none)
		status, out := r.as("bob", http.MethodPost, "/v1/me/errands/"+r.errand+"/take",
			map[string]any{"pc": errandDesk, "key": r.key})
		require.Equal(t, http.StatusOK, status, out)
		assert.True(t, r.writesMarked())
	})
	// A server of before begins a run and leaves the column as it was.
	t.Run("a run the column was not written for", func(t *testing.T) {
		r := newTaskRunSaying(t, none)
		execSQL(t, r.pool, `UPDATE task_errands SET clean_run = runs - 1`)
		assert.True(t, r.writesMarked())
	})
	for name, mark := range map[string]string{
		"a marked task":          `UPDATE tasks SET outside = true WHERE id = $1`,
		"a task not known of":    `UPDATE tasks SET outside = NULL WHERE id = $1`,
		"a marked comment on it": `UPDATE task_comments SET outside = true WHERE task_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newTaskRunSaying(t, none)
			status, out := r.as("ada", http.MethodPost, r.of(r.task)+"/comments",
				map[string]any{"id": uuid.NewString(), "body": "from elsewhere"})
			require.Equal(t, http.StatusCreated, status, out)
			execSQL(t, r.pool, mark, r.task)
			// The write is the run's first request since.
			assert.True(t, r.writesMarked())
			// What was read stays read, the comment gone.
			execSQL(t, r.pool, `DELETE FROM task_comments WHERE task_id = $1`, r.task)
			assert.True(t, r.writesMarked())
		})
	}
}

// TestTaskErrandToken_ARunReachesItsTaskAloneAndWritesAsItsBot holds
// garam-server ADR-0467 decisions 8 and 16 from the desktop's exchange.
func TestTaskErrandToken_ARunReachesItsTaskAloneAndWritesAsItsBot(t *testing.T) {
	r := newTaskRun(t)
	status, out := r.asRun(http.MethodPost, "/v1/me/errands/"+r.errand+"/keep", nil)
	require.Equal(t, http.StatusNoContent, status, out)

	status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, false, out["writes"])
	assert.Equal(t, false, out["deletes"])
	assert.Subset(t, []any{"progress", "wait", "return", "finish"}, out["moves"])
	assert.NotEmpty(t, out["moves"])
	for _, path := range []string{"/moves", "/questions", "/comments"} {
		status, out = r.asRun(http.MethodGet, r.of(r.task)+path, nil)
		assert.Equal(t, http.StatusOK, status, "%s: %v", path, out)
		status, out = r.asRun(http.MethodGet, r.of(r.other)+path, nil)
		assert.Equal(t, http.StatusForbidden, status, "another task's %s: %v", path, out)
	}
	status, out = r.asRun(http.MethodGet, r.of(r.other), nil)
	assert.Equal(t, http.StatusForbidden, status, "another task of its owner's: %v", out)
	status, out = r.asRun(http.MethodGet, r.of(uuid.NewString()), nil)
	assert.Equal(t, http.StatusForbidden, status, "a task there is none of is refused the same: %v", out)

	for name, c := range map[string][2]string{
		"the list":         {http.MethodGet, orgTasks},
		"a new task":       {http.MethodPost, orgTasks},
		"a change":         {http.MethodPatch, r.of(r.task)},
		"a delete":         {http.MethodDelete, r.of(r.task)},
		"the readers":      {http.MethodPut, r.of(r.task) + "/readers"},
		"another errand":   {http.MethodPut, r.of(r.task) + "/errand"},
		"taking it back":   {http.MethodDelete, r.of(r.task) + "/errand"},
		"the pages":        {http.MethodGet, pages},
		"the organization": {http.MethodGet, "/v1/orgs/acme"},
	} {
		status, out = r.asRun(c[0], c[1], nil)
		// A route that takes no delegated token at all finds no session.
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, status, "%s: %v", name, out)
	}

	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{"id": uuid.NewString(), "body": "counted"})
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, r.bot, out["by"].(map[string]any)["id"])
	assert.Equal(t, r.user("bob").String(), out["for"].(map[string]any)["id"])

	// A reader is in the task and no party of it: a run sends them nothing.
	status, out = r.as("ada", http.MethodGet, r.of(r.task), nil)
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.as("ada", http.MethodPut, r.of(r.task)+"/readers",
		map[string]any{"readers": []string{r.user("dee").String()}, "version": out["version"]})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/comments", map[string]any{
		"id": uuid.NewString(), "body": "ask [@Dee](person:" + r.user("dee").String() + ")",
	})
	assert.Equal(t, http.StatusForbidden, status, "a mention of no party: %v", out)

	over := r.last()
	for name, step := range map[string]map[string]any{
		"give it on":   {"move": "assign", "to": r.user("dee").String(), "over": over},
		"ask":          {"move": "ask", "ask": map[string]any{"text": "?"}, "over": over},
		"return it to": {"move": "return", "to": r.user("dee").String(), "over": over},
	} {
		status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", step)
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", name, out)
	}
	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "progress", "note": "half", "over": over})
	require.Equal(t, http.StatusOK, status, out)
	status, out = r.as("ada", http.MethodGet, r.of(r.task)+"/moves", nil)
	require.Equal(t, http.StatusOK, status, out)
	last := out["moves"].([]any)[0].(map[string]any)
	assert.Equal(t, r.bot, last["by"].(map[string]any)["id"])
	assert.Equal(t, r.user("bob").String(), last["for"].(map[string]any)["id"])
	var via, by, errand string
	require.NoError(t, r.pool.QueryRow(context.Background(), `SELECT via, by_grn, errand_id::text FROM task_changes
		WHERE task_id = $1 ORDER BY version DESC LIMIT 1`, r.task).Scan(&via, &by, &errand))
	assert.Equal(t, []string{"errand", r.bot, r.errand}, []string{via, by, errand})

	// Whoever reads what the run did is told the bot's name and look, and
	// whom it did it for.
	named := func(where string, row map[string]any) {
		t.Helper()
		by, of := row["by"].(map[string]any), row["for"].(map[string]any)
		assert.Equal(t, "Scout", by["name"], where)
		assert.Equal(t, "mint", by["look"].(map[string]any)["color"], where)
		assert.Equal(t, "bob", of["name"], where)
	}
	named("a move", last)
	status, out = r.as("ada", http.MethodGet, r.of(r.task)+"/comments", nil)
	require.Equal(t, http.StatusOK, status, out)
	named("a comment", out["comments"].([]any)[0].(map[string]any))
	status, out = r.as("ada", http.MethodGet, r.of(r.task), nil)
	require.Equal(t, http.StatusOK, status, out)
	named("the last move", out["last"].(map[string]any))
	assert.Equal(t, "mint", out["errand"].(map[string]any)["bot"].(map[string]any)["look"].(map[string]any)["color"])
	status, out = r.as("ada", http.MethodGet, myInbox, nil)
	require.Equal(t, http.StatusOK, status, out)
	var told int
	for _, row := range out["rows"].([]any) {
		from, ok := row.(map[string]any)["from"].(map[string]any)
		if ok && from["id"] == r.bot {
			assert.Equal(t, "Scout", from["name"], "the inbox")
			told++
		}
	}
	assert.Positive(t, told, "control: the inbox names the bot: %v", out["rows"])

	status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "finish", "over": r.last()})
	require.Equal(t, http.StatusOK, status, "finishing ends the errand itself: %v", out)
	status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_over", reason(out))
}

func TestTaskErrandToken_ARunIsRefusedOnceItsErrandOrItsRightIsGone(t *testing.T) {
	t.Run("taken back", func(t *testing.T) {
		r := newTaskRun(t)
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		require.Equal(t, http.StatusNoContent, status, out)
		status, out = r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
	})
	t.Run("not heard from in time", func(t *testing.T) {
		r := newTaskRun(t)
		execSQL(t, r.pool, `UPDATE task_errands SET heard_at = now() - interval '11 minutes' WHERE id = $1`, r.errand)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
		var state string
		require.NoError(t, r.pool.QueryRow(context.Background(),
			`SELECT state FROM task_errands WHERE id = $1`, r.errand).Scan(&state))
		assert.Equal(t, "stopped", state, "the refusal keeps it")
	})
	t.Run("the organization turned errands off", func(t *testing.T) {
		r := newTaskRun(t)
		execSQL(t, r.pool, `UPDATE orgs SET errands = false`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, "cowork.errand_off", out["reason"])
	})
	t.Run("a token that only reads", func(t *testing.T) {
		r := newTaskRun(t)
		over := r.last()
		var key = dpoptest.NewKey(t)
		execSQL(t, r.pool, `UPDATE task_errands SET run_key = $2 WHERE id = $1`, r.errand, key.Thumbprint(t))
		status, out := r.exchanges("iam:task.read", key)
		require.Equal(t, http.StatusOK, status, out)
		r.held = heldToken{token: out["access_token"].(string), key: key}
		status, out = r.asRun(http.MethodPost, r.of(r.task)+"/moves", map[string]any{"move": "progress", "over": over})
		assert.Equal(t, http.StatusForbidden, status, out)
	})
	t.Run("a policy forbids errands", func(t *testing.T) {
		r := newTaskRun(t)
		r.guards("no-errands", `forbid (principal, action == Iam::Action::"task.errand", resource);`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, "cowork.errand_forbidden", reason(out))
	})
	t.Run("a policy forbids the owner the tasks", func(t *testing.T) {
		r := newTaskRun(t)
		r.guards("no-reading", `forbid (principal, action == Iam::Action::"task.read", resource);`)
		status, out := r.asRun(http.MethodGet, r.of(r.task), nil)
		assert.Equal(t, http.StatusConflict, status, out)
		var why string
		require.NoError(t, r.pool.QueryRow(context.Background(),
			`SELECT over_why FROM task_errands WHERE id = $1`, r.errand).Scan(&why))
		assert.Equal(t, "unreadable", why)
	})
	t.Run("the run went on between the request and its write", func(t *testing.T) {
		r := newTaskRun(t)
		ctx := context.Background()
		var session string
		require.NoError(t, r.pool.QueryRow(ctx, `SELECT session_id::text FROM task_errands WHERE id = $1`, r.errand).Scan(&session))
		word := task.ErrandWord{Owner: r.user("bob").String(), Bot: r.bot, ID: r.errand, Run: 1, Session: session, Key: r.key}
		by := task.Actor{ID: word.Owner, Under: &word}
		step := task.Step{Move: rules.MoveProgress, Note: "late", Over: r.last()}
		another := by
		another.Under = &task.ErrandWord{Owner: word.Owner, Bot: r.bot, ID: r.errand, Run: 2, Session: session, Key: r.key}
		_, err := r.tasks.Move(ctx, r.acme, another, r.task, step)
		assert.ErrorIs(t, err, task.ErrErrandState, "another run")
		_, err = r.tasks.Comment(ctx, r.acme, by, r.other, uuid.NewString(), "elsewhere")
		assert.ErrorIs(t, err, task.ErrErrandState, "another task")
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		require.Equal(t, http.StatusNoContent, status, out)
		step.Over = r.lastAs("bob", r.task)
		_, err = r.tasks.Move(ctx, r.acme, by, r.task, step)
		assert.ErrorIs(t, err, task.ErrErrandOver)
		_, err = r.tasks.Comment(ctx, r.acme, by, r.task, uuid.NewString(), "late")
		assert.ErrorIs(t, err, task.ErrErrandOver)
	})
}

// TestTaskErrandToken_AnErrandItsOwnerReadsNoMoreIsEnded holds that an
// owner who lost the tasks keeps no errand they can neither take back
// nor have done.
func TestTaskErrandToken_AnErrandItsOwnerReadsNoMoreIsEnded(t *testing.T) {
	const blind = `forbid (principal, action == Iam::Action::"task.read", resource == Iam::Org::"grn:root/iam/org/acme");`
	over := func(r taskRun, org string) int {
		return countRows(r.t, r.pool, `SELECT count(*) FROM task_errands
			WHERE org_grn = $1 AND state = 'over' AND over_why = 'unreadable'`, org)
	}
	t.Run("as it is taken back", func(t *testing.T) {
		r := newTaskRun(t)
		r.guards("no-reading", blind)
		status, out := r.as("bob", http.MethodDelete, r.of(r.task)+"/errand", nil)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, 1, over(r, r.acme.String()))
	})
	t.Run("as another is given", func(t *testing.T) {
		r := newTaskRun(t)
		ctx := context.Background()
		// An organization where the policy service was told nothing of
		// bob, so it lets them read nothing there. The service keeps what
		// other tests told it, so the name is this test's alone.
		r.stopDelivery()
		name := "unread-" + uuid.NewString()[:8]
		other := orgRootGRN(name)
		orgs := orgpg.New(r.pool).WithKeys(keySpace(t, r.pool))
		require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(other, name)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(other, r.user("bob"), org.RoleMember)))
		execSQL(t, r.pool, `INSERT INTO task_errands (owner_grn, id, org_grn, task_id, bot_grn, bot_name)
			SELECT $1, gen_random_uuid(), $2, gen_random_uuid(), $3, 'Scout' FROM generate_series(1, 49)`,
			r.user("bob").String(), r.acme.String(), r.bot)
		give := func() (int, map[string]any) {
			return r.as("bob", http.MethodPut, r.of(r.other)+"/errand",
				map[string]any{"id": uuid.NewString(), "bot": r.bot, "over": r.lastAs("bob", r.other)})
		}
		status, out := give()
		require.Equal(t, http.StatusConflict, status, "control: 50 that their owner reads: %v", out)
		require.Zero(t, over(r, r.acme.String()))

		execSQL(t, r.pool, `UPDATE task_errands SET org_grn = $1 WHERE task_id <> $2`, other.String(), r.task)
		status, out = give()
		assert.Equal(t, http.StatusOK, status, out)
		assert.Equal(t, []int{49, 0}, []int{over(r, other.String()), over(r, r.acme.String())})
	})
}

// lastAs is the last move of the task as who reads it.
func (r taskRun) lastAs(who, id string) string {
	r.t.Helper()
	status, out := r.as(who, http.MethodGet, r.of(id), nil)
	require.Equal(r.t, http.StatusOK, status, out)
	return out["last"].(map[string]any)["id"].(string)
}

// TestTaskErrandToken_ARunOfAPageIsOverOnceTheTasksAreMoved holds that
// the rows of before the move let no run on.
func TestTaskErrandToken_ARunOfAPageIsOverOnceTheTasksAreMoved(t *testing.T) {
	w := newAccessWorld(t)
	w.defaultRole("edit")
	page := w.page("Ship", "page")["id"].(string)
	status, out := w.assign("ada", page, w.user("bob").String())
	require.Equal(t, http.StatusOK, status, out)
	r := w.begins(page)
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	require.Equal(t, http.StatusOK, status, "control: %v", out)
	w.db = w.pool
	w.moveTasks(true)
	status, out = r.asRun(http.MethodGet, pages+"/"+page, nil)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "cowork.errand_over", reason(out))
}
