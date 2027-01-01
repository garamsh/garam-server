package integration_test

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
)

type keptTask struct {
	id, move, question, comment string
}

var taskTables = []string{
	"tasks", "task_moves", "task_questions", "task_answers", "task_comments",
	"task_errand_questions", "task_errand_answers",
}

// tasksMigration is the one that adds the tables of the tasks, which the
// passes of the store go over with the others.
const tasksMigration = 254

// keepTask writes a task with one of each thing said of it, sealed as
// the passes read them.
func keepTask(t *testing.T, w registrationWorld) keptTask {
	t.Helper()
	return keepTaskNamed(t, w, w.org.String(), uuid.NewString())
}

// keepTaskNamed is keepTask in the organization org, under an ID of the
// caller's.
func keepTaskNamed(t *testing.T, w registrationWorld, org, id string) keptTask {
	t.Helper()
	return keepTaskOf(t, w, org, keptTask{id, uuid.NewString(), uuid.NewString(), uuid.NewString()})
}

// keepTaskOf is keepTask with every ID the caller's.
func keepTaskOf(t *testing.T, w registrationWorld, org string, k keptTask) keptTask {
	t.Helper()
	ctx := context.Background()
	by := w.owner.String()
	require.NoError(t, keySpace(t, w.pool).Scoped(seal.Tasks).WithPages(ctx, "keep a task", func(tx pgx.Tx, keys seal.PageKeys) error {
		page, err := keys.Write(ctx, seal.Owner{GRN: org}, k.id)
		if err != nil {
			return err
		}
		var version int32
		said := func(column, row string) []byte {
			out, err := page.Seal(seal.Place{Column: column, Row: org + " " + row}, []byte(secret))
			require.NoError(t, err)
			version = int32(binary.BigEndian.Uint32(out[1:5]))
			return out
		}
		head, text := said(task.ColumnHead, k.id), said(task.ColumnText, k.id)
		errand, asked := uuid.NewString(), uuid.NewString()
		for _, s := range []struct {
			statement string
			args      []any
		}{
			{`INSERT INTO tasks (id, org_grn, head, text, key_version) VALUES ($1, $2, $3, $4, $5)`, []any{k.id, org, head, text, version}},
			{`INSERT INTO task_moves (id, org_grn, task_id, by_grn, said, key_version) VALUES ($1, $2, $3, $4, $5, $6)`,
				[]any{k.move, org, k.id, by, said(task.ColumnMove, k.move), version}},
			{`INSERT INTO task_questions (id, org_grn, task_id, by_grn, said, key_version) VALUES ($1, $2, $3, $4, $5, $6)`,
				[]any{k.question, org, k.id, by, said(task.ColumnQuestion, k.question), version}},
			{`INSERT INTO task_answers (question_id, org_grn, task_id, by_grn, said, key_version) VALUES ($1, $2, $3, $4, $5, $6)`,
				[]any{k.question, org, k.id, by, said(task.ColumnAnswer, k.question), version}},
			{`INSERT INTO task_comments (id, org_grn, task_id, by_grn, said, key_version) VALUES ($1, $2, $3, $4, $5, $6)`,
				[]any{k.comment, org, k.id, by, said(task.ColumnComment, k.comment), version}},
			{`INSERT INTO task_errands (owner_grn, id, org_grn, task_id, bot_grn, bot_name) VALUES ($1, $2, $3, $4, $5, '')`,
				[]any{by, errand, org, k.id, registration.NewBotGRN(w.org, "errand").String()}},
			{`INSERT INTO task_errand_questions (id, org_grn, task_id, owner_grn, errand_id, conversation, said, key_version)
				VALUES ($1, $2, $3, $4, $5, 1, $6, $7)`,
				[]any{asked, org, k.id, by, errand, said(task.ColumnErrandQuestion, asked), version}},
			{`INSERT INTO task_errand_answers (question_id, org_grn, task_id, said, key_version) VALUES ($1, $2, $3, $4, $5)`,
				[]any{asked, org, k.id, said(task.ColumnErrandAnswer, asked), version}},
			{`INSERT INTO task_people (org_grn, task_id, who_grn, party) VALUES ($1, $2, $3, true)`, []any{org, k.id, by}},
			{`INSERT INTO task_links (org_grn, task_id, service, target) VALUES ($1, $2, 'cowork', $3)`, []any{org, k.id, org + "-page"}},
			{`INSERT INTO task_moving (org_grn) VALUES ($1) ON CONFLICT DO NOTHING`, []any{org}},
		} {
			if _, err := tx.Exec(ctx, s.statement, s.args...); err != nil {
				return err
			}
		}
		return nil
	}))
	return k
}

