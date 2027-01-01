package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// botEnds are the ways a bot of an organization ends, each with the bot
// and what ends it.
var botEnds = map[string]func(t *testing.T, w taskWorld, name string) (string, func() error){
	"its registration ends": func(t *testing.T, w taskWorld, _ string) (string, func() error) {
		bot := w.bot(t)
		return bot.String(), func() error { return w.w.store.End(context.Background(), bot) }
	},
	"its declaration is deleted": func(t *testing.T, w taskWorld, name string) (string, func() error) {
		instance := instancesOf(t, w.w.pool, installConnector(t, w.w), 1)[0]
		return declareClusterBot(t, w.w, instance, name).String(), func() error {
			_, err := botpg.New(w.w.pool, keySpace(t, w.w.pool)).Tombstone(context.Background(), instance, name)
			return err
		}
	},
	"its cluster is deleted": func(t *testing.T, w taskWorld, name string) (string, func() error) {
		instance := instancesOf(t, w.w.pool, installConnector(t, w.w), 1)[0]
		return declareClusterBot(t, w.w, instance, name).String(), func() error {
			return apppg.New(w.w.pool).DeleteInstance(context.Background(), instance)
		}
	},
	"the connector is taken out": func(t *testing.T, w taskWorld, name string) (string, func() error) {
		connector := installConnector(t, w.w)
		instance := instancesOf(t, w.w.pool, connector, 1)[0]
		return declareClusterBot(t, w.w, instance, name).String(), func() error {
			_, err := apppg.New(w.w.pool).DeleteInstallation(context.Background(), connector.GRN, app.EndedByItsOrganization)
			return err
		}
	},
}

func (w taskWorld) sharesOf(who string) int {
	w.t.Helper()
	return countRows(w.t, w.w.pool, `SELECT count(*) FROM cowork_shares WHERE recipient_grn = $1`, who)
}

// TestCoworkShares_ABotThatEndsWhileItIsSharedAPageIsLeftNothing holds
// that no share outlives its bot: the end of a bot waits for a share
// being made, with no row of the bot or the policy feed taken, and takes
// it back.
func TestCoworkShares_ABotThatEndsWhileItIsSharedAPageIsLeftNothing(t *testing.T) {
	i := 0
	for name, make := range botEnds {
		i++
		slug := fmt.Sprintf("botend%d", i)
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			w := newTaskWorld(t, slug)
			bot, end := make(t, w, "decl-"+slug)
			id := w.make(t, "Secret", "", "x\n").ID
			sharing, err := w.w.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = sharing.Rollback(ctx) }()
			_, err = sharing.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.w.org.String())
			require.NoError(t, err)
			ended := started(end)
			(&accessFeed{t: t, pool: w.w.pool}).waiting(sharing)
			_, err = sharing.Exec(ctx, `SELECT policy_outbox_mark('Iam::Bot', $1::text)`, bot)
			require.NoError(t, err)
			_, err = sharing.Exec(ctx, `SELECT 1 FROM registered_bots WHERE grn = $1 FOR UPDATE NOWAIT`, bot)
			require.NoError(t, err, "the bot is not held")
			_, err = sharing.Exec(ctx, `SELECT 1 FROM instances WHERE org_grn = $1 FOR UPDATE NOWAIT`, w.w.org.String())
			require.NoError(t, err, "nor its cluster")
			_, err = sharing.Exec(ctx, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $3)`, id, bot, w.ada)
			require.NoError(t, err)
			require.NoError(t, sharing.Commit(ctx))
			require.NoError(t, <-ended)
			assert.Zero(t, w.sharesOf(bot))
		})
	}
}

// TestCoworkShares_ABotEndedByAnyStatementIsLeftNothing holds that the
// database keeps that for a statement that takes no lock itself: it
// waits for the share being made before it looks for any.
func TestCoworkShares_ABotEndedByAnyStatementIsLeftNothing(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "botendrow")
	bot := w.bot(t).String()
	id := w.make(t, "Secret", "", "x\n").ID
	sharing, err := w.w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = sharing.Rollback(ctx) }()
	_, err = sharing.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, w.w.org.String())
	require.NoError(t, err)
	_, err = sharing.Exec(ctx, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'edit', $3)`, id, bot, w.ada)
	require.NoError(t, err)
	ended := started(func() error {
		_, err := w.w.pool.Exec(ctx, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, bot)
		return err
	})
	select {
	case err := <-ended:
		t.Fatalf("it did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, sharing.Commit(ctx))
	require.NoError(t, <-ended)
	assert.Zero(t, w.sharesOf(bot))
}

func started(do func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- do() }()
	return done
}

