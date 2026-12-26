package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// seatTaskWorld is an organization whose seats are given tasks.
type seatTaskWorld struct {
	taskWorld
	seatWorld
}

func newSeatTaskWorld(t *testing.T, name string) seatTaskWorld {
	t.Helper()
	w := seatTaskWorld{taskWorld: newTaskWorld(t, name)}
	w.seatWorld = seatWorld{registrationWorld: w.w, seats: seatpg.New(w.w.pool, keySpace(t, w.w.pool)), admin: grnOf("user", name+"-admin")}
	require.NoError(t, w.w.users.Create(t.Context(), user.New(w.admin, "Cho")))
	require.NoError(t, w.w.orgs.AddMember(t.Context(), org.NewMembership(w.w.org, w.admin, org.RoleOwner)))
	return w
}

// to is the task given to who under the page, with the seat as it was
// when that was asked.
func (w seatTaskWorld) to(who string, given document.Given) (document.Node, error) {
	given.Reach = w.reach(w.page.ID)
	return w.taskWorld.store.MakeTask(context.Background(), w.w.org, w.ada, document.TaskDraft{
		Page:     document.NodeDraft{Title: "Ship", Parent: w.page.ID, Body: text("one\n"), Given: given},
		Assignee: who, RequestedBy: w.ada,
	})
}

func (w seatTaskWorld) assignee(id string) string { return w.task(id).Task.Assignee }

