package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// errandWorld is a task world whose Bob has two bots of his own.
type errandWorld struct {
	taskWorld
	bots         botrecord.Store
	scout, quill grn.GRN
}

func newErrandWorld(t *testing.T, name string) errandWorld {
	w := errandWorld{taskWorld: newTaskWorld(t, name)}
	// An errand's row outlives the organization of a run before.
	execSQL(t, w.w.pool, `DELETE FROM cowork_errands WHERE owner_grn = $1`, w.bob)
	w.bots = botrecordpg.New(w.w.pool)
	w.scout = declarePersonal(t, w.bots, w.w.sender, "Scout").GRN
	w.quill = declarePersonal(t, w.bots, w.w.sender, "Quill").GRN
	return w
}

func (w errandWorld) draft(page string, bot grn.GRN) document.ErrandDraft {
	w.t.Helper()
	return document.ErrandDraft{ID: uuid.NewString(), Bot: bot.String(), Over: w.task(page).Last.ID}
}

func (w errandWorld) assign(page string, d document.ErrandDraft) error {
	return w.store.AssignErrand(context.Background(), w.w.org, w.bob, page, d)
}

// picked is a new task of Bob's that Scout has, and its errand.
func (w errandWorld) picked() (string, document.Errand) {
	w.t.Helper()
	page := w.give(w.ada, w.bob, nil)
	require.NoError(w.t, w.assign(page, w.draft(page, w.scout)))
	e := w.task(page).Errand
	require.NotNil(w.t, e)
	return page, *e
}

func (w errandWorld) state(id string) cowork.ErrandState {
	w.t.Helper()
	e, err := w.store.Errand(context.Background(), w.bob, id)
	require.NoError(w.t, err)
	return e.State
}

