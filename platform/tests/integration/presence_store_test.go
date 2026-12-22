package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/presence"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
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
