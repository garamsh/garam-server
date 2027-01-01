package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accountpg "github.com/garamsh/garam-server/platform/internal/account/postgres"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
)

// errandRows are the rows of an errand over a page, as Cowork keeps
// them, and of one over a task, of the same owner.
type errandRows struct {
	errandWorld
	page, errand, asked   string
	task, work, taskAsked string
}

const (
	putRead = `INSERT INTO cowork_errand_reads (node_id, org_grn, bot_grn, conversation, page_id)
		VALUES ($1, $2, 'grn:root/iam/bot/scout', 1, gen_random_uuid())`
	putLet = `INSERT INTO cowork_errand_pages (owner_grn, errand_id, question_id, org_grn, page_id, conversation, opens, readers)
		VALUES ($1, $2, $3, $4, gen_random_uuid(), 1, true, '{}')`
	// A server of the release before names no organization.
	putReadBefore = `INSERT INTO cowork_errand_reads (node_id, bot_grn, conversation, page_id)
		VALUES ($1, 'grn:root/iam/bot/scout', 1, gen_random_uuid())`
	putLetBefore = `INSERT INTO cowork_errand_pages (owner_grn, errand_id, question_id, page_id, conversation, opens, readers)
		VALUES ($1, $2, $3, gen_random_uuid(), 1, true, '{}')`
)

func newErrandRows(t *testing.T, name string) errandRows {
	t.Helper()
	w := errandRows{errandWorld: newErrandWorld(t, name), asked: uuid.NewString()}
	page, e := w.picked()
	w.page, w.errand = page, e.ID
	execSQL(t, w.w.pool, `INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said)
		VALUES ($1, $2, $3, $4, 1, '{}')`, w.asked, page, w.bob, e.ID)
	w.task, w.work, w.taskAsked = w.taskErrand(t, uuid.NewString())
	for _, id := range []string{w.page, w.task} {
		execSQL(t, w.w.pool, putRead, id, w.w.org.String())
	}
	execSQL(t, w.w.pool, putLet, w.bob, w.errand, w.asked, w.w.org.String())
	execSQL(t, w.w.pool, putLet, w.bob, w.work, w.taskAsked, w.w.org.String())
	return w
}

// taskErrand is a task under id with an errand of Bob's over it, which
// asked one thing and was answered.
func (w errandRows) taskErrand(t *testing.T, id string) (task, errand, asked string) {
	t.Helper()
	bobs := w.w
	bobs.owner = bobs.sender
	keepTaskNamed(t, bobs, bobs.org.String(), id)
	require.NoError(t, w.w.pool.QueryRow(context.Background(),
		`SELECT errand_id::text, id::text FROM task_errand_questions WHERE task_id = $1`, id).Scan(&errand, &asked))
	return id, errand, asked
}

func (w errandRows) reads(t *testing.T, id string) int {
	t.Helper()
	return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_errand_reads WHERE node_id = $1`, id)
}

func (w errandRows) lets(t *testing.T, question string) int {
	t.Helper()
	return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_errand_pages WHERE question_id = $1`, question)
}

func (w errandRows) purge(t *testing.T, page string) {
	t.Helper()
	ctx := context.Background()
	_, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil)
	require.NoError(t, err)
	require.NoError(t, w.store.PurgeNode(ctx, w.w.org, w.ada, page, true, nil))
}

func (w errandRows) drop(t *testing.T, task string) {
	t.Helper()
	execSQL(t, w.w.pool, `DELETE FROM tasks WHERE org_grn = $1 AND id = $2`, w.w.org.String(), task)
}

