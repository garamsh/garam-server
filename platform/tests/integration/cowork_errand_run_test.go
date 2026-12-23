package integration_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
)

const errandDesk = "desk-0123456789abcdef"

const errandLaptop = "laptop-0123456789abcdef"

// runWorld is an errand world whose Scout is of the PC errandDesk,
// which is signed in twice.
type runWorld struct {
	errandWorld
	desk, laptop string
}

func newRunWorld(t *testing.T, name string) runWorld {
	w := runWorld{errandWorld: newErrandWorld(t, name)}
	_, _, err := botrecord.DeclarePersonal(context.Background(), w.bots, w.w.sender, botrecord.Declaration{Name: "Scout", PC: errandDesk,
		Look: botlook.Look{Color: "mint", Head: "beret"}})
	require.NoError(t, err)
	w.desk, w.laptop = w.session(), w.session()
	return w
}

// session is a new session of Bob's.
func (w runWorld) session() string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.w.pool.QueryRow(context.Background(),
		`INSERT INTO sessions (token_hash, user_grn, created_at, expires_at)
		 VALUES ($1, $2, now(), now() + interval '1 hour') RETURNING id::text`, uuid.NewString(), w.bob).Scan(&id))
	return id
}

func runKey(c string) string { return strings.Repeat(c, 43) }

func (w runWorld) take(e document.Errand, session, key string) (document.ErrandRun, error) {
	return w.store.TakeErrand(context.Background(), w.bob, e, document.ErrandTaker{PC: errandDesk, Session: session, Key: key})
}

func (w runWorld) word(e document.Errand, run int, session, key string) document.ErrandWord {
	return document.ErrandWord{Owner: w.bob, Bot: e.Bot, ID: e.ID, Run: run, Session: session, Key: key}
}

func (w runWorld) hear(word document.ErrandWord) error {
	_, err := w.store.HearErrand(context.Background(), word)
	return err
}

// taken is a new task of Bob's that Scout is at work on at the desk,
// and what a token of its run says.
func (w runWorld) taken() (string, document.Errand, document.ErrandWord) {
	w.t.Helper()
	page, e := w.picked()
	_, err := w.take(e, w.desk, runKey("a"))
	require.NoError(w.t, err)
	word := w.word(e, 1, w.desk, runKey("a"))
	require.NoError(w.t, w.hear(word), "control: the run at work")
	return page, e, word
}

// silence puts back when the run's key was last heard.
func (w runWorld) silence(id, by string) {
	execSQL(w.t, w.w.pool, `UPDATE cowork_errands SET heard_at = now() - $3::interval WHERE owner_grn = $1 AND id = $2`, w.bob, id, by)
}

func TestCoworkErrandRuns_ARunIsTakenOnce(t *testing.T) {
	w := newRunWorld(t, "runonce")
	ctx := context.Background()
	_, e := w.picked()

	_, err := w.store.TakeErrand(ctx, w.bob, e, document.ErrandTaker{PC: errandLaptop, Session: w.laptop, Key: runKey("b")})
	require.ErrorIs(t, err, document.ErrErrandPC)
	_, err = w.take(e, uuid.NewString(), runKey("b"))
	require.Error(t, err, "a session that is no more")

	type answer struct {
		run document.ErrandRun
		err error
	}
	take := func(session, key string) chan answer {
		out := make(chan answer, 1)
		go func() {
			run, err := w.take(e, session, key)
			out <- answer{run, err}
		}()
		return out
	}
	first, second := take(w.desk, runKey("a")), take(w.laptop, runKey("b"))
	a, b := <-first, <-second
	won, lost, session, key := a, b, w.desk, runKey("a")
	if a.err != nil {
		won, lost, session, key = b, a, w.laptop, runKey("b")
	}
	require.NoError(t, won.err)
	require.ErrorIs(t, lost.err, document.ErrErrandState)
	assert.Equal(t, 1, won.run.Errand.Runs)
	assert.Equal(t, 1, won.run.Conversation)
	assert.True(t, won.run.Fresh)

	again, err := w.take(e, session, key)
	require.NoError(t, err, "the same request once more")
	assert.Equal(t, won.run.Errand.Runs, again.Errand.Runs)
	assert.True(t, again.Fresh)
	assert.Equal(t, []string{"waiting", "working"}, w.events(e.ID))
}

