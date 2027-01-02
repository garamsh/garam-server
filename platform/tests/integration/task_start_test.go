package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// starts is what the store tells of the starts on s, the times aside,
// which it checks are kept.
func (w startWorld) starts(s task.State) []botrun.Start {
	w.t.Helper()
	got, err := w.turns.Starts(w.t.Context(), w.org, []string{s.ID})
	require.NoError(w.t, err)
	for i := range got {
		assert.False(w.t, got[i].Since.IsZero())
		got[i] = botrun.Start{
			Task: got[i].Task, Bot: got[i].Bot, Running: got[i].Running, Starting: got[i].Starting,
			Busy: got[i].Busy, Until: got[i].Until,
		}
	}
	return got
}

func TestTaskStart_FollowsTheWorkFromWaitingToDone(t *testing.T) {
	w := newStartWorld(t, "taskstart", botrun.Limits{})
	made := w.give(w.ada)
	waits := botrun.Start{Task: made.ID, Bot: w.bot.String()}
	assert.Equal(t, []botrun.Start{waits}, w.starts(made))

	turn, ok := w.poll("")
	require.True(t, ok)
	assert.Equal(t, []botrun.Start{{Task: made.ID, Starting: true}}, w.starts(made))

	// Another task waits behind this work.
	next := w.give(w.ada)
	require.False(t, w.begin(turn).Stop)
	assert.Equal(t, []botrun.Start{{Task: made.ID, Running: true}}, w.starts(made))
	assert.Equal(t, []botrun.Start{{Task: next.ID, Bot: w.bot.String(), Busy: true}}, w.starts(next))

	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = 'done'`)
	assert.Empty(t, w.starts(made))
}

func TestTaskStart_ALimitSaysWhenItLetsTheWorkThrough(t *testing.T) {
	w := newStartWorld(t, "taskstartlimit", botrun.Limits{Asker: 1})
	w.give(w.ada)
	first, ok := w.poll("")
	require.True(t, ok)
	w.done(first)
	next := w.give(w.ada)

	_, ok = w.poll("")
	require.False(t, ok)
	got := w.starts(next)
	require.Len(t, got, 1)
	var until bool
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT $1::timestamptz BETWEEN now() + interval '55 minutes' AND now() + interval '61 minutes'`,
		got[0].Until).Scan(&until))
	assert.True(t, until, "an hour after the start that filled the limit: %s", got[0].Until)

	// Put off for another reason, it is at no limit.
	require.NoError(t, w.tasks.PutOff(t.Context(), w.rowsWaiting()))
	assert.Equal(t, []botrun.Start{{Task: next.ID, Bot: w.bot.String()}}, w.starts(next))
}

// rowsWaiting is the rows of the bot's Inbox that started nothing.
func (w startWorld) rowsWaiting() []string {
	w.t.Helper()
	var ids []string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT array_agg(id::text) FROM inbox_rows WHERE owner_grn = $1 AND NOT started`, w.bot.String()).Scan(&ids))
	return ids
}

// Why a switch, who may start the bot or outside words hold work is for
// who asked: nothing of it is among what every reader is told from.
func TestTaskStart_SaysNothingOfWhatIsForWhoAskedAlone(t *testing.T) {
	for name, hold := range map[string]func(w startWorld){
		"who asked is forbidden": func(w startWorld) { w.refused[w.ada.ID] = true },
		"its switch is off": func(w startWorld) {
			require.NoError(w.t, w.switches.SetBot(w.t.Context(), w.org, w.bot, false, grnOf("user", "taskheld-ada")))
		},
		"the organization's switch is off": func(w startWorld) {
			require.NoError(w.t, w.switches.SetOrg(w.t.Context(), w.org, false, grnOf("user", "taskheld-ada")))
		},
		"outside words": func(w startWorld) { execSQL(w.t, w.pool, `UPDATE tasks SET outside = true`) },
		"too deep": func(w startWorld) {
			execSQL(w.t, w.pool, `UPDATE task_changes SET depth = $1`, botrun.MaxDepth+1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newStartWorld(t, "taskheld", botrun.Limits{})
			made := w.give(w.ada)
			hold(w)
			_, ok := w.poll("")
			require.False(t, ok)
			assert.Equal(t, []botrun.Start{{Task: made.ID, Bot: w.bot.String()}}, w.starts(made))
		})
	}
}

// A computer's refusal at a limit is kept as a poll's is, and a run
// that somebody typed is nothing the bot started on the task by itself.
func TestTaskStart_ARegisteredBotsTaskSaysTheLimitAndItsRun(t *testing.T) {
	w := newDeskWorld(t, "taskstartpc", botrun.Limits{Asker: 1})
	runs := func(s task.State) []botrun.Start {
		got, err := w.runs.Starts(t.Context(), w.org, []string{s.ID})
		require.NoError(t, err)
		return got
	}
	first := w.give(w.ada)
	run := w.begin(w.rows()...)
	require.Len(t, runs(first), 1)
	assert.True(t, runs(first)[0].Running)

	execSQL(t, w.pool, `UPDATE bot_runs SET kind = 'owner'`)
	assert.Empty(t, runs(first))
	execSQL(t, w.pool, `UPDATE bot_runs SET kind = 'given'`)
	w.end(run, "done")
	assert.Empty(t, runs(first))

	next := w.give(w.ada)
	status, body := w.refusedRows(w.rowsOf(next)...)
	require.Equal(t, http.StatusTooManyRequests, status, body)
	got := runs(next)
	require.Len(t, got, 1)
	assert.False(t, got[0].Until.IsZero())

	// A row that was put away starts nothing and waits for nothing.
	execSQL(t, w.pool, `UPDATE inbox_rows SET done_at = now()`)
	assert.Empty(t, runs(next))
}

// rowsOf is the rows of the task in the bot's Inbox that started
// nothing.
func (w deskWorld) rowsOf(s task.State) []string {
	w.t.Helper()
	var ids []string
	require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
		`SELECT array_agg(id::text) FROM inbox_rows WHERE task_id = $1 AND owner_grn = $2 AND NOT started`,
		s.ID, w.bot.String()).Scan(&ids))
	return ids
}
