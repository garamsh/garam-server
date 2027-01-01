package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seat"
	seatpg "github.com/garamsh/garam-server/platform/internal/seat/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestMigration000210_WhatIsRegisteredGetsItsSeat holds ADR-0393
// decision 12 and the last of 10: a bot keeps its GRN, team, mail and
// address, an application that waits is taken over with its GRN, one
// that ended gets no seat, and the memory of a bot whose owner left is
// theirs again where the audit names one person. The way back and up
// again ends the same.
func TestMigration000210_WhatIsRegisteredGetsItsSeat(t *testing.T) {
	const active, asked, ended = "reg-aaaaaaaaaaaaaaaa", "reg-bbbbbbbbbbbbbbbb", "reg-cccccccccccccccc"
	const left, unsure, silent = "reg-1111111111111111", "reg-2222222222222222", "reg-3333333333333333"
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000210")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(208))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	org, team := grn.Org("mig210"), grn.New("mig210", "group", "ops")
	ada, bob, gone := grnOf("user", "ada"), grnOf("user", "bob"), grnOf("user", "gone")
	botOf := func(id string) string { return registration.NewBotGRN(org, id).String() }
	seatIn := func(id string) grn.GRN { return grn.New("mig210", "seat", id[len("reg-"):]) }
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'mig210', now(), now())`, org.String())
	for _, who := range []grn.GRN{ada, bob, gone} {
		execSQL(t, p, `INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, $2, now(), now())`, who.String(), who.Identifier)
	}
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now()), ($1, $3, 'owner', now())`,
		org.String(), ada.String(), bob.String())
	execSQL(t, p, `INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at) VALUES ($1, $2, 'Ops', '{}', '{}', now(), now())`,
		team.String(), org.String())
	for id, state := range map[string]string{active: "active", asked: "requested", ended: "ended"} {
		execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version, decided_at, ended_at)
			VALUES ($1, $2, $3, 'Reader', $4, 'on_this_pc', 'Reads.', 3, CASE WHEN $4 <> 'requested' THEN now() END, CASE WHEN $4 = 'ended' THEN now() END)`,
			botOf(id), org.String(), ada.String(), state)
	}
	execSQL(t, p, `INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2)`, team.String(), botOf(active))
	execSQL(t, p, `INSERT INTO registered_bot_mail (bot_grn, direction, body, person_grn) VALUES ($1, 'in', 'hello', $2)`, botOf(active), bob.String())
	execSQL(t, p, `INSERT INTO contact_intros (org_grn, entry_grn, about, written_by, written_at) VALUES ($1, $2, 'Ask it.', $3, now())`,
		org.String(), seatIn(active).String(), ada.String())
	execSQL(t, p, `INSERT INTO cowork_nodes (org_grn, title, kind, reserved, author_grn, editor_grn, size, position) VALUES ($1, 'Memory', 'page', 'memory', $2, $2, 0, 'a')
		ON CONFLICT DO NOTHING`, org.String(), bob.String())
	for _, id := range []string{active, left, unsure, silent} {
		execSQL(t, p, `INSERT INTO cowork_nodes (org_grn, title, kind, parent_id, author_grn, editor_grn, size, position)
			SELECT $1, 'Home', 'page', id, $2, $2, 0, $2 FROM cowork_nodes WHERE org_grn = $1 AND reserved = 'memory'`, org.String(), botOf(id))
	}
	// 000190 keeps the identifier of a bot whose registration is gone.
	execSQL(t, p, `INSERT INTO bot_identifiers (grn, kind) SELECT unnest($1::text[]), 'registered'`, []string{botOf(left), botOf(unsure), botOf(silent)})
	told := func(id string, owner grn.GRN) {
		execSQL(t, p, `INSERT INTO audit_credential_events (subject_grn, org_grn, credential, action, outcome, recorded_at, owner_grn)
			VALUES ($1, $2, 'bot_delegation', 'issue', 'issued', now(), $3)`, botOf(id), org.String(), owner.String())
	}
	told(left, gone)
	told(left, gone)
	told(unsure, gone)
	execSQL(t, p, `INSERT INTO audit_send_events (sender_grn, recipient_grn, sender_org, decision, recorded_at, owner_grn)
		VALUES ($1, $2, $3, 'refused', now(), $2)`, botOf(unsure), bob.String(), org.String())

	registrations, seats := registrationpg.New(p, plainKeySpace(t, p)), seatpg.New(p, plainKeySpace(t, p))
	check := func(t *testing.T) {
		putWordColumns(t, p)
		s, err := seats.Get(ctx, org, seatIn(active))
		require.NoError(t, err)
		assert.Equal(t, seat.Filled, s.State)
		require.NotNil(t, s.Bot)
		assert.Equal(t, botOf(active), s.Bot.GRN.String())
		assert.Equal(t, 3, s.Bot.Accepted)
		assert.Equal(t, seat.Terms{Name: "Reader", Instructions: "Reads."}, s.Last.Terms)
		assert.False(t, s.InstructionsShown)
		assert.Equal(t, "Ask it.", s.About)
		assert.Equal(t, []seat.Named{{GRN: team, Name: "Ops"}}, s.Teams)
		assert.Empty(t, s.TeamsApart)
		require.NotNil(t, s.Keeper)
		assert.Equal(t, bob, s.Keeper.GRN)
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM registered_bot_mail WHERE bot_grn = $1`, botOf(active)))
		assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM group_members WHERE member_grn = $1`, botOf(active)))

		s, err = seats.Get(ctx, org, seatIn(asked))
		require.NoError(t, err)
		assert.Equal(t, seat.Applied, s.State)
		assert.Equal(t, seat.ByMember, s.Request.By)
		assert.Equal(t, 3, s.Request.Version)
		assert.Equal(t, 2, countRows(t, p, `SELECT count(*) FROM bot_seats WHERE org_grn = $1`, org.String()), "one that ended gets none")
		mine, err := seats.Mine(ctx, ada, listfilter.Filter{})
		require.NoError(t, err)
		assert.Len(t, mine, 3, "and its owner reads that it was removed")

		for id, owner := range map[string]grn.GRN{active: ada, asked: ada, ended: ada, left: gone} {
			got, err := registrations.MemoryOwner(ctx, registration.NewBotGRN(org, id))
			require.NoError(t, err, id)
			assert.Equal(t, owner, got, id)
		}
		for _, id := range []string{unsure, silent} {
			_, err := registrations.MemoryOwner(ctx, registration.NewBotGRN(org, id))
			assert.ErrorIs(t, err, registration.ErrBotNotFound, id)
		}
		assert.Equal(t, 5, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1`, org.String()), "no page is deleted")
	}
	// The store reads the columns of 000211 as well.
	require.NoError(t, m.Migrate(211))
	check(t)
	require.NoError(t, m.Migrate(208))
	require.NoError(t, m.Migrate(211), "and up again")
	check(t)

	request := func() string {
		s, err := seats.Get(ctx, org, seatIn(asked))
		require.NoError(t, err)
		return s.Request.ID
	}
	_, err = seats.Approve(ctx, org, bob, request(), 3, nil)
	require.NoError(t, err)
	filled, err := seats.Accept(ctx, org, ada, request(), acceptance(3, laptop))
	require.NoError(t, err)
	assert.Equal(t, botOf(asked), filled.Bot.String(), "the bot of an application of before has the GRN it had")

	execSQL(t, p, `DELETE FROM users WHERE grn = $1`, gone.String())
	assert.Equal(t, 4, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE org_grn = $1`, org.String()), "a person's account takes the memory of their bots")
}