// TestCoworkShares_APageIsSharedWithNoBotThatEndedMeanwhile holds the
// other order: a share that waited for the end of its bot is refused, in
// a list and in a task, and one declared again of the same ID starts
// with nothing.
func TestCoworkShares_APageIsSharedWithNoBotThatEndedMeanwhile(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "botended")
	bot := placeClusterBot(t, w.w, "decl-botended").String()
	id := w.make(t, "Secret", "", "x\n").ID
	set := func(ended bool) string {
		if ended {
			return `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = 'decl-botended'`
		}
		return `UPDATE bot_declarations SET tombstoned = false, object = '{}'::jsonb WHERE id = 'decl-botended'`
	}
	drafts := []document.ShareDraft{{Recipient: bot, Role: document.RoleEdit}}
	for name, c := range map[string]struct {
		share   func(given document.Given) error
		refused error
	}{
		"a list": {func(document.Given) error {
			_, err := w.store.SetShares(ctx, w.w.org, w.ada, id, drafts, nil)
			return err
		}, document.ErrRecipient},
		"a task given": {func(given document.Given) error {
			_, err := w.store.AssignPage(ctx, w.w.org, w.ada, id, 0, assigneeOf(bot), given)
			return err
		}, document.ErrTaskOrg},
		"a task at the top": {func(document.Given) error {
			_, err := w.store.MakeTask(ctx, w.w.org, w.ada, document.TaskDraft{
				Page: document.NodeDraft{Title: "Top"}, Assignee: bot, RequestedBy: w.ada,
				Listed: append([]document.ShareDraft{{Recipient: w.ada, Role: document.RoleManage}}, drafts...),
			})
			return err
		}, document.ErrTaskOrg},
	} {
		given := document.Given{Shares: drafts, Reach: w.reach(id)}
		ending, err := w.w.pool.Begin(ctx)
		require.NoError(t, err)
		_, err = ending.Exec(ctx, set(true))
		require.NoError(t, err)
		shared := started(func() error { return c.share(given) })
		(&accessFeed{t: t, pool: w.w.pool}).waiting(ending)
		require.NoError(t, ending.Commit(ctx))
		require.ErrorIs(t, <-shared, c.refused, name)
		execSQL(t, w.w.pool, set(false))
		assert.Zero(t, w.sharesOf(bot), name)

		given.Reach = w.reach(id)
		require.NoError(t, c.share(given), "control: %s with the bot declared again", name)
		assert.Positive(t, w.sharesOf(bot), name)
		execSQL(t, w.w.pool, `DELETE FROM cowork_shares WHERE recipient_grn = $1`, bot)
		execSQL(t, w.w.pool, `UPDATE cowork_nodes SET listed_only = false WHERE org_grn = $1`, w.w.org.String())
	}
}

