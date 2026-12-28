package integration_test

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
)

type keptTask struct {
	id, move, question, comment string
}

var taskTables = []string{"tasks", "task_moves", "task_questions", "task_answers", "task_comments"}

// tasksMigration is the one that adds the tables of the tasks, which the
// passes of the store go over with the others.
const tasksMigration = 254

// keepTask writes a task with one of each thing said of it, sealed as
// the passes read them.
func keepTask(t *testing.T, w registrationWorld) keptTask {
	t.Helper()
	ctx := context.Background()
	org, by := w.org.String(), w.owner.String()
	k := keptTask{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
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

func TestTaskTables_RefuseWhatNoWriteMayKeep(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "taskrefused")
	k := keepTask(t, w)
	org, by := w.org.String(), w.owner.String()
	change := `INSERT INTO task_changes (org_grn, task_id, version, by_grn, via, errand_id, parts) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	_, err := w.pool.Exec(ctx, change, org, k.id, 1, by, "person", nil, []string{"made"})
	require.NoError(t, err)

	refused := map[string][]any{
		"a second row of a version": {change, org, k.id, 1, by, "person", nil, []string{"title"}},
		"a part nobody named":       {change, org, k.id, 2, by, "person", nil, []string{"words"}},
		"no part":                   {change, org, k.id, 2, by, "person", nil, []string{}},
		"a writer of garam's own":   {change, org, k.id, 2, by, "garam", nil, []string{"move"}},
		"an errand no errand wrote": {change, org, k.id, 2, by, "person", uuid.NewString(), []string{"move"}},
		"a second answer":           {`INSERT INTO task_answers SELECT * FROM task_answers WHERE question_id = $1`, k.question},
		"plaintext":                 {`UPDATE tasks SET head = 'a title' WHERE id = $1`, k.id},
		"a key that is not there":   {`UPDATE task_comments SET key_version = 9, said = '\x0100000009'::bytea || said WHERE id = $1`, k.comment},
	}
	for name, statement := range refused {
		_, err := w.pool.Exec(ctx, statement[0].(string), statement[1:]...)
		assert.Error(t, err, name)
	}

	execSQL(t, w.pool, deleteOrgSQL(org))
	for _, table := range append([]string{"task_changes"}, taskTables...) {
		assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM `+table), "%s goes with the organization", table)
	}
}
