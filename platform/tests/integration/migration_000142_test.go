package integration_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration000142_MovesMemberChatToMailAndDropsTheConsents applies
// 000142 (ADR-0321) over an organization whose chat holds a member's
// message to a member, a member's to a group, and messages between a
// member and a bot, and which held a consent with another organization.
// The first two become member mail to that member and to the group's
// other members who are users, the rest stay in the chat, the consents
// go, and every agent's contact is private. The way down puts the
// consent relation back empty and leaves the moved mail.
func TestMigration000142_MovesMemberChatToMailAndDropsTheConsents(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000142_bot_messages")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(140))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)

	org, other := orgRootGRN("chat").String(), orgRootGRN("elsewhere").String()
	const ada, bob, cy = "grn:chat/iam/user/ada", "grn:chat/iam/user/bob", "grn:chat/iam/user/cy"
	const bot, group = "grn:chat/iam/bot/helper", "grn:chat/iam/group/release"
	execSQL(t, p, "INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'chat', now(), now()), ($2, 'elsewhere', now(), now())", org, other)
	execSQL(t, p, "INSERT INTO users (grn, nickname, created_at, updated_at) VALUES ($1, 'ada', now(), now()), ($2, 'bob', now(), now()), ($3, 'cy', now(), now())", ada, bob, cy)
	execSQL(t, p, "INSERT INTO groups (grn, org_grn, name, created_at, updated_at) VALUES ($1, $2, 'release', now(), now())", group, org)
	execSQL(t, p, "INSERT INTO group_members (group_grn, member_grn) VALUES ($1, $2), ($1, $3), ($1, $4)", group, ada, cy, bot)
	const toBob, toGroup, toBot, fromBot = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222",
		"33333333-3333-3333-3333-333333333333", "44444444-4444-4444-4444-444444444444"
	execSQL(t, p, `INSERT INTO org_messages (id, org_grn, sender_grn, recipient_grn, to_group, body, sent_at) VALUES
		($1, $5, $6, $7, false, E'  ship it\nthe rest', now() - interval '1 day'),
		($2, $5, $6, $8, true, 'release at five', now()),
		($3, $5, $6, $9, false, 'review it', now()),
		($4, $5, $9, $6, false, 'reviewed', now())`, toBob, toGroup, toBot, fromBot, org, ada, bob, group, bot)
	execSQL(t, p, "UPDATE org_messages SET replied_to = $1 WHERE id = $2", toBob, fromBot)
	first, second := org, other
	if second < first {
		first, second = second, first
	}
	execSQL(t, p, "INSERT INTO message_consents (org_a, org_b, a_consented_at) VALUES ($1, $2, now())", first, second)

	require.NoError(t, m.Migrate(142))

	var subject, body string
	require.NoError(t, p.QueryRow(ctx, "SELECT subject, body FROM org_mail WHERE id = $1 AND sender_grn = $2", toBob, ada).Scan(&subject, &body))
	assert.Equal(t, "ship it", subject, "the first line names the mail")
	assert.Equal(t, "  ship it\nthe rest", body)
	recipients := func(id string) []string {
		rows, err := p.Query(ctx, "SELECT user_grn FROM org_mail_recipients WHERE mail_id = $1 ORDER BY user_grn", id)
		require.NoError(t, err)
		var out []string
		for rows.Next() {
			var u string
			require.NoError(t, rows.Scan(&u))
			out = append(out, u)
		}
		require.NoError(t, rows.Err())
		return out
	}
	assert.Equal(t, []string{bob}, recipients(toBob))
	assert.Equal(t, []string{cy}, recipients(toGroup), "the group's members other than the sender who are users")
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM org_messages WHERE id IN ($1, $2)", toBot, fromBot), "a member's talk with a bot stays")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM org_messages WHERE id IN ($1, $2)", toBob, toGroup), "what moved is in the chat no more")
	assert.Equal(t, 1, countRows(t, p, "SELECT count(*) FROM org_messages WHERE id = $1 AND replied_to IS NULL", fromBot),
		"an answer to a moved message answers nothing")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM pg_tables WHERE tablename = 'message_consents' AND schemaname = current_schema()"))
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'agents' AND column_name = 'contact_public' AND column_default = 'false'`))

	require.NoError(t, m.Migrate(140), "000142 rolls back")
	assert.Zero(t, countRows(t, p, "SELECT count(*) FROM message_consents"), "the consents come back empty")
	assert.Equal(t, 2, countRows(t, p, "SELECT count(*) FROM org_mail WHERE id IN ($1, $2)", toBob, toGroup), "the moved mail stays mail")
}