// TestCoworkShares_AListIsKeptAgainOnceTheClusterOfItsBotIsGone holds
// that a list read back after its bot's cluster was deleted is one that
// can be written.
func TestCoworkShares_AListIsKeptAgainOnceTheClusterOfItsBotIsGone(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "clustergone")
	clusters := instancesOf(t, w.w.pool, installConnector(t, w.w), 2)
	bot := declareClusterBot(t, w.w, clusters[0], "decl-clustergone").String()
	apart := declareClusterBot(t, w.w, clusters[1], "decl-stays").String()
	id, listed := w.make(t, "Secret", "", "x\n").ID, true
	out, err := w.store.SetShares(ctx, w.w.org, w.ada, id, []document.ShareDraft{
		{Recipient: w.ada, Role: document.RoleManage}, {Recipient: bot, Role: document.RoleEdit}, {Recipient: apart, Role: document.RoleView}}, &listed)
	require.NoError(t, err)
	require.Len(t, out.Shares, 3)
	require.NoError(t, apppg.New(w.w.pool).DeleteInstance(ctx, clusters[0]))
	out, err = w.store.Sharing(ctx, w.w.org, id)
	require.NoError(t, err)
	var again []document.ShareDraft
	for _, s := range out.Shares {
		again = append(again, document.ShareDraft{Recipient: s.Recipient, Role: s.Role})
	}
	assert.Len(t, again, 2, "a bot on another cluster keeps its share")
	_, err = w.store.SetShares(ctx, w.w.org, w.ada, id, again, &listed)
	require.NoError(t, err)
}

// TestCoworkTasks_ATaskWakesNobodyWhateverItsTime holds garam ADR-0377
// decision 12: a page with an assignee is no meeting, by whichever write
// it came to have one, and one without is the meeting it was.
func TestCoworkTasks_ATaskWakesNobodyWhateverItsTime(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskwake")
	bot := w.bot(t).String()
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	meets := func() document.Properties {
		return document.Properties{"when": whenOf(t, later), "attendees": attendeesOf(t, bot)}
	}
	wakes := func(id string) int {
		return countRows(t, w.w.pool, `SELECT count(*) FROM cowork_wakes WHERE node_id = $1`, id)
	}
	create := func(props document.Properties) string {
		n, err := w.store.CreateNode(ctx, w.w.org, w.ada, document.NodeDraft{Title: "Standup", Properties: props})
		require.NoError(t, err)
		return n.ID
	}
	born := meets()
	maps.Copy(born, assigneeOf(bot))
	assert.Zero(t, wakes(create(born)), "made a task")

	none := map[string]json.RawMessage{"assignee": json.RawMessage("null")}
	set := func(id string, patch map[string]json.RawMessage) error {
		_, err := w.store.SetProperties(ctx, w.w.org, w.ada, id, 0, patch)
		return err
	}
	for name, give := range map[string]func(id string) error{
		"moved": func(id string) error { return w.step2(w.ada, id, bot) },
		"set":   func(id string) error { return set(id, assigneeOf(bot)) },
	} {
		id := create(meets())
		require.Equal(t, 1, wakes(id), "control: a meeting wakes whom it names")
		require.NoError(t, give(id), name)
		assert.Zero(t, wakes(id), name)
		require.NoError(t, set(id, map[string]json.RawMessage{"when": whenOf(t, later.Add(time.Hour))}))
		assert.Zero(t, wakes(id), "%s, and its time changed", name)
		require.NoError(t, set(id, none))
		assert.Equal(t, 1, wakes(id), "%s, and taken off again", name)
	}
}