func TestTaskErrands_WhatWasReadAndLetGoesWithThePageAndWithTheTask(t *testing.T) {
	w := newErrandRows(t, "terrgone")
	require.Equal(t, []int{1, 1, 1, 1}, []int{w.reads(t, w.page), w.lets(t, w.asked), w.reads(t, w.task), w.lets(t, w.taskAsked)})

	w.purge(t, w.page)
	assert.Equal(t, []int{0, 0, 1, 1}, []int{w.reads(t, w.page), w.lets(t, w.asked), w.reads(t, w.task), w.lets(t, w.taskAsked)})

	w.drop(t, w.task)
	assert.Zero(t, w.reads(t, w.task))
	assert.Zero(t, w.lets(t, w.taskAsked))
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM task_errand_questions WHERE task_id = $1`, w.task))
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM task_errand_answers WHERE task_id = $1`, w.task))
	assert.Equal(t, 1, countRows(t, w.w.pool,
		`SELECT count(*) FROM task_errands WHERE id = $1 AND state = 'over' AND over_why = 'page_gone' AND gone_at IS NOT NULL`, w.work))
}

// TestTaskErrands_ATaskThatWasAPageKeepsWhatEitherStillReads holds the
// rows under an ID that is a page's and a task's.
func TestTaskErrands_ATaskThatWasAPageKeepsWhatEitherStillReads(t *testing.T) {
	both := func(t *testing.T, name string) errandRows {
		w := newErrandRows(t, name)
		w.taskErrand(t, w.page)
		return w
	}

	t.Run("the task goes first", func(t *testing.T) {
		w := both(t, "terrbothtask")
		w.drop(t, w.page)
		assert.Equal(t, 1, w.reads(t, w.page), "the page's errand goes on")
		w.purge(t, w.page)
		assert.Zero(t, w.reads(t, w.page))
	})
	t.Run("the page goes first", func(t *testing.T) {
		w := both(t, "terrbothpage")
		w.purge(t, w.page)
		assert.Equal(t, 1, w.reads(t, w.page), "the task is there")
		w.drop(t, w.page)
		assert.Zero(t, w.reads(t, w.page))
	})
	t.Run("a page with no errand of before keeps none for a task that went", func(t *testing.T) {
		w := both(t, "terrbothbare")
		execSQL(t, w.w.pool, `DELETE FROM cowork_errands WHERE node_id = $1`, w.page)
		w.drop(t, w.page)
		assert.Zero(t, w.reads(t, w.page))
	})
	t.Run("a question of both keeps what was let by it for the other", func(t *testing.T) {
		w := both(t, "terrbothasked")
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_questions WHERE id = $1`, w.asked)
		assert.Zero(t, w.lets(t, w.asked), "control: it was the page's alone")
		execSQL(t, w.w.pool, `INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said)
			VALUES ($1, $2, $3, $4, 1, '{}')`, w.taskAsked, w.page, w.bob, w.errand)
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_questions WHERE id = $1`, w.taskAsked)
		assert.Equal(t, 1, w.lets(t, w.taskAsked))
		w.drop(t, w.task)
		assert.Zero(t, w.lets(t, w.taskAsked))
	})
}

