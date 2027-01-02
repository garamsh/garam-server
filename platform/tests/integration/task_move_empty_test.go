package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/seal"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func noTaskRules(context.Context, grn.GRN) ([]string, error) { return nil, nil }

// moveIfNothing is the turn of a server not set to move what there is,
// and reports whether acme waits.
func (h *coworkHTTP) moveIfNothing() (bool, error) {
	to := taskpg.New(keySpace(h.t, h.db).Scoped(seal.Tasks))
	return h.store.MoveTasksIfNothing(context.Background(), h.acme, to,
		seatpg.New(h.db, h.store).TaskMovesLeft, mayAll(), noTaskRules)
}

// oldRows is every row the move reads or writes, as it stands.
func (h *coworkHTTP) oldRows() (out string) {
	h.t.Helper()
	require.NoError(h.t, h.db.QueryRow(context.Background(), `SELECT concat_ws(' ',
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_tasks t),
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_task_people t),
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_task_moves t),
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_tasks_unread t),
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_notices t),
		(SELECT string_agg(t::text, ',' ORDER BY t::text) FROM cowork_errands t),
		(SELECT count(*) FROM task_moving), (SELECT count(*) FROM tasks))`).Scan(&out))
	return out
}

// The organizations to move are those not moved yet and not being
// erased.
func TestTaskMoveEmpty_TheOrganizationsToMove(t *testing.T) {
	h := newServiceHTTP(t)
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	unmoved := func() []grn.GRN {
		orgs, err := to.Unmoved(context.Background())
		require.NoError(t, err)
		return orgs
	}
	assert.Contains(t, unmoved(), h.acme)

	execSQL(t, h.db, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at, erasing_at, erasing_by)
		VALUES ($1, 'x', '{}', now() + interval '1 hour', now(), $2)`, h.acme.String(), h.user("ada"))
	assert.NotContains(t, unmoved(), h.acme)
	execSQL(t, h.db, `DELETE FROM org_deletions`)

	waits, err := h.moveIfNothing()
	require.NoError(t, err)
	require.False(t, waits)
	assert.NotContains(t, unmoved(), h.acme)
}

// `serve api` opens an organization that was there before and holds
// nothing of before, and not one being erased.
func TestTaskMoveEmpty_ServeAPIOpensAnOrganizationThatWasThere(t *testing.T) {
	p := pool(t)
	// The one being erased sorts first, so a turn that took it in would
	// have marked it by the time the other opens.
	erased, there := orgRootGRN("aaa-erased-"+uuid.NewString()), orgRootGRN("zzz-there-"+uuid.NewString())
	orgRow(t, p, erased, erased.Identifier)
	orgRow(t, p, there, there.Identifier)
	both := []string{erased.String(), there.String()}
	// No later server of this database takes it for one to erase.
	t.Cleanup(func() { execSQL(t, p, `DELETE FROM org_deletions WHERE org_grn = ANY($1)`, both) })
	// Passed, so the turn asks no policy service for their rules, of
	// which none is here.
	execSQL(t, p, `INSERT INTO task_move_forbidden (org_grn, passed_at) SELECT unnest($1::text[]), now()`, both)
	execSQL(t, p, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at, erasing_at, erasing_by)
		VALUES ($1, 'x', '{}', now() + interval '1 hour', now(), 'grn:root/iam/user/nobody')`, erased.String())
	marked := func(org grn.GRN) (n int) {
		require.NoError(t, p.QueryRow(context.Background(),
			`SELECT count(*) FROM task_moving WHERE org_grn = $1 AND moved_at IS NOT NULL`, org.String()).Scan(&n))
		return n
	}

	serving(t, "api", newServeKeys(t))

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.Equal(c, 1, marked(there))
	}, 30*time.Second, 100*time.Millisecond)
	assert.Zero(t, marked(erased))
}

// An organization with nothing of before moves by itself, and from then
// on a write of the old way is refused, one let through before the mark
// too (garam-server ADR-0494).
func TestTaskMoveEmpty_AnOrganizationWithNoTaskMoves(t *testing.T) {
	h := newServiceHTTP(t)
	h.page("Menu", "page")
	waits, err := h.moveIfNothing()
	require.NoError(t, err)
	require.False(t, waits)

	status, _, out := h.do("ada", http.MethodPost, orgTasks, map[string]any{"id": uuid.NewString(), "title": "New"})
	assert.Equal(t, http.StatusCreated, status, out)
	status, _, out = h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/tasks", map[string]any{"title": "Old"})
	assert.Equal(t, http.StatusGone, status, out)
	_, err = h.store.MakeTask(context.Background(), h.acme, h.user("ada"), document.TaskDraft{
		Page: document.NodeDraft{Title: "Late", Kind: document.NodePage},
	})
	assert.ErrorIs(t, err, document.ErrTasksLeft, "a request past the gate makes no task that is nowhere")
}