// unopened is how many rows of each table of tasks do not open.
func unopened(t *testing.T, store *documentpg.Store) map[string]int64 {
	t.Helper()
	states, err := store.Check(context.Background())
	require.NoError(t, err)
	out := map[string]int64{}
	for _, s := range states {
		for _, table := range taskTables {
			if s.Table == table {
				assert.Zero(t, s.Plain, table)
				out[table] = s.Unopened
			}
		}
	}
	require.Len(t, out, len(taskTables))
	return out
}

func TestTaskSealing_ThePassesTakeEveryRowToANewKeyAndLeaveItSealed(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "tasksealing")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	keepTask(t, w)
	keys, err := store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := store.Rotate(ctx, k)
		require.NoError(t, err)
	}

	require.NoError(t, store.Seal(ctx))

	for _, table := range taskTables {
		assert.Equal(t, 1, underVersion(t, w.pool, table, 2), table)
		assert.Zero(t, unopened(t, store)[table], table)
	}
	require.NoError(t, store.Unseal(ctx))
	for _, table := range taskTables {
		assert.Equal(t, 1, underVersion(t, w.pool, table, 2), "%s has no plaintext form", table)
	}
}

func TestTaskSealing_ARowCopiedToAnotherTaskDoesNotOpen(t *testing.T) {
	w := newRegistrationWorld(t, "taskcopied")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	first, second := keepTask(t, w), keepTask(t, w)
	require.Zero(t, unopened(t, store)["task_moves"])

	execSQL(t, w.pool, `UPDATE task_moves SET task_id = $1 WHERE id = $2`, second.id, first.move)
	execSQL(t, w.pool, `UPDATE tasks SET head = o.head FROM tasks o WHERE o.id = $1 AND tasks.id = $2`, first.id, second.id)

	got := unopened(t, store)
	assert.EqualValues(t, 1, got["task_moves"])
	assert.EqualValues(t, 1, got["tasks"])
	assert.Zero(t, got["task_comments"])
}

// An ID is one organization's name for a task, so two may hold the same.
func TestTaskSealing_AnotherOrganizationsTaskOfTheSameIDIsLeftAlone(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "tasktwins")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	peer := grnOf("org", "tasktwinspeer")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(peer, "tasktwinspeer")))
	id := uuid.NewString()
	keepTaskNamed(t, w, w.org.String(), id)
	keepTaskNamed(t, w, peer.String(), id)
	keys, err := store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		if k.Owner == w.org.String() {
			_, err := store.Rotate(ctx, k)
			require.NoError(t, err)
		}
	}

	// The key the rows stand under is kept while they do, whatever the
	// server that would delete it knows of them.
	_, err = w.pool.Exec(ctx, `DELETE FROM cowork_space_keys WHERE owner_grn = $1 AND version = 1`, w.org.String())
	var refused *pgconn.PgError
	require.ErrorAs(t, err, &refused)
	assert.Regexp(t, `^task.*_space_key_fkey$`, refused.ConstraintName)

	require.NoError(t, store.Seal(ctx))

	for _, table := range taskTables {
		for owner, version := range map[string]int{w.org.String(): 2, peer.String(): 1} {
			assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM `+table+` WHERE org_grn = $1 AND key_version = $2`, owner, version),
				"%s of %s", table, owner)
		}
		assert.Zero(t, unopened(t, store)[table], table)
	}
}

func TestTaskSealing_ARowCopiedToAnotherOrganizationDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "taskabroad")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	peer := grnOf("org", "taskabroadpeer")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(peer, "taskabroadpeer")))
	id := uuid.NewString()
	keepTaskNamed(t, w, w.org.String(), id)
	keepTaskNamed(t, w, peer.String(), id)

	execSQL(t, w.pool, `UPDATE tasks SET head = o.head FROM tasks o WHERE o.org_grn = $1 AND tasks.org_grn = $2`, w.org.String(), peer.String())

	assert.EqualValues(t, 1, unopened(t, store)["tasks"])
}

func TestTaskTables_RefuseWhatNoWriteMayKeep(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "taskrefused")
	k := keepTask(t, w)
	org, by := w.org.String(), w.owner.String()
	change := `INSERT INTO task_changes (org_grn, task_id, version, by_grn, via, errand_id, parts) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err := w.pool.Exec(ctx, change, org, k.id, 1, by, "person", nil, []string{"made"})
	require.NoError(t, err)

	refused := map[string]struct {
		constraint, statement string
		args                  []any
	}{
		"a second row of a version": {"task_changes_pkey", change, []any{org, k.id, 1, by, "person", nil, []string{"title"}}},
		"a part nobody named":       {"task_changes_parts_check", change, []any{org, k.id, 2, by, "person", nil, []string{"words"}}},
		"no part":                   {"task_changes_parts_check", change, []any{org, k.id, 2, by, "person", nil, []string{}}},
		"a writer of garam's own":   {"task_changes_garam_check", change, []any{org, k.id, 2, by, "garam", nil, []string{"move"}}},
		"an errand no errand wrote": {"task_changes_errand_check", change, []any{org, k.id, 2, by, "person", uuid.NewString(), []string{"move"}}},
		"an errand's with none":     {"task_changes_errand_check", change, []any{org, k.id, 2, by, "errand", nil, []string{"move"}}},
		"a second answer":           {"task_answers_pkey", `INSERT INTO task_answers SELECT * FROM task_answers WHERE question_id = $1`, []any{k.question}},
		"plaintext":                 {"tasks_sealed_check", `UPDATE tasks SET head = 'a title' WHERE id = $1`, []any{k.id}},
		"a key that is not there": {"task_comments_space_key_fkey",
			`UPDATE task_comments SET key_version = 9, said = '\x0100000009'::bytea || said WHERE id = $1`, []any{k.comment}},
		"in it for no reason":  {"task_people_why_check", `UPDATE task_people SET party = false WHERE task_id = $1`, []any{k.id}},
		"a locator in the GRN": {"task_links_target_check", `UPDATE task_links SET target = target || '#a' WHERE task_id = $1`, []any{k.id}},
	}
	for name, c := range refused {
		_, err := w.pool.Exec(ctx, c.statement, c.args...)
		var got *pgconn.PgError
		if assert.ErrorAs(t, err, &got, name) {
			assert.Equal(t, c.constraint, got.ConstraintName, name)
		}
	}
	// Two places of one thing are two links.
	execSQL(t, w.pool, `INSERT INTO task_links (org_grn, task_id, service, target, locator)
		SELECT org_grn, task_id, service, target, 'b' FROM task_links WHERE task_id = $1`, k.id)

	execSQL(t, w.pool, deleteOrgSQL(org))
	for _, table := range append([]string{"task_changes", "task_people", "task_links", "task_moving"}, taskTables...) {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), "%s goes with the organization", table)
	}
}