// TestCoworkTasks_ARevertGivesTheTaskBackWithItsPage holds that whoever
// a revert or a take-back makes the assignee again is given the page as
// one a move names is, by an answer the caller was asked for.
func TestCoworkTasks_ARevertGivesTheTaskBackWithItsPage(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskback")
	for name, back := range map[string]func(id string, under bool, g document.Grant) error{
		"revert": func(id string, under bool, g document.Grant) error {
			_, err := w.store.Revert(ctx, w.w.org, w.ada, id, "", document.Revert{Version: 1, Under: under, Grant: g})
			return err
		},
		"take back": func(id string, _ bool, g document.Grant) error {
			_, _, err := w.store.TakeBack(ctx, w.w.org, w.ada, id, "", document.TakeBack{Principal: w.ada, Since: 1, Grant: g})
			return err
		},
	} {
		n, err := w.store.CreateNode(ctx, w.w.org, w.ada, document.NodeDraft{Title: "Ship", Parent: w.page.ID, Properties: document.Properties(assigneeOf(w.bob))})
		require.NoError(t, err)
		require.NoError(t, w.step(w.ada, n.ID, document.TaskStep{Move: cowork.MoveAssign, To: w.ada}))
		before := w.sharesOf(w.bob)

		g := w.grant(t, n.ID, false)
		var unasked *document.UnaskedError
		require.ErrorAs(t, back(n.ID, false, g), &unasked, name)
		assert.Equal(t, map[string]string{n.ID: w.bob}, unasked.To)
		assert.Equal(t, w.ada, w.task(n.ID).Task.Assignee, "nothing changed")

		give := document.GivenBack{To: w.bob, Given: document.Given{Shares: []document.ShareDraft{{Recipient: w.bob, Role: document.RoleEdit}}, Reach: "before"}}
		g.Tasks = map[string]document.GivenBack{n.ID: give}
		require.ErrorIs(t, back(n.ID, false, g), document.ErrGrant, "who reaches the page changed since")
		give.Reach = w.reach(n.ID)
		g.Tasks[n.ID] = give
		require.NoError(t, back(n.ID, false, g), name)
		assert.Equal(t, w.bob, w.task(n.ID).Task.Assignee)
		assert.Equal(t, before+1, w.sharesOf(w.bob), name)
	}

	// A revert of a tree is asked about every page of it at once.
	top := w.make(t, "Top", "", "x\n")
	var made []string
	for range 2 {
		n, err := w.store.CreateNode(ctx, w.w.org, w.ada, document.NodeDraft{Title: "Low", Parent: top.ID, Properties: document.Properties(assigneeOf(w.bob))})
		require.NoError(t, err)
		made = append(made, n.ID)
	}
	at := time.Now()
	time.Sleep(10 * time.Millisecond)
	for _, id := range made {
		require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveAssign, To: w.ada}))
	}
	_, err := w.store.Revert(ctx, w.w.org, w.ada, top.ID, "", document.Revert{At: at, Under: true, Grant: w.grant(t, top.ID, true)})
	var unasked *document.UnaskedError
	require.ErrorAs(t, err, &unasked)
	assert.ElementsMatch(t, made, slices.Collect(maps.Keys(unasked.To)))
}

// TestCoworkTasks_AStatusSetWithANewAssigneeStandsAfterTheAssign holds
// the order of the two moves one write makes.
func TestCoworkTasks_AStatusSetWithANewAssigneeStandsAfterTheAssign(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskboth")
	id := w.give(w.ada, w.bob, nil)
	patch := assigneeOf(w.ada)
	patch["status"] = json.RawMessage(`"doing"`)
	_, err := w.store.SetProperties(ctx, w.w.org, w.ada, id, 0, patch)
	require.NoError(t, err)
	p := w.task(id)
	assert.Equal(t, cowork.StatusDoing, p.Task.Status)
	assert.Equal(t, cowork.StatusDoing, p.Last.Status)
	moves, err := w.store.Moves(ctx, w.w.org, id, "", 10)
	require.NoError(t, err)
	require.Len(t, moves, 3)
	assert.Equal(t, []string{w.ada, ""}, []string{moves[1].To, moves[0].To}, "given on, and then begun")
	assert.Equal(t, cowork.StatusPlanned, moves[1].Status)

	_, err = w.store.SetProperties(ctx, w.w.org, w.ada, id, 0, assigneeOf(w.bob))
	require.NoError(t, err)
	assert.Equal(t, cowork.StatusPlanned, w.task(id).Task.Status, "control: an assignee alone has not begun")
}

