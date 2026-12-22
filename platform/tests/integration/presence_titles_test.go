package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam/lib/grn"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	presencepg "github.com/garamsh/garam-server/platform/internal/presence/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
)

// TestCoworkStore_PageTitlesAreOfThePagesAMemberReaches holds which
// pages a status may name: none in the trash and none in the bots'
// memory.
func TestCoworkStore_PageTitlesAreOfThePagesAMemberReaches(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "pagetitles")
	store := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	ada := w.owner.String()
	make := func(d document.NodeDraft) document.Node {
		n, err := store.CreateNode(ctx, w.org, ada, d)
		require.NoError(t, err)
		return n
	}
	work := make(document.NodeDraft{Title: "Work"})
	under := make(document.NodeDraft{Parent: work.ID, Title: "Under"})
	gone := make(document.NodeDraft{Title: "Gone"})
	_, err := store.TrashNode(ctx, w.org, ada, gone.ID, nil)
	require.NoError(t, err)
	remembered, err := store.Remember(ctx, w.org, registration.NewBotGRN(w.org, "reviewer"), document.NodeDraft{Title: "Private"})
	require.NoError(t, err)

	got, err := store.PageTitles(ctx, w.org, []string{work.ID, under.ID, gone.ID, remembered.ID, "no page"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{work.ID: "Work", under.ID: "Under"}, got)
}

// TestPresenceStore_ALeavingIsAnnounced holds that whoever follows an
// organization is told at once of a member who left and of a bot whose
// registration ended, since no report says so.
func TestPresenceStore_ALeavingIsAnnounced(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w := newRegistrationWorld(t, "presenceleft")
	bot := grnOf("bot", "leaving")
	_, err := w.pool.Exec(ctx, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version) VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`, bot.String(), w.org.String(), w.owner.String())
	require.NoError(t, err)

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

	_, err = w.pool.Exec(ctx, `UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, bot.String())
	require.NoError(t, err)
	told("a registration ending")
	_, err = w.pool.Exec(ctx, `DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2`, w.org.String(), w.owner.String())
	require.NoError(t, err)
	told("a member leaving")

	apps := apppg.New(w.pool)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	installation, err := app.NewInstallation(w.org, connector, scopedGRN(w.org.Identifier, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	instance := instancesOf(t, w.pool, installed, 1)[0].String()
	declare := func(id string) {
		t.Helper()
		_, err := w.pool.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		require.NoError(t, err)
		_, err = w.pool.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, 'Bot', 'team', $1, '{}', 1, false, now(), now())`, id, instance)
		require.NoError(t, err)
	}
	declare("decl-left-tombstoned")
	declare("decl-left-deleted")
	_, err = w.pool.Exec(ctx, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = 'decl-left-tombstoned'`)
	require.NoError(t, err)
	told("a declaration tombstoned")
	_, err = w.pool.Exec(ctx, `DELETE FROM bot_declarations WHERE id = 'decl-left-deleted'`)
	require.NoError(t, err)
	told("a declaration deleted")
}