// TestTaskErrands_AnotherOrganizationsIDTouchesNothing holds what is
// matched by an ID to its organization: a task's ID is its caller's to
// choose, and is its organization's own.
func TestTaskErrands_AnotherOrganizationsIDTouchesNothing(t *testing.T) {
	ctx := context.Background()
	two := func(t *testing.T, name string) (errandRows, registrationWorld) {
		w := newErrandRows(t, name)
		other := w.w
		other.org = orgRootGRN(name + "o")
		execSQL(t, w.w.pool, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, $2, now(), now())`,
			other.org.String(), name+"o")
		return w, other
	}
	theirs := func(t *testing.T, other registrationWorld, id string) {
		t.Helper()
		other.owner = other.sender
		keepTaskNamed(t, other, other.org.String(), id)
	}
	dropTheirs := func(t *testing.T, w errandRows, other registrationWorld, id string) {
		t.Helper()
		execSQL(t, w.w.pool, `DELETE FROM tasks WHERE org_grn = $1 AND id = $2`, other.org.String(), id)
	}

	t.Run("a task under a page's ID, made and deleted", func(t *testing.T) {
		w, other := two(t, "terrorgsa")
		theirs(t, other, w.page)
		dropTheirs(t, w, other, w.page)
		assert.Equal(t, 1, w.reads(t, w.page))
		assert.Equal(t, 1, w.lets(t, w.asked))
	})
	t.Run("a task under a task's ID, deleted", func(t *testing.T) {
		w, other := two(t, "terrorgsb")
		theirs(t, other, w.task)
		dropTheirs(t, w, other, w.task)
		assert.Equal(t, 1, w.reads(t, w.task))
		w.drop(t, w.task)
		assert.Zero(t, w.reads(t, w.task))
	})
	for i, theirsGoes := range []bool{true, false} {
		t.Run(fmt.Sprintf("two tasks under one ID, each with rows, theirs goes %t", theirsGoes), func(t *testing.T) {
			w, other := two(t, "terrorgsh"+string(rune('a'+i)))
			theirs(t, other, w.task)
			execSQL(t, w.w.pool, putRead, w.task, other.org.String())
			want := []int{0, 1}
			if theirsGoes {
				dropTheirs(t, w, other, w.task)
				want = []int{1, 0}
			} else {
				w.drop(t, w.task)
			}
			var got []int
			for _, org := range []string{w.w.org.String(), other.org.String()} {
				got = append(got, countRows(t, w.w.pool,
					`SELECT count(*) FROM cowork_errand_reads WHERE node_id = $1 AND org_grn = $2`, w.task, org))
			}
			assert.Equal(t, want, got)
		})
	}
	t.Run("a page that goes takes its own rows", func(t *testing.T) {
		w, other := two(t, "terrorgsi")
		theirs(t, other, w.page)
		execSQL(t, w.w.pool, putRead, w.page, other.org.String())
		w.purge(t, w.page)
		assert.Equal(t, 1, w.reads(t, w.page))
		assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_errand_reads WHERE node_id = $1 AND org_grn = $2`,
			w.page, other.org.String()), "and they are the other organization's")
	})
	t.Run("one's own is not kept by another's", func(t *testing.T) {
		w, other := two(t, "terrorgsc")
		theirs(t, other, w.task)
		w.drop(t, w.task)
		assert.Zero(t, w.reads(t, w.task))
	})
	t.Run("a row put in holds its own parent", func(t *testing.T) {
		w, other := two(t, "terrorgsd")
		theirs(t, other, w.page)
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_reads`)
		tx := begun(t, w.w.pool, putRead, w.page, w.w.org.String())
		done := soon(t, w.w.pool, func() error {
			_, err := w.w.pool.Exec(ctx, `DELETE FROM cowork_nodes WHERE id = $1`, w.page)
			return err
		})
		select {
		case err := <-done:
			t.Fatalf("the page went past the row being put in: %v", err)
		default:
		}
		require.NoError(t, tx.Commit(ctx))
		require.NoError(t, <-done)
		assert.Zero(t, w.reads(t, w.page))
	})
	t.Run("a question's ID", func(t *testing.T) {
		w, other := two(t, "terrorgse")
		theirs(t, other, uuid.NewString())
		execSQL(t, w.w.pool, `UPDATE task_errand_questions SET id = $1 WHERE org_grn = $2 AND id NOT IN
			(SELECT question_id FROM task_errand_answers)`, w.asked, other.org.String())
		execSQL(t, w.w.pool, `DELETE FROM task_errand_answers WHERE org_grn = $1`, other.org.String())
		execSQL(t, w.w.pool, `UPDATE task_errand_questions SET id = $1 WHERE org_grn = $2`, w.asked, other.org.String())

		_, err := w.w.pool.Exec(ctx, putLet, w.bob, w.errand, w.taskAsked, other.org.String())
		var pg *pgconn.PgError
		require.ErrorAs(t, err, &pg, "its parent is another's")
		assert.Equal(t, "cowork_errand_pages_question_id_fkey", pg.ConstraintName)
		execSQL(t, w.w.pool, `DELETE FROM task_errand_questions WHERE org_grn = $1 AND id = $2`, other.org.String(), w.asked)
		assert.Equal(t, 1, w.lets(t, w.asked), "theirs takes nothing of ours")
	})
	t.Run("a question's ID does not keep what was let", func(t *testing.T) {
		w, other := two(t, "terrorgsf")
		theirs(t, other, uuid.NewString())
		execSQL(t, w.w.pool, `DELETE FROM task_errand_answers WHERE org_grn = $1`, other.org.String())
		execSQL(t, w.w.pool, `UPDATE task_errand_questions SET id = $1 WHERE org_grn = $2`, w.asked, other.org.String())
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_questions WHERE id = $1`, w.asked)
		assert.Zero(t, w.lets(t, w.asked))
	})
	t.Run("a server of the release before", func(t *testing.T) {
		w := newErrandRows(t, "terrorgsg")
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_reads`)
		execSQL(t, w.w.pool, `DELETE FROM cowork_errand_pages`)
		execSQL(t, w.w.pool, putReadBefore, w.page)
		execSQL(t, w.w.pool, putLetBefore, w.bob, w.errand, w.asked)
		for _, table := range []string{"cowork_errand_reads", "cowork_errand_pages"} {
			assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM `+table+` WHERE org_grn = $1`, w.w.org.String()), table)
		}
	})
}