// TestBotSeatTasks_AnEmptySeatIsNamedAndAFilledOneIsItsBot holds ADR-0393
// decision 8 in every write that gives a task: an empty seat has it at
// its address, a filled one's bot has it, and one that was filled since
// the seat was asked about is asked about again.
func TestBotSeatTasks_AnEmptySeatIsNamedAndAFilledOneIsItsBot(t *testing.T) {
	ctx := t.Context()
	w := newSeatTaskWorld(t, "seattask")
	made := w.seatWorld.make(t)
	address := made.GRN.String()
	pages, of := w.taskWorld.store, w.w.org
	empty := document.Given{Seat: address}

	waits, err := w.to(address, empty)
	require.NoError(t, err)
	assert.Equal(t, address, w.assignee(waits.ID))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM cowork_shares WHERE node_id = $1`, waits.ID), "its page is shared with nobody")
	names, err := pages.Names(ctx, []string{address})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{address: seatTerms.Name}, names)
	party, ok, err := pages.Party(ctx, of, address)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, document.Party{Seat: made.GRN, Bot: true}, party)

	bot := w.fill(t, w.seatWorld.ask(t, made, w.owner), w.owner).Bot
	_, err = w.to(address, empty)
	require.ErrorIs(t, err, document.ErrGrant, "a bot came since")
	filled := document.Given{Seat: address, Bot: bot.String()}

	task, err := w.to(address, filled)
	require.NoError(t, err)
	assert.Equal(t, bot.String(), w.assignee(task.ID))
	require.NoError(t, w.step(w.ada, waits.ID, document.TaskStep{Move: cowork.MoveAssign, To: address, Given: filled}))
	assert.Equal(t, bot.String(), w.assignee(waits.ID))
	child, err := pages.CreateNode(ctx, of, w.ada, document.NodeDraft{
		Title: "Under", Kind: document.NodePage, Parent: w.page.ID, Properties: document.Properties(assigneeOf(address)), Given: filled,
	})
	require.NoError(t, err)
	assert.Equal(t, bot.String(), w.assignee(child.ID))
	plain := w.taskWorld.make(t, "Plain", w.page.ID, "x\n")
	_, err = pages.AssignPage(ctx, of, w.ada, plain.ID, plain.Version, assigneeOf(address), filled)
	require.NoError(t, err)
	assert.Equal(t, bot.String(), w.assignee(plain.ID))
	old := w.taskWorld.make(t, "Old", w.page.ID, "x\n")
	_, err = pages.ChangeLegacy(ctx, of, w.ada, old.ID, document.LegacyChange{Patch: assigneeOf(address), Version: old.Version, Given: filled})
	require.NoError(t, err)
	assert.Equal(t, bot.String(), w.assignee(old.ID))

	require.NoError(t, w.seats.Remove(ctx, of, made.GRN, w.admin, bot))
	_, err = w.to(address, filled)
	require.ErrorIs(t, err, document.ErrGrant, "the bot left since")
	require.NoError(t, w.seats.Delete(ctx, of, made.GRN, w.admin, 1, grn.GRN{}))
	_, ok, err = pages.Party(ctx, of, address)
	require.NoError(t, err)
	assert.False(t, ok)
	applied, err := w.seats.ApplyNew(ctx, of, w.sender, seatTerms)
	require.NoError(t, err)
	_, ok, err = pages.Party(ctx, of, applied.Seat.String())
	require.NoError(t, err)
	assert.False(t, ok, "an application is no seat yet")
}

// TestBotSeatTasks_ARevertGivesASeatsTaskToTheBotInIt takes a page back
// to when an empty seat had its task.
func TestBotSeatTasks_ARevertGivesASeatsTaskToTheBotInIt(t *testing.T) {
	ctx := t.Context()
	w := newSeatTaskWorld(t, "seattaskback")
	made := w.seatWorld.make(t)
	address := made.GRN.String()
	n, err := w.to(address, document.Given{Seat: address})
	require.NoError(t, err)
	back := func(to string, given document.Given) error {
		require.NoError(t, w.step(w.ada, n.ID, document.TaskStep{Move: cowork.MoveAssign, To: w.bob}))
		grant := w.grant(t, n.ID, false)
		grant.Tasks = map[string]document.GivenBack{n.ID: {To: to, Given: given}}
		_, err := w.taskWorld.store.Revert(ctx, w.w.org, w.ada, n.ID, "", document.Revert{Version: 1, Grant: grant})
		return err
	}
	require.NoError(t, back(address, document.Given{Seat: address}))
	assert.Equal(t, address, w.assignee(n.ID))

	bot := w.fill(t, w.seatWorld.ask(t, made, w.owner), w.owner).Bot.String()
	var unasked *document.UnaskedError
	require.ErrorAs(t, back(address, document.Given{Seat: address}), &unasked)
	assert.Equal(t, map[string]string{n.ID: bot}, unasked.To)
	require.NoError(t, back(bot, document.Given{}))
	assert.Equal(t, bot, w.assignee(n.ID))
}

// TestBotSeatTasks_AreDueWhereABotComesOrTheSeatGoes holds whose tasks a
// process takes, that it alone has them, and that what it did of another
// bot's is not done twice.
func TestBotSeatTasks_AreDueWhereABotComesOrTheSeatGoes(t *testing.T) {
	ctx := t.Context()
	w := newSeatTaskWorld(t, "seattaskdue")
	made := w.seatWorld.make(t)
	address := made.GRN.String()
	take := func() *seat.Tasks {
		t.Helper()
		due, err := w.seats.TakeTasks(ctx)
		require.NoError(t, err)
		return due
	}
	again := func() { execSQL(t, w.w.pool, `UPDATE bot_seat_task_moves SET due_at = now()`) }
	require.Nil(t, take())

	first := w.fill(t, w.seatWorld.ask(t, made, w.owner), w.owner).Bot
	due := take()
	require.NotNil(t, due)
	assert.Equal(t, []any{made.GRN, w.w.org, first, w.admin, []string{address}}, []any{due.Seat, due.Organization, due.To, due.By, due.Of})
	require.Nil(t, take(), "it is held")
	const page, pageB = "00000000-0000-0000-0000-00000000000a", "00000000-0000-0000-0000-00000000000b"
	stopped := *due
	require.NoError(t, w.seats.TaskPast(ctx, due, seat.Past{Page: page}))
	again()
	due = take()
	assert.Equal(t, page, due.After, "another goes on from there")
	require.ErrorIs(t, w.seats.TaskPast(ctx, &stopped, seat.Past{Page: page, Giver: w.sender}), seat.ErrChanged, "and what had them no more")
	require.ErrorIs(t, w.seats.TaskLeaving(ctx, &stopped, page, w.sender), seat.ErrChanged)
	require.NoError(t, w.seats.TasksMoved(ctx, &stopped))
	assert.Equal(t, 1, w.count(t, `SELECT count(*) FROM bot_seat_task_moves`))

	require.NoError(t, w.seats.Remove(ctx, w.w.org, made.GRN, w.admin, first))
	require.ErrorIs(t, w.seats.TaskPast(ctx, due, seat.Past{Page: pageB}), seat.ErrChanged, "the bot left")
	require.Nil(t, take())

	second := w.fill(t, w.seatWorld.ask(t, made, w.sender), w.sender).Bot
	due = take()
	require.NotNil(t, due)
	assert.Equal(t, second, due.To)
	assert.Equal(t, []string{first.String(), address}, due.Of)
	assert.ElementsMatch(t, []string{first.String(), second.String()}, w.kept(t, made.GRN).Bots)

	require.NoError(t, w.seats.Delete(ctx, w.w.org, made.GRN, w.admin, 1, second))
	due = take()
	require.NotNil(t, due)
	assert.True(t, due.To.IsZero())
	assert.Equal(t, w.admin, due.By)
	assert.ElementsMatch(t, []string{first.String(), second.String(), address}, due.Of)
	const pageC, pageD = "00000000-0000-0000-0000-00000000000c", "00000000-0000-0000-0000-00000000000d"
	for _, past := range []seat.Past{
		{Page: page, Giver: w.sender}, {Page: pageB, Giver: second}, {Page: pageC, Again: true}, {Page: pageD, Giver: w.owner},
	} {
		require.NoError(t, w.seats.TaskPast(ctx, due, past))
	}
	told := func(who grn.GRN) (out []string) {
		t.Helper()
		all, err := w.registrationWorld.store.Replies(ctx, who, listfilter.Filter{})
		require.NoError(t, err)
		for _, m := range all {
			assert.Equal(t, made.GRN, m.Bot)
			out = append(out, m.Body)
		}
		return out
	}
	assert.Empty(t, told(w.sender), "until every page was passed")
	require.NoError(t, w.seats.TasksMoved(ctx, due))
	assert.Equal(t, []string{due.Told([]string{page, pageB})}, told(w.sender), "one message, for theirs and their bot's")
	assert.Equal(t, []string{due.Told([]string{pageD})}, told(w.owner))
	require.Nil(t, take(), "what failed is for later")
	again()
	due = take()
	require.NotNil(t, due)
	assert.Equal(t, []any{true, []string{pageC}}, []any{due.Walked, due.Again})
	require.NoError(t, w.seats.TaskPast(ctx, due, seat.Past{Page: pageC, Again: true}))
	require.NoError(t, w.seats.TasksMoved(ctx, due))
	var wait time.Duration
	require.NoError(t, w.w.pool.QueryRow(ctx, `SELECT due_at - now() FROM bot_seat_task_moves`).Scan(&wait))
	assert.InDelta(t, 2*time.Minute, wait, float64(5*time.Second), "later each time")
	require.NoError(t, w.seats.TaskLeaving(ctx, due, pageC, w.owner))
	execSQL(t, w.w.pool, `UPDATE bot_seat_task_moves SET due_at = now(), tries = $1`, seat.MaxTaskLooks-2)
	due = take()
	assert.Equal(t, []any{false, map[string]grn.GRN{pageC: w.owner}}, []any{due.Last, due.Leaving}, "a stop kept it")
	require.NoError(t, w.seats.TaskPast(ctx, due, seat.Past{Page: pageC, Again: true}))
	require.NoError(t, w.seats.TasksMoved(ctx, due))
	again()
	due = take()
	assert.Equal(t, []any{true, []string{pageC}, 0}, []any{due.Last, due.Again, len(due.Leaving)})
	require.NoError(t, w.seats.TaskPast(ctx, due, seat.Past{Page: pageC, Again: true}))
	require.NoError(t, w.seats.TasksMoved(ctx, due), "no look follows the last")
	again()
	require.Nil(t, take())
	assert.Len(t, told(w.sender), 1)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bot_mail WHERE direction = 'in' AND grn_type(from_bot_grn) = 'seat'`),
		"a desktop of before the seats cannot read it")
}