// TestCoworkTasks_OneSealedBeforeTheIndexComesIntoIt holds that a task
// migration 000187 could not read is in its people's Inbox after the
// next pass of the sealing, or a change of its body before that.
func TestCoworkTasks_OneSealedBeforeTheIndexComesIntoIt(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "taskunread")
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	unread := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			execSQL(t, w.w.pool, `DELETE FROM cowork_tasks WHERE node_id = $1`, id)
			execSQL(t, w.w.pool, `DELETE FROM cowork_task_moves WHERE node_id = $1`, id)
			execSQL(t, w.w.pool, `INSERT INTO cowork_tasks_unread VALUES ($1) ON CONFLICT DO NOTHING`, id)
		}
	}
	edited, open, done := w.give(w.ada, w.bob, nil), w.give(w.ada, w.bob, nil), w.give(w.ada, w.bob, nil)
	trashed, plain := w.give(w.ada, w.bob, nil), w.make(t, "Plain", "", "x\n").ID
	require.NoError(t, w.step(w.bob, done, document.TaskStep{Move: cowork.MoveFinish}))
	_, err := w.store.SetProperties(ctx, w.w.org, w.ada, open, 0, map[string]json.RawMessage{"when": whenOf(t, later)})
	require.NoError(t, err)
	_, err = w.store.TrashNode(ctx, w.w.org, w.ada, trashed, nil)
	require.NoError(t, err)
	execSQL(t, w.w.pool, `UPDATE cowork_nodes SET changed_at = '2026-01-02T03:04:05Z' WHERE id = ANY($1)`, []string{open, done})
	unread(edited, open, done, trashed, plain)
	require.Empty(t, w.named(w.bob, false))

	n := w.read(t, edited)
	_, err = w.store.ChangeNode(ctx, w.w.org, w.ada, edited, document.NodeChange{Body: text("two\n"), Version: n.Version})
	require.NoError(t, err)
	assert.Equal(t, []string{edited}, w.named(w.bob, false), "a change of the body alone takes it in")

	once, cancel := context.WithCancel(ctx)
	w.store.RunSealing(once, time.Hour, false, func(map[string]int64) { cancel() })
	assert.ElementsMatch(t, []string{edited, open}, w.named(w.bob, false))
	assert.ElementsMatch(t, []string{edited, open}, w.named(w.ada, false), "and into the Inbox of whoever gave it")
	assert.Equal(t, []string{done}, w.named(w.bob, true))
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_tasks_unread u JOIN cowork_nodes n ON n.id = u.node_id WHERE n.org_grn = $1`, w.w.org.String()))
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_tasks WHERE node_id = $1`, plain))
	assert.Equal(t, 2, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_tasks WHERE node_id = ANY($1) AND moved_at = '2026-01-02T03:04:05Z'`, []string{open, done}))
	assert.Equal(t, 1, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_tasks WHERE done_at = '2026-01-02T03:04:05Z'`), "it was done when its page last changed")
	_, err = w.store.RestoreNode(ctx, w.w.org, w.ada, trashed, document.NodeRestore{})
	require.NoError(t, err)
	assert.Contains(t, w.named(w.bob, false), trashed, "one in the trash is back in the Inbox with its page")
}

// TestCoworkTasks_ATasksPageInTheTrashIsInNoInbox follows a task's page
// into the trash, out of it and to its end, by itself and with the page
// above it.
func TestCoworkTasks_ATasksPageInTheTrashIsInNoInbox(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "tasktrash")
	kept := w.give(w.ada, w.bob, nil)
	id := w.give(w.ada, w.bob, which)
	question := w.asked(id)[0].ID
	rows := func(table string) int {
		return countRows(t, w.w.pool, `SELECT count(*) FROM `+table+` WHERE node_id = $1`, id)
	}
	for _, page := range []string{id, w.page.ID} {
		require.Contains(t, w.named(w.bob, false), id)
		_, err := w.store.TrashNode(ctx, w.w.org, w.ada, page, nil)
		require.NoError(t, err)
		assert.NotContains(t, w.named(w.bob, false), id)
		assert.NotContains(t, w.named(w.ada, false), id)
		out, err := w.store.Tasks(ctx, w.w.org, w.bob, []string{id})
		require.NoError(t, err)
		assert.Empty(t, out)
		_, err = w.store.AnswerQuestion(ctx, w.w.org, w.bob, id, question, new(int), "")
		require.Error(t, err, "nothing is answered in the trash")
		err = w.store.MoveTask(ctx, w.w.org, w.bob, id, document.TaskStep{Move: cowork.MoveTake})
		require.ErrorIs(t, err, document.ErrTrashed)

		_, err = w.store.RestoreNode(ctx, w.w.org, w.ada, page, document.NodeRestore{})
		require.NoError(t, err)
		assert.True(t, w.task(id).Asks(w.bob), "its question is open again")
	}
	_, err := w.store.TrashNode(ctx, w.w.org, w.ada, id, nil)
	require.NoError(t, err)
	require.Positive(t, rows("cowork_task_moves"))
	require.NoError(t, w.store.PurgeNode(ctx, w.w.org, w.ada, id, true, nil))
	for _, table := range []string{"cowork_tasks", "cowork_task_people", "cowork_task_moves", "cowork_questions", "cowork_answers", "cowork_shares"} {
		assert.Zero(t, rows(table), table)
	}
	assert.Equal(t, []string{kept}, w.named(w.bob, false))
}