// events are what the audit has of an errand.
func (w errandWorld) events(id string) []string {
	w.t.Helper()
	rows, err := w.w.pool.Query(context.Background(),
		`SELECT state || coalesce(' ' || why, '') FROM cowork_errand_events WHERE owner_grn = $1 AND errand_id = $2 AND let_page IS NULL ORDER BY id`, w.bob, id)
	require.NoError(w.t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(w.t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(w.t, rows.Err())
	return out
}

// age puts back when an errand came to where it stands.
func (w errandWorld) age(id, by string) {
	execSQL(w.t, w.w.pool, `UPDATE cowork_errands SET since = now() - $3::interval WHERE owner_grn = $1 AND id = $2`, w.bob, id, by)
}

func TestCoworkErrands_APickBeginsTheTaskAndLeavesItsAssignee(t *testing.T) {
	w := newErrandWorld(t, "errandpick")
	page, e := w.picked()
	p := w.task(page)
	assert.Equal(t, w.bob, p.Task.Assignee)
	assert.Equal(t, cowork.StatusDoing, p.Task.Status)
	assert.Equal(t, cowork.StageDoing, p.Stage(w.bob))
	assert.Equal(t, w.scout.String(), e.Bot)
	assert.Equal(t, "Scout", e.BotName)
	assert.Equal(t, cowork.ErrandWaiting, e.State)
	assert.Zero(t, e.Runs)
	assert.Equal(t, []string{"waiting"}, w.events(e.ID))
}

// TestCoworkErrands_AnErrandNamesItsBotAsPeopleReadIt holds garam
// ADR-0401 decision 2.
func TestCoworkErrands_AnErrandNamesItsBotAsPeopleReadIt(t *testing.T) {
	w := newErrandWorld(t, "errandname")
	b, _, err := botrecord.DeclarePersonal(context.Background(), w.bots, w.w.sender,
		botrecord.Declaration{Name: "bot-2", DisplayName: "검토 봇"})
	require.NoError(t, err)
	page := w.give(w.ada, w.bob, nil)
	require.NoError(t, w.assign(page, w.draft(page, b.GRN)))
	assert.Equal(t, "검토 봇", w.task(page).Errand.BotName)
}

func TestCoworkErrands_OnePressIsOneErrand(t *testing.T) {
	w := newErrandWorld(t, "errandpress")
	page := w.give(w.ada, w.bob, nil)
	d := w.draft(page, w.scout)
	a, b := started(func() error { return w.assign(page, d) }), started(func() error { return w.assign(page, d) })
	require.NoError(t, <-a)
	require.NoError(t, <-b)
	assert.Equal(t, []string{"waiting"}, w.events(d.ID))

	require.NoError(t, w.assign(page, w.draft(page, w.scout)), "the bot that has it, picked again")
	assert.Equal(t, d.ID, w.task(page).Errand.ID)

	require.NoError(t, w.store.ReleaseErrand(context.Background(), w.w.org, w.bob, page))
	d.Over = w.task(page).Last.ID
	require.NoError(t, w.assign(page, d))
	assert.Nil(t, w.task(page).Errand, "a press sent again after its errand is over starts nothing")
	require.NoError(t, w.assign(page, w.draft(page, w.scout)))
	assert.NotNil(t, w.task(page).Errand, "control: a new press does")
}

func TestCoworkErrands_OfTwoBotsPickedAtOnceOneHasTheTask(t *testing.T) {
	w := newErrandWorld(t, "errandtwo")
	page := w.give(w.ada, w.bob, nil)
	one, two := w.draft(page, w.scout), w.draft(page, w.quill)
	a, b := started(func() error { return w.assign(page, one) }), started(func() error { return w.assign(page, two) })
	errs := []error{<-a, <-b}
	if errs[0] != nil {
		errs[0], errs[1] = errs[1], errs[0]
	}
	require.NoError(t, errs[0])
	require.ErrorIs(t, errs[1], document.ErrErrandLive)

	has := w.task(page).Errand
	other := w.scout
	if has.Bot == w.scout.String() {
		other = w.quill
	}
	d := w.draft(page, other)
	d.Replaces = uuid.NewString()
	require.ErrorIs(t, w.assign(page, d), document.ErrErrandLive, "it names another than the live one")
	d.Replaces = has.ID
	require.NoError(t, w.assign(page, d))
	assert.Equal(t, d.ID, w.task(page).Errand.ID)
	assert.Equal(t, []string{"waiting", "over replaced"}, w.events(has.ID))
}

func TestCoworkErrands_OnlyTheAssigneesOwnBotIsPicked(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandwho")
	page := w.give(w.ada, w.bob, nil)
	adas := declarePersonal(t, w.bots, w.w.owner, "Ada's").GRN

	d := w.draft(page, adas)
	require.ErrorIs(t, w.store.AssignErrand(ctx, w.w.org, w.ada, page, d), cowork.ErrTaskParty, "whoever is not the assignee")
	require.ErrorIs(t, w.store.ReleaseErrand(ctx, w.w.org, w.ada, page), cowork.ErrTaskParty)
	require.ErrorIs(t, w.assign(page, d), document.ErrErrandBot, "another person's bot")
	require.ErrorIs(t, w.assign(page, w.draft(page, w.bot(t))), document.ErrErrandBot, "an organization's bot")

	_, err := w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, true)
	require.NoError(t, err)
	require.ErrorIs(t, w.assign(page, w.draft(page, w.scout)), document.ErrErrandBotOff)
	stale := w.draft(page, w.quill)
	stale.Over = uuid.NewString()
	require.ErrorIs(t, w.assign(page, stale), document.ErrTaskMoved)

	off, on := false, true
	_, err = w.w.orgs.UpdateOrg(ctx, w.w.org, org.Patch{Errands: &off})
	require.NoError(t, err)
	require.ErrorIs(t, w.assign(page, w.draft(page, w.quill)), document.ErrErrandOff)
	_, err = w.w.orgs.UpdateOrg(ctx, w.w.org, org.Patch{Errands: &on})
	require.NoError(t, err)
	assert.Nil(t, w.task(page).Errand)
	require.NoError(t, w.assign(page, w.draft(page, w.quill)), "control")
}

// TestCoworkErrands_WhateverEndsOneEndsItAtOnce goes through ADR-0395
// decision 16's list, but for the device, which no errand has before a
// run.
func TestCoworkErrands_WhateverEndsOneEndsItAtOnce(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, why string
		end       func(w errandWorld, page string) error
	}{
		{"released", "released", func(w errandWorld, page string) error {
			return w.store.ReleaseErrand(ctx, w.w.org, w.bob, page)
		}},
		{"given", "reassigned", func(w errandWorld, page string) error {
			return w.step(w.bob, page, document.TaskStep{Move: cowork.MoveAssign, To: w.ada})
		}},
		{"finished", "done", func(w errandWorld, page string) error {
			if err := w.step(w.bob, page, document.TaskStep{Move: cowork.MoveFinish}); err != nil {
				return err
			}
			if w.task(page).Task.Status == cowork.StatusDone {
				return nil
			}
			return w.step(w.ada, page, document.TaskStep{Move: cowork.MoveFinish})
		}},
		{"trashed", "page_gone", func(w errandWorld, page string) error {
			_, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil)
			return err
		}},
		{"trashedabove", "page_gone", func(w errandWorld, _ string) error {
			_, err := w.store.TrashNode(ctx, w.w.org, w.ada, w.page.ID, nil)
			return err
		}},
		{"switched", "bot_off", func(w errandWorld, _ string) error {
			_, err := w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, true)
			return err
		}},
		{"botgone", "bot_gone", func(w errandWorld, _ string) error {
			return w.bots.DeletePersonal(ctx, w.w.sender, w.scout, "")
		}},
		{"suspended", "left", func(w errandWorld, _ string) error {
			_, err := w.w.orgs.SuspendMember(ctx, w.w.org, w.w.sender, "")
			return err
		}},
		{"left", "left", func(w errandWorld, _ string) error {
			return w.w.orgs.RemoveMember(ctx, w.w.org, w.w.sender, "")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newErrandWorld(t, "errandend"+c.name)
			page, e := w.picked()
			require.Equal(t, cowork.ErrandWaiting, w.state(e.ID), "control")
			require.NoError(t, c.end(w, page))
			assert.Equal(t, cowork.ErrandOver, w.state(e.ID))
			assert.Equal(t, []string{"waiting", "over " + c.why}, w.events(e.ID))
			_ = w.store.RestartErrand(ctx, w.bob, e, 0)
			assert.Equal(t, cowork.ErrandOver, w.state(e.ID), "nothing leaves over")
		})
	}
}