// TestTaskErrands_AnOrganizationDeletedWaitsForAChangeBeingWritten
// holds the record of a change to leave with its errand, of a task and
// of a page.
func TestTaskErrands_AnOrganizationDeletedWaitsForAChangeBeingWritten(t *testing.T) {
	ctx := context.Background()
	for i, table := range []string{"task_errands", "cowork_errands"} {
		t.Run(table, func(t *testing.T) {
			w := newErrandRows(t, "terrrace"+string(rune('a'+i)))
			tx := begun(t, w.w.pool, `UPDATE `+table+` SET state = 'stopped', stopped_why = 'failed' WHERE org_grn = $1`, w.w.org.String())
			done := soon(t, w.w.pool, func() error { return deleteOrg(ctx, orgpg.New(w.w.pool), w.w.org) })
			require.NoError(t, tx.Commit(ctx))
			require.NoError(t, <-done)
			for _, events := range []string{"task_errand_events", "cowork_errand_events"} {
				assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM `+events+` WHERE org_grn = $1`, w.w.org.String()), events)
			}
		})
	}
}

func TestTaskErrands_GoWithTheirOrganization(t *testing.T) {
	w := newErrandRows(t, "terrorg")

	require.NoError(t, deleteOrg(context.Background(), orgpg.New(w.w.pool), w.w.org))

	assert.Zero(t, w.reads(t, w.page)+w.reads(t, w.task))
	assert.Zero(t, w.lets(t, w.asked)+w.lets(t, w.taskAsked))
	for _, table := range []string{"cowork_errands", "task_errands", "task_errand_events", "task_errand_questions", "task_errand_answers"} {
		assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM `+table+` WHERE to_jsonb(`+table+`)::text LIKE '%' || $1 || '%'`,
			map[string]string{
				"cowork_errands": w.errand, "task_errands": w.work, "task_errand_events": w.work,
				"task_errand_questions": w.work, "task_errand_answers": w.task,
			}[table]), table)
	}
}

// TestTaskErrands_AnErasedAccountLeavesThemAsItLeavesCoworks holds what
// erasing an account does to an errand over a task to what it does to
// one over a page.
func TestTaskErrands_AnErasedAccountLeavesThemAsItLeavesCoworks(t *testing.T) {
	ctx := context.Background()
	w := newErrandRows(t, "terrerased")
	accounts := accountpg.New(w.w.pool)
	_, _, err := accounts.Request(ctx, w.w.sender)
	require.NoError(t, err)
	execSQL(t, w.w.pool, `UPDATE users SET deletion_requested_at = deletion_requested_at - interval '7 days',
		deletion_due_at = deletion_due_at - interval '7 days' WHERE grn = $1`, w.bob)

	require.NoError(t, accounts.Erase(ctx, w.w.sender))

	assert.Zero(t, w.lets(t, w.asked)+w.lets(t, w.taskAsked))
	for _, table := range []string{"cowork_errands", "task_errands"} {
		assert.Zero(t, countRows(t, w.w.pool,
			`SELECT count(*) FROM `+table+` WHERE owner_grn = $1 AND (bot_name <> '' OR bot_look IS NOT NULL OR state <> 'over')`, w.bob), table)
	}
}

// soon runs do beside the test and returns once it has answered or waits
// for a lock.
func soon(t *testing.T, p *pgxpool.Pool, do func() error) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	answered := make(chan struct{})
	go func() {
		done <- do()
		close(answered)
	}()
	require.Eventually(t, func() bool {
		select {
		case <-answered:
			return true
		default:
		}
		return countRows(t, p, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	}, 10*time.Second, 20*time.Millisecond)
	return done
}

func begun(t *testing.T, p *pgxpool.Pool, statement string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := p.Begin(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(context.Background(), statement, args...)
	require.NoError(t, err)
	return tx
}

// TestTaskErrands_ARowPutInAndItsParentDeletedDoNotPassEachOther holds
// what the foreign keys held: whichever comes first, no row stays whose
// parent is gone.
func TestTaskErrands_ARowPutInAndItsParentDeletedDoNotPassEachOther(t *testing.T) {
	type parent struct {
		constraint, gone string
		put              string
		args             []any
		id, rows         string
	}
	parents := func(w errandRows) []parent {
		reads, lets := `SELECT count(*) FROM cowork_errand_reads WHERE node_id = $1`, `SELECT count(*) FROM cowork_errand_pages WHERE question_id = $1`
		return []parent{
			{"cowork_errand_reads_node_id_fkey", `DELETE FROM cowork_nodes WHERE id = $1`,
				putRead, []any{w.page, w.w.org.String()}, w.page, reads},
			{"cowork_errand_reads_node_id_fkey", `DELETE FROM tasks WHERE id = $1`,
				putRead, []any{w.task, w.w.org.String()}, w.task, reads},
			{"cowork_errand_pages_question_id_fkey", `DELETE FROM cowork_errand_questions WHERE id = $1`,
				putLet, []any{w.bob, w.errand, w.asked, w.w.org.String()}, w.asked, lets},
			{"cowork_errand_pages_question_id_fkey", `DELETE FROM task_errand_questions WHERE id = $1`,
				putLet, []any{w.bob, w.work, w.taskAsked, w.w.org.String()}, w.taskAsked, lets},
		}
	}
	ctx := context.Background()
	refused := func(t *testing.T, err error, constraint string) {
		t.Helper()
		var pg *pgconn.PgError
		require.ErrorAs(t, err, &pg)
		assert.Equal(t, constraint, pg.ConstraintName)
	}
	for i, name := range []string{"a page", "a task", "a page's question", "a task's question"} {
		t.Run(name+", the row first", func(t *testing.T) {
			w := newErrandRows(t, "terrput"+string(rune('a'+i)))
			p := parents(w)[i]
			execSQL(t, w.w.pool, `DELETE FROM cowork_errand_reads`)
			execSQL(t, w.w.pool, `DELETE FROM cowork_errand_pages`)
			tx := begun(t, w.w.pool, p.put, p.args...)
			done := soon(t, w.w.pool, func() error {
				_, err := w.w.pool.Exec(ctx, p.gone, p.id)
				return err
			})
			require.NoError(t, tx.Commit(ctx))
			require.NoError(t, <-done)
			assert.Zero(t, countRows(t, w.w.pool, p.rows, p.id))
		})
		t.Run(name+", the deletion first", func(t *testing.T) {
			w := newErrandRows(t, "terrgo"+string(rune('a'+i)))
			p := parents(w)[i]
			execSQL(t, w.w.pool, `DELETE FROM cowork_errand_reads`)
			execSQL(t, w.w.pool, `DELETE FROM cowork_errand_pages`)
			tx := begun(t, w.w.pool, p.gone, p.id)
			done := soon(t, w.w.pool, func() error {
				_, err := w.w.pool.Exec(ctx, p.put, p.args...)
				return err
			})
			require.NoError(t, tx.Commit(ctx))
			refused(t, <-done, p.constraint)
			assert.Zero(t, countRows(t, w.w.pool, p.rows, p.id))
		})
	}
}

// TestTaskErrands_APageAndItsTaskDeletedAtOnceLeaveNothing holds the two
// deletions to one another: each alone would keep the rows for the other.
func TestTaskErrands_APageAndItsTaskDeletedAtOnceLeaveNothing(t *testing.T) {
	ctx := context.Background()
	w := newErrandRows(t, "terrtwo")
	w.taskErrand(t, w.page)
	tx := begun(t, w.w.pool, `DELETE FROM tasks WHERE id = $1`, w.page)
	done := soon(t, w.w.pool, func() error {
		_, err := w.w.pool.Exec(ctx, `DELETE FROM cowork_nodes WHERE id = $1`, w.page)
		return err
	})
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-done)
	assert.Zero(t, w.reads(t, w.page))
}

func TestTaskErrands_EndWithWhatTheyStandOn(t *testing.T) {
	for _, c := range []struct {
		name, statement, why string
		args                 func(w errandRows, session string) []any
		left                 bool
	}{
		{"the session of its run", `DELETE FROM sessions WHERE id = $1`, "device_gone",
			func(_ errandRows, s string) []any { return []any{s} }, false},
		{"its bot switched off", `UPDATE personal_bots SET switched_off_at = now() WHERE grn = $1`, "bot_off",
			func(w errandRows, _ string) []any { return []any{w.scout.String()} }, false},
		{"its bot deleted", `DELETE FROM personal_bots WHERE grn = $1`, "bot_gone",
			func(w errandRows, _ string) []any { return []any{w.scout.String()} }, false},
		{"its owner suspended", `UPDATE org_members SET suspended_at = now() WHERE org_grn = $1 AND user_grn = $2`, "left",
			func(w errandRows, _ string) []any { return []any{w.w.org.String(), w.bob} }, false},
		{"its owner removed", `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`, "left",
			func(w errandRows, _ string) []any { return []any{w.w.org.String(), w.bob} }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newErrandRows(t, "terrend"+uuid.NewString()[:8])
			var session string
			require.NoError(t, w.w.pool.QueryRow(context.Background(),
				`INSERT INTO sessions (token_hash, user_grn, created_at, expires_at)
				 VALUES ($1, $2, now(), now() + interval '1 hour') RETURNING id::text`, uuid.NewString(), w.bob).Scan(&session))
			execSQL(t, w.w.pool, `UPDATE task_errands SET bot_grn = $2, state = 'working', runs = 1, session_id = $3,
				run_key = repeat('a', 43), heard_at = now(), conversation = 1 WHERE id = $1`, w.work, w.scout.String(), session)

			execSQL(t, w.w.pool, c.statement, c.args(w, session)...)

			assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM task_errands
				WHERE id = $1 AND state = 'over' AND over_why = $2 AND (left_at IS NOT NULL) = $3`, w.work, c.why, c.left))
			var states []string
			rows, err := w.w.pool.Query(context.Background(),
				`SELECT state || coalesce(' ' || why, '') FROM task_errand_events WHERE errand_id = $1 ORDER BY id`, w.work)
			require.NoError(t, err)
			states, err = pgx.CollectRows(rows, pgx.RowTo[string])
			require.NoError(t, err)
			assert.Equal(t, []string{"waiting", "working", "over " + c.why}, states)
		})
	}
}

func TestTaskErrands_WhatIsAskedMarksTheTask(t *testing.T) {
	w := newErrandRows(t, "terrmark")
	marked := func() int {
		return countRows(t, w.w.pool, `SELECT count(*) FROM tasks WHERE id = $1 AND outside`, w.task)
	}
	require.Zero(t, marked(), "control")

	execSQL(t, w.w.pool, `UPDATE task_errand_questions SET outside = true WHERE id = $1`, w.taskAsked)
	require.Zero(t, marked(), "control: an insert marks the task")
	execSQL(t, w.w.pool, `DELETE FROM task_errand_answers WHERE question_id = $1`, w.taskAsked)
	execSQL(t, w.w.pool, `INSERT INTO task_errand_answers (question_id, org_grn, task_id, said, key_version, outside)
		SELECT id, org_grn, task_id, said, key_version, true FROM task_errand_questions WHERE id = $1`, w.taskAsked)

	assert.Equal(t, 1, marked())
	_, err := w.w.pool.Exec(context.Background(), `UPDATE task_errand_answers SET outside = false WHERE question_id = $1`, w.taskAsked)
	assert.ErrorContains(t, err, "not taken back")
}

// TestMigration000278_GoesBackAndBringsTheKeysBack goes back with rows of
// both kinds of errand.
func TestMigration000278_GoesBackAndBringsTheKeysBack(t *testing.T) {
	const page, errand, question, task = "e0000000-0000-0000-0000-000000000001", "e0000000-0000-0000-0000-000000000002",
		"e0000000-0000-0000-0000-000000000003", "e0000000-0000-0000-0000-000000000004"
	databaseURL := isolatedSchema(t, pool(t), "migrate_000278")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(278))
	p, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	org, bob := orgRootGRN("mig278").String(), "grn:root/iam/user/bob"
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig278', now(), now())`, org)
	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 'Plan', 'one', 'page', $3, $3, 3, 'a')`, page, org, bob)
	execSQL(t, p, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, state)
		VALUES ($1, $2, $3, $4, 'grn:root/iam/bot/scout', 'Scout', 'waiting')`, bob, errand, org, page)
	execSQL(t, p, `INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said)
		VALUES ($1, $2, $3, $4, 1, '{}')`, question, page, bob, errand)
	execSQL(t, p, `INSERT INTO cowork_space_keys (version, org_grn, wrapped) VALUES (1, $1, 'x')`, org)
	execSQL(t, p, `INSERT INTO tasks (id, org_grn, head, text, key_version)
		VALUES ($1, $2, '\x0100000001'::bytea || sha256('h'), '\x0100000001'::bytea || sha256('t'), 1)`, task, org)
	execSQL(t, p, putRead, page, org)
	execSQL(t, p, putRead, task, org)
	execSQL(t, p, putLet, bob, errand, question, org)

	require.NoError(t, m.Steps(-1), "back by this one")

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_errand_reads`), "the page's stays, the task's goes")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_errand_pages`))
	_, err = p.Exec(t.Context(), putReadBefore, task)
	assert.ErrorContains(t, err, "cowork_errand_reads_node_id_fkey", "the key is back")
	execSQL(t, p, `DELETE FROM cowork_nodes WHERE id = $1`, page)
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM cowork_errand_reads`)+
		countRows(t, p, `SELECT count(*) FROM cowork_errand_pages`), "and it deletes as before")

	execSQL(t, p, `INSERT INTO cowork_nodes (id, org_grn, title, body, kind, author_grn, editor_grn, size, position)
		VALUES ($1, $2, 'Plan', 'one', 'page', $3, $3, 3, 'a')`, page, org, bob)
	execSQL(t, p, `INSERT INTO cowork_errand_questions (id, node_id, owner_grn, errand_id, conversation, said)
		VALUES ($1, $2, $3, $4, 1, '{}')`, question, page, bob, errand)
	execSQL(t, p, putReadBefore, page)
	execSQL(t, p, putLetBefore, bob, errand, question)

	require.NoError(t, m.Steps(1), "and up again")

	for _, table := range []string{"cowork_errand_reads", "cowork_errand_pages"} {
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM `+table+` WHERE org_grn = $1`, org), "what was there takes its parent's: "+table)
	}
}