// TestBotSeatTasks_TheOperationOfBeforeHasTheKeeperMoveThem holds that a
// bot approved without a request of the seat's is given its tasks too.
func TestBotSeatTasks_TheOperationOfBeforeHasTheKeeperMoveThem(t *testing.T) {
	ctx := t.Context()
	w := newSeatWorld(t, "seattaskold")
	requested, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	bot, err := w.store.Approve(ctx, requested.GRN, requested.SoulVersion)
	require.NoError(t, err)
	due, err := w.seats.TakeTasks(ctx)
	require.NoError(t, err)
	require.NotNil(t, due)
	assert.Equal(t, []any{bot.GRN, w.admin}, []any{due.To, due.By})
}

// TestBotSeatTasks_AreThoseGivenToThem leaves out a task that only names
// a bot, one that is done and one in the trash.
func TestBotSeatTasks_AreThoseGivenToThem(t *testing.T) {
	ctx := t.Context()
	w := newSeatTaskWorld(t, "seattaskgiven")
	address := w.seatWorld.make(t).GRN.String()
	pages := w.taskWorld.store
	var ids []string
	for range 5 {
		n, err := w.to(address, document.Given{Seat: address})
		require.NoError(t, err)
		ids = append(ids, n.ID)
	}
	w.give(w.ada, w.bob, nil)
	require.NoError(t, w.step(w.ada, ids[0], document.TaskStep{Move: cowork.MoveAssign, To: w.bob}))
	require.NoError(t, w.step(w.bob, ids[0], document.TaskStep{Move: cowork.MoveFinish}))
	_, err := pages.TrashNode(ctx, w.w.org, w.ada, ids[1], nil)
	require.NoError(t, err)
	all, err := pages.GivenTo(ctx, w.w.org, []string{address}, "", 0)
	require.NoError(t, err)
	var got []string
	for _, g := range all {
		assert.Equal(t, address, g.Assignee)
		got = append(got, g.Page)
	}
	assert.ElementsMatch(t, ids[2:], got)
	assert.IsIncreasing(t, got)
	rest, err := pages.GivenTo(ctx, w.w.org, []string{address, w.ada}, got[0], 1)
	require.NoError(t, err)
	assert.Equal(t, all[1:2], rest)
	none, err := pages.GivenTo(ctx, w.w.org, nil, "", 0)
	require.NoError(t, err)
	assert.Empty(t, none)
}