// TestCoworkTasks_ASuspendedMembersInboxIsShutAndTheirTasksStay holds
// that a suspension leaves the tasks as they are: the member is given
// none and reads none, and finds them where they were after it.
func TestCoworkTasks_ASuspendedMembersInboxIsShutAndTheirTasksStay(t *testing.T) {
	ctx := context.Background()
	w := newTaskWorld(t, "tasksuspend")
	id := w.give(w.ada, w.bob, nil)
	party := func() bool {
		_, ok, err := w.store.Party(ctx, w.w.org, w.bob)
		require.NoError(t, err)
		return ok
	}
	require.True(t, party())
	_, err := w.w.orgs.SuspendMember(ctx, w.w.org, w.w.sender, "")
	require.NoError(t, err)
	assert.False(t, party(), "no task goes to them")
	assert.Empty(t, w.named(w.bob, false))
	assert.Equal(t, []string{id}, w.named(w.ada, false), "whoever gave it has it still")
	assert.Equal(t, w.bob, w.task(id).Task.Assignee)

	require.NoError(t, w.step(w.ada, id, document.TaskStep{Move: cowork.MoveAssign, To: w.ada}))
	_, err = w.revert(t, w.ada, id, document.Revert{Version: 1})
	require.NoError(t, err)
	assert.Equal(t, w.ada, w.task(id).Task.Assignee, "a revert gives it back to nobody suspended")

	_, err = w.w.orgs.ResumeMember(ctx, w.w.org, w.w.sender, "")
	require.NoError(t, err)
	other := w.give(w.ada, w.bob, nil)
	assert.Equal(t, []string{other}, w.named(w.bob, false))
}