// TestCoworkErrandRuns_ATakeWaitsForThePersonsDeletionHoldingNothingOfTheirs
// has a deletion of the person hold the organization's lock, as it does
// before it takes the session.
func TestCoworkErrandRuns_ATakeWaitsForThePersonsDeletionHoldingNothingOfTheirs(t *testing.T) {
	w := newRunWorld(t, "rundeletion")
	ctx := context.Background()
	_, e := w.picked()
	tx, err := w.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.w.org.String())
	require.NoError(t, err)
	took := started(func() error {
		_, err := w.take(e, w.desk, runKey("a"))
		return err
	})
	require.Eventually(t, func() bool {
		return countRows(t, w.w.pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) > 0
	}, 10*time.Second, 10*time.Millisecond, "the take waits for the lock")
	_, err = tx.Exec(ctx, `SELECT FROM sessions WHERE id = $1 FOR UPDATE NOWAIT`, w.desk)
	require.NoError(t, err, "the take holds the session while it waits")
	_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, w.desk)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	err = <-took
	require.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "%v", err)
	assert.Equal(t, cowork.ErrandWaiting, w.state(e.ID))
}

// errandRunsMigration is the migration that adds the runs.
const errandRunsMigration = 200

// TestMigrationErrandRuns_GoesDownAndUpAgainOverRowsInEveryState holds
// that a run at work, which loses its session and its key on the way
// down, does not keep the migration from being applied again.
func TestMigrationErrandRuns_GoesDownAndUpAgainOverRowsInEveryState(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_errand_runs")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(errandRunsMigration))
	p := connect(t, databaseURL, nil)
	const owner = "grn:root/iam/user/ada"
	for state, columns := range map[string]string{
		"waiting": `NULL, NULL, NULL, NULL, NULL, NULL`,
		"working": `gen_random_uuid(), repeat('k', 43), now(), 1, NULL, NULL`,
		"asking":  `gen_random_uuid(), repeat('k', 43), now(), 1, NULL, NULL`,
		"stopped": `gen_random_uuid(), repeat('k', 43), now(), 1, 'cut_off', NULL`,
		"over":    `gen_random_uuid(), repeat('k', 43), now(), 1, NULL, 'device_gone'`,
	} {
		execSQL(t, p, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name, runs, state,
				session_id, run_key, heard_at, conversation, stopped_why, over_why)
			SELECT $1, gen_random_uuid(), 'grn:root/iam/org/acme', gen_random_uuid(), 'grn:root/iam/bot/pb-scout', 'Scout', 1, $2, `+columns, owner, state)
	}
	in := func(state string) int {
		return countRows(t, p, `SELECT count(*) FROM cowork_errands WHERE state = $1`, state)
	}
	require.Equal(t, 1, in("working"))

	require.NoError(t, m.Steps(-1), "down")
	assert.Zero(t, in("working"))
	assert.Equal(t, 2, in("stopped"))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_errands WHERE over_why = 'released'`))
	require.NoError(t, m.Steps(1), "and up again")
	assert.Equal(t, 5, countRows(t, p, `SELECT count(*) FROM cowork_errands`))
}