func TestCoworkErrands_ARowOutlivesItsPage(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandkept")
	page, e := w.picked()
	_, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil)
	require.NoError(t, err)
	require.NoError(t, w.store.PurgeNode(ctx, w.w.org, w.ada, page, true, nil))
	assert.Equal(t, cowork.ErrandOver, w.state(e.ID))
	_, err = w.store.Errand(ctx, w.ada, e.ID)
	require.ErrorIs(t, err, document.ErrUnknownErrand, "it is its owner's alone")
}

func TestCoworkErrands_OneThatWaitedAWeekIsStoppedUntilItsOwnerPresses(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandwait")
	page, e := w.picked()
	restart := func(run int) error { return w.store.RestartErrand(ctx, w.bob, e, run) }

	w.age(e.ID, "6 days 23 hours")
	require.NoError(t, restart(0))
	since := w.task(page).Errand.Since
	require.Equal(t, cowork.ErrandWaiting, w.state(e.ID))

	w.age(e.ID, "7 days")
	p := w.task(page)
	assert.Equal(t, cowork.ErrandStopped, p.Errand.State)
	assert.Equal(t, cowork.StageYours, p.Stage(w.bob))
	assert.True(t, p.Calls(w.bob))
	require.NoError(t, restart(1))
	assert.Equal(t, cowork.ErrandStopped, w.state(e.ID), "a run that is not its last")

	off := false
	_, err := w.w.orgs.UpdateOrg(ctx, w.w.org, org.Patch{Errands: &off})
	require.NoError(t, err)
	require.ErrorIs(t, restart(0), document.ErrErrandOff)
	off = true
	_, err = w.w.orgs.UpdateOrg(ctx, w.w.org, org.Patch{Errands: &off})
	require.NoError(t, err)

	require.NoError(t, restart(0))
	now := w.task(page).Errand
	assert.Equal(t, cowork.ErrandWaiting, now.State)
	assert.True(t, now.Since.After(since), "the 7 days begin again")
	assert.Equal(t, []string{"waiting", "stopped waited", "waiting"}, w.events(e.ID), "the audit has the stop and the press")
}

// TestCoworkErrands_ABegunTaskIsPickedForByItsAssigneeAlone holds the
// assignee's check where no take is made that would refuse another.
func TestCoworkErrands_ABegunTaskIsPickedForByItsAssigneeAlone(t *testing.T) {
	w := newErrandWorld(t, "errandbegun")
	page := w.give(w.ada, w.bob, nil)
	require.NoError(t, w.step(w.bob, page, document.TaskStep{Move: cowork.MoveTake}))
	require.Equal(t, cowork.StatusDoing, w.task(page).Task.Status)
	adas := declarePersonal(t, w.bots, w.w.owner, "Ada's").GRN
	require.ErrorIs(t, w.store.AssignErrand(context.Background(), w.w.org, w.ada, page, w.draft(page, adas)), cowork.ErrTaskParty)
	assert.Nil(t, w.task(page).Errand)
	require.NoError(t, w.assign(page, w.draft(page, w.scout)), "control")
}

func TestCoworkErrands_AFinishedTaskIsGivenToNoBot(t *testing.T) {
	w := newErrandWorld(t, "erranddone")
	page := w.give(w.bob, w.bob, nil)
	require.NoError(t, w.step(w.bob, page, document.TaskStep{Move: cowork.MoveFinish}))
	require.Equal(t, cowork.StatusDone, w.task(page).Task.Status)
	require.ErrorIs(t, w.assign(page, w.draft(page, w.scout)), cowork.ErrTaskMove)
	assert.Nil(t, w.task(page).Errand)
}

