package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestPresenceStore_ReportsAndWorkHoldAgainstTheSchema holds ADR-0278
// against the schema and ADR-0395 decision 1: a status holds while its
// runner is heard, a participant
// the organization no longer has is not listed, a registered bot is
// one only while active, and one organization's participants
// and work items are none of another's.
func TestPresenceStore_ReportsAndWorkHoldAgainstTheSchema(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "presenceflow")
	store := presencepg.New(w.pool)
	ada, bob := w.owner.String(), w.sender.String()
	bot := grnOf("bot", "reviewer").String()
	ended := grnOf("bot", "retired").String()
	other := grnOf("org", "someone-else")

	for grn, state := range map[string]string{bot: "active", ended: "ended"} {
		_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, ended_at) VALUES ($1, $2, $3, 'Bot', $4, 'on_this_pc', 'Reads.', 1, CASE WHEN $4 = 'ended' THEN now() END)`, grn, w.org.String(), ada, state)
		require.NoError(t, err)
	}

	ok, err := store.ActiveBot(ctx, w.org, bot)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.ActiveBot(ctx, w.org, ended)
	require.NoError(t, err)
	assert.False(t, ok, "an ended registration is no bot to report for")
	ok, err = store.ActiveBot(ctx, other, bot)
	require.NoError(t, err)
	assert.False(t, ok, "another organization holds none of this one's bots")

	t0 := time.Now().UTC().Truncate(time.Microsecond)
	doing := func(status presence.Status) presence.Doing { return presence.Doing{Status: status} }
	botID := grnOf("bot", "reviewer")
	report := func(word presence.Word, at time.Time) {
		t.Helper()
		require.NoError(t, store.Report(ctx, word, at))
	}
	listed := func(at time.Time) map[string]presence.Entry {
		t.Helper()
		entries, err := store.Entries(ctx, w.org, at)
		require.NoError(t, err)
		got := map[string]presence.Entry{}
		for _, e := range entries {
			got[e.Who] = e
		}
		return got
	}

	report(presence.PersonWord(w.org, w.owner, "one", presence.Online), t0)
	report(presence.PersonWord(w.org, w.owner, "one", presence.Away), t0.Add(time.Second))
	report(presence.BotWord(w.org, botID, doing(presence.Online)), t0)
	report(presence.BotWord(w.org, grnOf("bot", "retired"), doing(presence.Online)), t0)
	stranger := grnOf("user", "stranger")
	report(presence.PersonWord(w.org, stranger, "two", presence.Online), t0)

	got := listed(t0.Add(time.Second))
	assert.Len(t, got, 2, "the member and the active bot; not an ended bot or one who is not a participant")
	assert.Equal(t, presence.Away, got[ada].Status, "a change is kept however soon it comes")
	assert.True(t, got[ada].SeenAt.Equal(t0.Add(time.Second)))
	assert.Contains(t, got, bot)

	row := func() string {
		var at string
		require.NoError(t, w.pool.QueryRow(ctx, `SELECT ctid::text FROM presence_runners WHERE runner = $1`,
			presence.BotWord(w.org, botID, doing(presence.Online)).Runner).Scan(&at))
		return at
	}
	before := row()

	// The same word sooner than MinGap writes nothing; a later one moves
	// when it was heard and not since when it holds.
	report(presence.BotWord(w.org, botID, doing(presence.Online)), t0.Add(presence.MinGap-time.Second))
	assert.True(t, listed(t0.Add(time.Minute))[bot].SeenAt.Equal(t0), "a repeat under the floor writes nothing")
	assert.Equal(t, before, row(), "not even a new version of the runner's row")
	report(presence.BotWord(w.org, botID, doing(presence.Online)), t0.Add(time.Minute))
	held := listed(t0.Add(time.Minute))[bot]
	assert.True(t, held.SeenAt.Equal(t0.Add(time.Minute)))
	assert.True(t, held.Since.Equal(t0))

	// One not heard for TTL is offline with nothing written, and holds
	// anew from when it is heard again.
	silent := t0.Add(time.Minute + presence.TTL + time.Second)
	assert.Equal(t, presence.Offline, listed(silent)[bot].Status)
	report(presence.BotWord(w.org, botID, doing(presence.Online)), silent)
	assert.True(t, listed(silent)[bot].Since.Equal(silent))

	// A second session keeps a member online when the first says it
	// is gone.
	report(presence.PersonWord(w.org, w.owner, "one", presence.Offline), silent)
	report(presence.PersonWord(w.org, w.owner, "three", presence.Online), silent)
	assert.Equal(t, presence.Online, listed(silent)[ada].Status)

	// A runner not heard for a month goes when its owner makes another.
	month := silent.Add(presence.RunnerKept + time.Hour)
	report(presence.PersonWord(w.org, w.owner, "four", presence.Online), month)
	var runners int
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM presence_runners WHERE owner_grn = $1`, ada).Scan(&runners))
	assert.Equal(t, 1, runners)
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT count(*) FROM presence_runners WHERE heard_at < $1`,
		month.Add(-presence.RunnerKept)).Scan(&runners))
	assert.Zero(t, runners, "nor is one kept that no report will name again")

	entries, err := store.Entries(ctx, other, month)
	require.NoError(t, err)
	assert.Empty(t, entries, "another organization lists none of ours")

	item, err := store.Give(ctx, w.org, bob, presence.Draft{Assignee: bot, Title: "Review", Context: "release › Deliver"})
	require.NoError(t, err)
	assert.Equal(t, presence.Working, item.State)
	other2, err := store.Give(ctx, w.org, bob, presence.Draft{Assignee: bot, Title: "Later"})
	require.NoError(t, err)
	moved, err := store.Change(ctx, w.org, item.ID, presence.Done)
	require.NoError(t, err)
	assert.Equal(t, presence.Done, moved.State)

	items, err := store.Items(ctx, w.org, bot)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, other2.ID, items[0].ID, "an open item comes before a done one")
	items, err = store.Items(ctx, other, bot)
	require.NoError(t, err)
	assert.Empty(t, items, "another organization holds none of our work")

	_, err = store.Item(ctx, other, item.ID)
	assert.ErrorIs(t, err, presence.ErrNoItem)
	_, err = store.Change(ctx, other, item.ID, presence.Waiting)
	assert.ErrorIs(t, err, presence.ErrNoItem, "nor can it move our item")
	_, err = store.Item(ctx, w.org, "not-a-uuid")
	assert.ErrorIs(t, err, presence.ErrNoItem)

	ok, err = store.Participant(ctx, w.org, bot)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.Participant(ctx, other, bot)
	require.NoError(t, err)
	assert.False(t, ok)
}

// TestPresenceStore_APCsReportHoldsAndIsAnnounced holds ADR-0395
// decisions 2 and 4 against the schema: a PC's changes are kept in the
// order it counts them, a person's own bot is in no organization's
// list, and a change is announced to whoever follows the organization.
func TestPresenceStore_APCsReportHoldsAndIsAnnounced(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w := newRegistrationWorld(t, "presencepc")
	store := presencepg.New(w.pool)
	bot := grnOf("bot", "reviewer")
	second := grnOf("bot", "writer")
	for _, b := range []grn.GRN{bot, second} {
		_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`, b.String(), w.org.String(), w.owner.String())
		require.NoError(t, err)
	}
	own := grn.New(grn.RootOwner, "bot", "pb-1")

	feed := presencepg.NewFeed(w.pool)
	changed, stop := feed.Follow(w.org)
	t.Cleanup(stop)
	stopped := make(chan error, 1)
	go func() { stopped <- feed.Receive(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped })
	told := func(what string) {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			require.FailNow(t, "not told of "+what)
		}
	}
	told("the feed listening")

	found, err := store.ActiveBots(ctx, w.org, []grn.GRN{bot, own})
	require.NoError(t, err)
	assert.Equal(t, []grn.GRN{bot}, found)

	t0 := time.Now().UTC().Truncate(time.Microsecond)
	pc := func(revision int64, at time.Time, all bool, bots ...presence.PCBot) int64 {
		t.Helper()
		held, err := store.ReportPC(ctx, presence.PCReport{
			Session: "desk", Owner: w.owner, Revision: revision, Changed: len(bots) > 0, Bots: bots, All: all,
		}, at)
		require.NoError(t, err)
		return held
	}
	of := func(g grn.GRN, o grn.GRN, status presence.Status) presence.PCBot {
		return presence.PCBot{Bot: g, Org: o, Doing: presence.Doing{Status: status}}
	}
	listed := func(at time.Time) map[string]presence.Status {
		t.Helper()
		entries, err := store.Entries(ctx, w.org, at)
		require.NoError(t, err)
		got := map[string]presence.Status{}
		for _, e := range entries {
			got[e.Who] = e.Status
		}
		return got
	}

	assert.Zero(t, pc(4, t0, false), "a runner that only says it is there has no revision")
	assert.Equal(t, int64(5), pc(5, t0, true,
		of(bot, w.org, presence.AtWork), of(second, w.org, presence.Online), of(own, grn.GRN{}, presence.AtWork)))
	told("a first report")
	assert.Equal(t, map[string]presence.Status{bot.String(): presence.AtWork, second.String(): presence.Online},
		listed(t0), "a person's own bot is in no organization's list")
	held, err := store.OwnBots(ctx, []grn.GRN{own}, t0)
	require.NoError(t, err)
	assert.Equal(t, presence.AtWork, held[own])

	assert.Equal(t, int64(5), pc(9, t0, false, of(bot, w.org, presence.Online)), "a gap is not kept")
	assert.Equal(t, presence.AtWork, listed(t0)[bot.String()])
	assert.Equal(t, int64(6), pc(6, t0, false, of(bot, w.org, presence.Online)))
	told("a change")
	assert.Equal(t, presence.Online, listed(t0)[bot.String()])

	// A PC that is quitting ends every state at once.
	assert.Equal(t, int64(7), pc(7, t0, true))
	told("a PC quitting")
	assert.Equal(t, map[string]presence.Status{bot.String(): presence.Offline, second.String(): presence.Offline}, listed(t0))
	held, err = store.OwnBots(ctx, []grn.GRN{own}, t0)
	require.NoError(t, err)
	assert.Equal(t, presence.Offline, held[own])

}