func TestCoworkErrandRuns_OnlyTheRunAtWorkIsHeard(t *testing.T) {
	w := newRunWorld(t, "runheard")
	ctx := context.Background()
	_, e, word := w.taken()
	for name, other := range map[string]document.ErrandWord{
		"another run":     w.word(e, 2, w.desk, runKey("a")),
		"another key":     w.word(e, 1, w.desk, runKey("b")),
		"another session": w.word(e, 1, w.laptop, runKey("a")),
		"another bot":     {Owner: w.bob, Bot: w.quill.String(), ID: e.ID, Run: 1, Session: w.desk, Key: runKey("a")},
	} {
		require.ErrorIs(t, w.hear(other), document.ErrErrandState, name)
		other.Run = 0
		if name != "another run" {
			_, err := w.store.RunOf(ctx, other)
			require.ErrorIs(t, err, document.ErrErrandState, name)
		}
	}
	run, err := w.store.RunOf(ctx, word)
	require.NoError(t, err)
	assert.Equal(t, 1, run)

	stop := func(session string, run int) cowork.ErrandState {
		require.NoError(t, w.store.StopErrand(ctx, w.bob, e.ID, session, run, document.ErrandCutOff))
		return w.state(e.ID)
	}
	assert.Equal(t, cowork.ErrandWorking, stop(w.laptop, 1), "another device")
	assert.Equal(t, cowork.ErrandWorking, stop(w.desk, 2), "not its last run")
	assert.Equal(t, cowork.ErrandStopped, stop(w.desk, 1))
	assert.Equal(t, cowork.ErrandStopped, stop(w.desk, 1), "said again")
	require.ErrorIs(t, w.hear(word), document.ErrErrandState)
	assert.Equal(t, []string{"waiting", "working", "stopped cut_off"}, w.events(e.ID))

	require.NoError(t, w.store.RestartErrand(ctx, w.bob, e, 1))
	require.ErrorIs(t, w.hear(word), document.ErrErrandState, "it waits")
	next, err := w.take(e, w.desk, runKey("c"))
	require.NoError(t, err)
	assert.Equal(t, 2, next.Errand.Runs)
	assert.Equal(t, 1, next.Conversation)
	assert.False(t, next.Fresh, "the conversation goes on")
	require.ErrorIs(t, w.hear(word), document.ErrErrandState, "the run before writes nothing")
	require.NoError(t, w.hear(w.word(e, 2, w.desk, runKey("c"))))
	assert.Equal(t, cowork.ErrandWorking, stop(w.desk, 1), "an old run ends nothing")
}

func TestCoworkErrandRuns_ASilentRunIsStoppedAndStaysSo(t *testing.T) {
	w := newRunWorld(t, "runsilent")
	page, e, word := w.taken()
	w.silence(e.ID, "9 minutes")
	require.NoError(t, w.hear(word))
	w.silence(e.ID, "11 minutes")
	assert.Equal(t, cowork.ErrandStopped, w.state(e.ID), "by the clock")
	assert.Equal(t, cowork.StageYours, w.task(page).Stage(w.bob))
	require.ErrorIs(t, w.hear(word), document.ErrErrandState)
	require.ErrorIs(t, w.hear(word), document.ErrErrandState, "no later word brings it back")
	assert.Equal(t, []string{"waiting", "working", "stopped unheard"}, w.events(e.ID))
}

func TestCoworkErrandRuns_WhateverEndsTheErrandRefusesTheNextWord(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(w runWorld, page string) error{
		"released": func(w runWorld, page string) error { return w.store.ReleaseErrand(ctx, w.w.org, w.bob, page) },
		"given": func(w runWorld, page string) error {
			return w.step(w.bob, page, document.TaskStep{Move: cowork.MoveAssign, To: w.ada})
		},
		"trashed": func(w runWorld, page string) error {
			_, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil)
			return err
		},
		"switched": func(w runWorld, _ string) error {
			_, err := w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, true)
			return err
		},
		"botgone": func(w runWorld, _ string) error { return w.bots.DeletePersonal(ctx, w.w.sender, w.scout, errandDesk) },
		"suspended": func(w runWorld, _ string) error {
			_, err := w.w.orgs.SuspendMember(ctx, w.w.org, w.w.sender, "")
			return err
		},
		"left": func(w runWorld, _ string) error { return w.w.orgs.RemoveMember(ctx, w.w.org, w.w.sender, "") },
		"device": func(w runWorld, _ string) error {
			_, err := w.w.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, w.desk)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newRunWorld(t, "runend"+name)
			page, e, word := w.taken()
			require.NoError(t, end(w, page))
			require.ErrorIs(t, w.hear(word), document.ErrErrandOver)
			assert.Equal(t, cowork.ErrandOver, w.state(e.ID))
		})
	}
}

// TestCoworkErrandRuns_ATaskThatWentOnUnseenEndsTheErrand has the task
// change with its errand left live, as a server of before leaves it.
func TestCoworkErrandRuns_ATaskThatWentOnUnseenEndsTheErrand(t *testing.T) {
	for why, step := range map[string]document.TaskStep{
		"reassigned": {Move: cowork.MoveAssign},
		"done":       {Move: cowork.MoveFinish},
	} {
		t.Run(why, func(t *testing.T) {
			w := newRunWorld(t, "rununseen"+why)
			page := w.give(w.bob, w.bob, nil)
			require.NoError(t, w.assign(page, w.draft(page, w.scout)))
			e := *w.task(page).Errand
			_, err := w.take(e, w.desk, runKey("a"))
			require.NoError(t, err)
			if step.Move == cowork.MoveAssign {
				step.To = w.ada
			}
			require.NoError(t, w.step(w.bob, page, step))
			execSQL(t, w.w.pool, `UPDATE cowork_errands SET state = 'working', over_why = NULL WHERE owner_grn = $1 AND id = $2`, w.bob, e.ID)
			require.Equal(t, cowork.ErrandWorking, w.state(e.ID), "control")
			require.ErrorIs(t, w.hear(w.word(e, 1, w.desk, runKey("a"))), document.ErrErrandOver)
			events := w.events(e.ID)
			assert.Equal(t, "over "+why, events[len(events)-1])
		})
	}
}

