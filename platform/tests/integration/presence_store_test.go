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
// against the schema: a report is the participant's last, a participant
// the organization no longer has is not listed, a bot's owner is read
// only for an active registration, and one organization's participants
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
		_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, started_by, runs_on, isolation, soul, soul_version, ended_at) VALUES ($1, $2, $3, 'Bot', $4, 'owner', 'member_pc', 'on_this_pc', 'Reads.', 1, CASE WHEN $4 = 'ended' THEN now() END)`, grn, w.org.String(), ada, state)
		require.NoError(t, err)
	}

	owner, ok, err := store.BotOwner(ctx, w.org, bot)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, ada, owner)
	_, ok, err = store.BotOwner(ctx, w.org, ended)
	require.NoError(t, err)
	assert.False(t, ok, "an ended registration has no owner to report for it")
	_, ok, err = store.BotOwner(ctx, other, bot)
	require.NoError(t, err)
	assert.False(t, ok, "another organization holds none of this one's bots")

	t0 := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, store.Report(ctx, w.org, ada, presence.Online, t0))
	require.NoError(t, store.Report(ctx, w.org, ada, presence.Away, t0.Add(time.Minute)))
	require.NoError(t, store.Report(ctx, w.org, bot, presence.Online, t0))
	require.NoError(t, store.Report(ctx, w.org, ended, presence.Online, t0))
	require.NoError(t, store.Report(ctx, w.org, grnOf("user", "stranger").String(), presence.Online, t0))

	entries, err := store.Entries(ctx, w.org)
	require.NoError(t, err)
	got := map[string]presence.Entry{}
	for _, e := range entries {
		got[e.Who] = e
	}
	assert.Len(t, got, 2, "the member and the active bot; not an ended bot or one who is not a participant")
	assert.Equal(t, presence.Away, got[ada].Status, "the last report")
	assert.True(t, got[ada].SeenAt.Equal(t0.Add(time.Minute)))
	assert.Contains(t, got, bot)

	// The write floor: sooner than MinGap the same status, or sooner than
	// MinChangeGap a change, leaves the stored report as it was.
	require.NoError(t, store.Report(ctx, w.org, bot, presence.Online, t0.Add(presence.MinGap-time.Second)))
	require.NoError(t, store.Report(ctx, w.org, bot, presence.Away, t0.Add(presence.MinChangeGap-time.Second)))
	entries, err = store.Entries(ctx, w.org)
	require.NoError(t, err)
	for _, e := range entries {
		if e.Who == bot {
			assert.Equal(t, presence.Online, e.Status)
			assert.True(t, e.SeenAt.Equal(t0), "a report under the floor writes nothing")
		}
	}
	require.NoError(t, store.Report(ctx, w.org, bot, presence.Away, t0.Add(presence.MinChangeGap)))
	entries, err = store.Entries(ctx, w.org)
	require.NoError(t, err)
	for _, e := range entries {
		if e.Who == bot {
			assert.Equal(t, presence.Away, e.Status, "a change past the change floor lands")
		}
	}
	require.NoError(t, store.Report(ctx, w.org, bot, presence.Online, t0.Add(time.Minute)))

	entries, err = store.Entries(ctx, other)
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