// One that holds any row of before waits on the old way, no row changed.
func TestTaskMoveEmpty_AnOrganizationWithAnythingOfBeforeWaits(t *testing.T) {
	const old = "/v1/orgs/acme/cowork/tasks"
	for name, holds := range map[string]func(h *coworkHTTP){
		"a task": func(h *coworkHTTP) { h.oldTask(map[string]any{"title": "Mine", "assignee": h.user("bob")}) },
		"a task in the trash": func(h *coworkHTTP) {
			id := h.oldTask(map[string]any{"title": "Binned"})
			status, _, out := h.do("ada", http.MethodDelete, "/v1/orgs/acme/cowork/nodes/"+id, nil)
			require.Less(h.t, status, http.StatusBadRequest, out)
		},
		"a task not indexed yet": func(h *coworkHTTP) {
			id := h.oldTask(map[string]any{"title": "Early"})
			for _, table := range []string{"cowork_task_moves", "cowork_task_people", "cowork_tasks", "cowork_notices"} {
				execSQL(h.t, h.db, `DELETE FROM `+table+` WHERE node_id = $1`, id)
			}
			execSQL(h.t, h.db, `INSERT INTO cowork_tasks_unread (node_id) VALUES ($1) ON CONFLICT DO NOTHING`, id)
		},
		"a seat's tasks still to move": func(h *coworkHTTP) {
			execSQL(h.t, h.db, `INSERT INTO bot_seat_task_moves (seat_grn, org_grn, by_grn) VALUES ($1, $2, $3)`,
				"grn:acme/iam/seat/desk", h.acme.String(), h.user("ada"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newServiceHTTP(t)
			holds(h)
			// The index takes in what it has not looked at, as it always did.
			if name == "a task not indexed yet" {
				waits, err := h.moveIfNothing()
				require.NoError(t, err)
				require.True(t, waits)
			}
			before := h.oldRows()
			waits, err := h.moveIfNothing()
			require.NoError(t, err)
			require.True(t, waits)
			assert.Equal(t, before, h.oldRows())

			status, _, out := h.do("ada", http.MethodPost, old, map[string]any{"title": "Still"})
			require.Equal(t, http.StatusCreated, status, out)
			h.seen("ada", "/v1/orgs/acme/cowork/pages/"+out["page"].(string)+"/task")
		})
	}
}

// The mark waits for a write that has not committed, one of a server of
// a version before too, which takes no lock of its own.
func TestTaskMoveEmpty_AWriteUnderWayIsCounted(t *testing.T) {
	h := newServiceHTTP(t)
	page := h.page("Menu", "page")["id"].(string)
	tx, err := h.db.Begin(context.Background())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(context.Background(), `INSERT INTO cowork_tasks (node_id, moved_at) VALUES ($1, now())`, page)
	require.NoError(t, err)

	type turn struct {
		waits bool
		err   error
	}
	done := make(chan turn, 1)
	go func() {
		waits, err := h.moveIfNothing()
		done <- turn{waits, err}
	}()
	select {
	case got := <-done:
		t.Fatalf("the mark did not wait for the write: %+v", got)
	case <-time.After(time.Second):
	}
	require.NoError(t, tx.Commit(context.Background()))
	got := <-done
	require.NoError(t, got.err)
	assert.True(t, got.waits)
	var marked int
	require.NoError(t, h.db.QueryRow(context.Background(), `SELECT count(*) FROM task_moving`).Scan(&marked))
	assert.Zero(t, marked)
}

// A move that began is taken to its end, whatever the server is set to.
func TestTaskMoveEmpty_AMoveThatBeganEnds(t *testing.T) {
	h := newServiceHTTP(t)
	id := h.oldTask(map[string]any{"title": "Half"})
	h.moveTasks(false)
	waits, err := h.moveIfNothing()
	require.NoError(t, err)
	assert.False(t, waits)
	status, _, out := h.do("ada", http.MethodGet, orgTasks+"/"+id, nil)
	assert.Equal(t, http.StatusOK, status, out)
}

// To mark read what has moved changes no old row and fails nothing,
// however it is named (garam-server ADR-0467 decision 19).
func TestTaskMoveEmpty_MovedNoticesAreLeftAsTheyAre(t *testing.T) {
	h := newServiceHTTP(t)
	bob := h.user("bob")
	h.oldTask(map[string]any{"title": "Yours", "assignee": bob})
	var notice string
	require.NoError(t, h.db.QueryRow(context.Background(),
		`SELECT id::text FROM cowork_notices WHERE user_grn = $1`, bob).Scan(&notice))
	to := taskpg.New(keySpace(t, h.db).Scoped(seal.Tasks))
	require.NoError(t, h.store.MoveTasks(context.Background(), h.acme, to, mayAll()))
	before := h.oldRows()

	who, err := grn.Parse(bob)
	require.NoError(t, err)
	require.NoError(t, h.store.ReadNotices(context.Background(), who, document.NoticesRead{IDs: []string{notice}}))
	require.NoError(t, h.store.ReadNotices(context.Background(), who, document.NoticesRead{UpTo: notice}))
	assert.Equal(t, before, h.oldRows())
}