// The IDs of a task's moves, questions and comments are the task's own.
func TestTaskSealing_TwoTasksHoldTheSameIDsAndARotationMovesEach(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "tasksameids")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	first, second := keepTask(t, w), uuid.NewString()
	keepTaskOf(t, w, w.org.String(), keptTask{second, first.move, first.question, first.comment})
	keys, err := store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := store.Rotate(ctx, k)
		require.NoError(t, err)
	}

	require.NoError(t, store.Seal(ctx))

	for _, table := range taskTables {
		assert.Equal(t, 2, underVersion(t, w.pool, table, 2), table)
		assert.Zero(t, unopened(t, store)[table], table)
	}
}

func TestTaskTables_TheIDOfADeletedTaskOrCommentIsNotUsedAgain(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "taskgone")
	org := w.org.String()
	k := keepTask(t, w)
	refusedBy := func(constraint, statement string, args ...any) {
		t.Helper()
		_, err := w.pool.Exec(ctx, statement, args...)
		var got *pgconn.PgError
		if assert.ErrorAs(t, err, &got) {
			assert.Equal(t, constraint, got.ConstraintName)
		}
	}
	// A row as it was, to make it again with.
	execSQL(t, w.pool, `CREATE TABLE task_kept_comment AS SELECT id, org_grn, task_id, by_grn, said, key_version FROM task_comments`)
	execSQL(t, w.pool, `CREATE TABLE task_kept AS SELECT id, org_grn, head, text, key_version FROM tasks`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS task_kept, task_kept_comment`) })
	again := `INSERT INTO task_comments (id, org_grn, task_id, by_grn, said, key_version) SELECT * FROM task_kept_comment`

	execSQL(t, w.pool, `DELETE FROM task_comments WHERE id = $1`, k.comment)
	refusedBy("task_gone_comments_pkey", again)

	execSQL(t, w.pool, `DELETE FROM tasks WHERE id = $1`, k.id)
	refusedBy("task_gone_pkey", `INSERT INTO tasks (id, org_grn, head, text, key_version) SELECT * FROM task_kept`)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM task_gone`))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM task_gone_comments`), "they go with their task")

	execSQL(t, w.pool, deleteOrgSQL(org))
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM task_gone`), "it goes with the organization")
}

func TestTaskTables_GoingBackIsRefusedWhileATaskIsKept(t *testing.T) {
	w := newRegistrationWorld(t, "taskback")
	keepTask(t, w)
	down, err := os.ReadFile(filepath.Join(migrationsDir(t), "000254_tasks.down.sql"))
	require.NoError(t, err)
	tx, err := w.pool.Begin(context.Background())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()

	_, err = tx.Exec(context.Background(), string(down))

	assert.ErrorContains(t, err, "1 tasks are kept here")
}