// TestCoworkTasks_WritesBesideWhoeverLeavesMeetNoDeadlock gives, moves
// and reverts tasks and comments on them while members leave, bots end and at last the
// organization goes, and finds no deadlock and nothing shared with
// anybody gone.
func TestCoworkTasks_WritesBesideWhoeverLeavesMeetNoDeadlock(t *testing.T) {
	ctx := context.Background()
	l, seen := newLockWorld(t, "taskleave")
	w := taskWorld{liveWorld: l, t: t, ada: l.w.owner.String(), bob: l.w.sender.String()}
	eve := grnOf("user", "taskleave-eve")
	require.NoError(t, w.w.users.Create(ctx, user.New(eve, "Eve")))
	var mu sync.Mutex
	bot := w.bot(t)
	bots := []grn.GRN{bot}
	latest := func() string {
		mu.Lock()
		defer mu.Unlock()
		return bot.String()
	}
	var tasks []string
	for range 4 {
		tasks = append(tasks, w.give(w.ada, w.bob, which))
	}
	one := func() string { return tasks[rand.IntN(len(tasks))] }
	to := func() string { return []string{w.bob, eve.String(), latest()}[rand.IntN(3)] }
	given := func(id, who string) (document.Given, error) {
		reach, err := w.store.Reach(ctx, w.w.org, id)
		return document.Given{Shares: []document.ShareDraft{{Recipient: who, Role: document.RoleEdit}}, Reach: reach}, err
	}
	acts := map[string]func() error{
		"give": func() error {
			who, id := to(), one()
			g, err := given(id, who)
			if err != nil {
				return err
			}
			_, err = w.store.AssignPage(ctx, w.w.org, w.ada, id, 0, assigneeOf(who), g)
			return err
		},
		"make": func() error {
			who := to()
			g, err := given(w.page.ID, who)
			if err != nil {
				return err
			}
			_, err = w.store.MakeTask(ctx, w.w.org, w.ada, document.TaskDraft{
				Page: document.NodeDraft{Title: "New", Parent: w.page.ID, Given: g}, Assignee: who, RequestedBy: w.ada, Ask: which,
			})
			return err
		},
		"set": func() error {
			status := []string{`"doing"`, `"review"`, `"done"`, `"planned"`}[rand.IntN(4)]
			_, err := w.store.SetProperties(ctx, w.w.org, w.ada, one(), 0, map[string]json.RawMessage{"status": json.RawMessage(status)})
			return err
		},
		"comment": func() error {
			on, who := onPage(w.w.org, one()), to()
			reads := document.CommentTelling{Readers: map[string]bool{w.ada: true, w.bob: true, who: true}}
			first, err := w.store.Comment(ctx, on, w.ada, document.CommentDraft{Body: "see [@Who](person:" + who + ")"}, reads)
			if err != nil {
				return err
			}
			reply, err := w.store.Comment(ctx, on, w.bob, document.CommentDraft{Thread: first.ID, Body: "seen"}, reads)
			if err != nil {
				return err
			}
			if err := w.store.DeleteComment(ctx, on, w.bob, reply.ID, false); err != nil {
				return err
			}
			return w.store.DeleteComment(ctx, on, w.ada, first.ID, true)
		},
		"a member leaves": func() error {
			if err := w.w.orgs.AddMember(ctx, org.NewMembership(w.w.org, eve, org.RoleMember)); err != nil {
				return err
			}
			time.Sleep(5 * time.Millisecond)
			return w.w.orgs.RemoveMember(ctx, w.w.org, eve, "")
		},
		"a bot ends": func() error {
			b, err := w.w.store.Request(ctx, w.w.org, w.w.owner, registration.Offer{
				Name: fmt.Sprintf("B%d", rand.IntN(1_000_000)), Soul: offer.Soul, Isolation: offer.Isolation})
			if err != nil {
				return err
			}
			if _, err := w.w.store.Approve(ctx, b.GRN, b.SoulVersion); err != nil {
				return err
			}
			mu.Lock()
			was := bot
			bot, bots = b.GRN, append(bots, b.GRN)
			mu.Unlock()
			return w.w.store.End(ctx, was)
		},
	}
	run := func(names []string, until time.Time) map[string]int {
		var all sync.WaitGroup
		done := map[string]int{}
		for _, name := range names {
			for range 2 - len(name)/len("a bot ends") {
				all.Go(func() {
					for time.Now().Before(until) {
						err := acts[name]()
						if err == nil {
							mu.Lock()
							done[name]++
							mu.Unlock()
							continue
						}
						if k := errorx.KindOf(err); !assert.Contains(t, []errorx.Kind{
							errorx.KindAborted, errorx.KindFailedPrecondition, errorx.KindInvalidArgument, errorx.KindNotFound,
						}, k, "%s: %v", name, err) {
							return
						}
					}
				})
			}
		}
		all.Wait()
		return done
	}
	// A person keeps a bounded number of registrations, so the bots stop
	// ending before the writes do.
	names := slices.Collect(maps.Keys(acts))
	done := run(names, time.Now().Add(lockLoad(t)))
	t.Logf("done: %v", done)
	for _, name := range names {
		assert.Positive(t, done[name], "%s was never done", name)
	}
	assert.Zero(t, seen.seen.Load(), "deadlocks")
	assert.Zero(t, w.sharesOf(eve.String()))
	for _, b := range bots {
		if b != bot {
			assert.Zero(t, w.sharesOf(b.String()))
		}
	}

	writes := started(func() error { run([]string{"give", "make", "set", "comment"}, time.Now().Add(time.Second)); return nil })
	time.Sleep(200 * time.Millisecond)
	require.NoError(t, deleteOrg(ctx, w.w.orgs, w.w.org))
	require.NoError(t, <-writes)
	assert.Zero(t, seen.seen.Load(), "deadlocks")
	assert.Zero(t, countRows(t, w.w.pool, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1`, w.w.org.String()))
}