// TestCoworkErrands_ABotThatIsOffIsNotStartedAgain puts an errand of a
// bot that is off back to stopped, which no route does.
func TestCoworkErrands_ABotThatIsOffIsNotStartedAgain(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandoff")
	_, e := w.picked()
	_, err := w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, true)
	require.NoError(t, err)
	execSQL(t, w.w.pool, `UPDATE cowork_errands SET state = 'stopped', over_why = NULL WHERE owner_grn = $1 AND id = $2`, w.bob, e.ID)
	require.ErrorIs(t, w.store.RestartErrand(ctx, w.bob, e, 0), document.ErrErrandBotOff)
	assert.Equal(t, cowork.ErrandStopped, w.state(e.ID))
}

// TestCoworkErrands_APickWaitsForAnotherOfThePersons has the 50th errand
// made beside a pick, as one in another organization is, whose lock is
// another. The pick waits for it and is refused.
func TestCoworkErrands_APickWaitsForAnotherOfThePersons(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandrace")
	insert := `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name)
		SELECT $1, gen_random_uuid(), $2, gen_random_uuid(), $3, 'Scout' FROM generate_series(1, $4::int)`
	execSQL(t, w.w.pool, insert, w.bob, w.w.org.String(), w.scout.String(), 49)
	page := w.give(w.ada, w.bob, nil)
	d := w.draft(page, w.scout)
	tx, err := w.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM users WHERE grn = $1 FOR NO KEY UPDATE`, w.bob)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, insert, w.bob, w.w.org.String(), w.scout.String(), 1)
	require.NoError(t, err)
	picked := started(func() error { return w.assign(page, d) })
	select {
	case err := <-picked:
		t.Fatalf("the pick did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, tx.Commit(ctx))
	require.ErrorIs(t, <-picked, document.ErrErrands)
}

// TestCoworkErrands_APickTakesTheOrganizationBeforeThePerson holds the
// order a person's deletion takes the two in, so neither waits for the
// other in a ring.
func TestCoworkErrands_APickTakesTheOrganizationBeforeThePerson(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandorder")
	page := w.give(w.ada, w.bob, nil)
	d := w.draft(page, w.scout)
	tx, err := w.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, w.w.org.String())
	require.NoError(t, err)
	picked := started(func() error { return w.assign(page, d) })
	select {
	case err := <-picked:
		t.Fatalf("the pick did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	_, err = tx.Exec(ctx, `SELECT 1 FROM users WHERE grn = $1 FOR UPDATE NOWAIT`, w.bob)
	require.NoError(t, err, "the pick holds the person before the organization")
	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, <-picked)
}

func TestCoworkErrands_APersonHoldsFifty(t *testing.T) {
	w := newErrandWorld(t, "errandcap")
	page, e := w.picked()
	execSQL(t, w.w.pool, `INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name)
		SELECT $1, gen_random_uuid(), $2, gen_random_uuid(), $3, 'Scout' FROM generate_series(1, 49)`, w.bob, w.w.org.String(), w.scout.String())
	other := w.give(w.ada, w.bob, nil)
	require.ErrorIs(t, w.assign(other, w.draft(other, w.scout)), document.ErrErrands)
	d := w.draft(page, w.quill)
	d.Replaces = e.ID
	require.NoError(t, w.assign(page, d), "one in the place of another")
	require.NoError(t, w.store.ReleaseErrand(context.Background(), w.w.org, w.bob, page))
	require.NoError(t, w.assign(other, w.draft(other, w.scout)))
}

// TestCoworkErrands_APickBesideItsEndLeavesNoneLive picks a bot while
// it is switched off or its owner is suspended, and finds no errand
// live.
func TestCoworkErrands_APickBesideItsEndLeavesNoneLive(t *testing.T) {
	ctx := context.Background()
	w := newErrandWorld(t, "errandrace")
	for i := range 20 {
		page := w.give(w.ada, w.bob, nil)
		d := w.draft(page, w.scout)
		pick := started(func() error { return w.assign(page, d) })
		var end error
		if i%2 == 0 {
			_, end = w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, true)
		} else {
			_, end = w.w.orgs.SuspendMember(ctx, w.w.org, w.w.sender, "")
		}
		require.NoError(t, end)
		if err := <-pick; err != nil && i%2 == 0 {
			require.ErrorIs(t, err, document.ErrErrandBotOff)
		} else if err != nil {
			require.ErrorIs(t, err, cowork.ErrTaskParty)
		}
		assert.Nil(t, w.task(page).Errand)
		_, err := w.bots.SwitchPersonal(ctx, w.w.sender, w.scout, false)
		require.NoError(t, err)
		if i%2 == 1 {
			_, err = w.w.orgs.ResumeMember(ctx, w.w.org, w.w.sender, "")
			require.NoError(t, err)
		}
	}
}