func TestCoworkErrandRuns_TheOrganizationsSwitchRefusesTheNextWord(t *testing.T) {
	w := newRunWorld(t, "runswitch")
	_, _, word := w.taken()
	off := false
	_, err := w.w.orgs.UpdateOrg(context.Background(), w.w.org, org.Patch{Errands: &off})
	require.NoError(t, err)
	require.ErrorIs(t, w.hear(word), document.ErrErrandOff)
}

func TestCoworkErrandRuns_ThePCIsToldWhatWaitsForItAndWhatItHas(t *testing.T) {
	w := newRunWorld(t, "runlist")
	ctx := context.Background()
	_, working, _ := w.taken()
	_, waits := w.picked()
	list := func(pc, session string) []string {
		found, err := w.store.ErrandsOf(ctx, w.bob, pc, session)
		require.NoError(t, err)
		ids := []string{}
		for _, e := range found {
			ids = append(ids, e.ID)
		}
		return ids
	}
	assert.Equal(t, []string{working.ID, waits.ID}, list(errandDesk, w.desk))
	assert.Equal(t, []string{waits.ID}, list(errandDesk, w.laptop))
	assert.Equal(t, []string{working.ID}, list(errandLaptop, w.desk))
	w.age(waits.ID, "8 days")
	assert.Equal(t, []string{working.ID}, list(errandDesk, w.desk), "one that waited a week is stopped")
	_, err := w.take(waits, w.desk, runKey("d"))
	require.ErrorIs(t, err, document.ErrErrandState)

	runner := "pc/" + w.desk
	told := func() bool {
		is, err := w.store.ErrandWaits(ctx, w.bob, runner)
		require.NoError(t, err)
		return is
	}
	execSQL(t, w.w.pool, `INSERT INTO presence_runners (runner, owner_grn, heard_at) VALUES ($1, $2, now())`, runner, w.bob)
	w.age(waits.ID, "1 day")
	assert.False(t, told(), "the PC says it has no such bot")
	execSQL(t, w.w.pool, `INSERT INTO presence_states (runner, participant_grn, status, since) VALUES ($1, $2, 'online', now())`, runner, w.scout.String())
	assert.True(t, told())
	w.age(waits.ID, "8 days")
	assert.False(t, told())
}

func TestCoworkErrandRuns_ClosedIsSaidOfATaskThatIsOver(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(w runWorld, page string) error{
		"": func(w runWorld, page string) error { return w.store.ReleaseErrand(ctx, w.w.org, w.bob, page) },
		document.ErrandPageGone: func(w runWorld, page string) error {
			if _, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil); err != nil {
				return err
			}
			return w.store.PurgeNode(ctx, w.w.org, w.ada, page, true, nil)
		},
		document.ErrandOwnerLeft: func(w runWorld, _ string) error { return w.w.orgs.RemoveMember(ctx, w.w.org, w.w.sender, "") },
		document.ErrandTaskDone: func(w runWorld, page string) error {
			if err := w.step(w.bob, page, document.TaskStep{Move: cowork.MoveFinish}); err != nil || w.task(page).Task.Status == cowork.StatusDone {
				return err
			}
			return w.step(w.ada, page, document.TaskStep{Move: cowork.MoveFinish})
		},
	} {
		t.Run("closed"+name, func(t *testing.T) {
			w := newRunWorld(t, "runclosed"+strings.ReplaceAll(name, "_", ""))
			page, e, _ := w.taken()
			require.NoError(t, end(w, page))
			closed, err := w.store.ErrandClosed(ctx, e)
			require.NoError(t, err)
			assert.Equal(t, name, closed.Why)
			assert.Equal(t, name == "", closed.At.IsZero())
		})
	}
}
