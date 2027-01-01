package integration_test

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/audit"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// mailWorld is an organization with a registered bot and two declared
// ones, and another organization with a declared bot.
type mailWorld struct {
	registrationWorld
	registered, declared, second, foreign grn.GRN
	instance                              grn.GRN
}

func newMailWorld(t *testing.T, name string) mailWorld {
	t.Helper()
	ctx := context.Background()
	w := mailWorld{registrationWorld: newRegistrationWorld(t, name)}
	b, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(t, err)
	_, err = w.store.Approve(ctx, b.GRN, b.SoulVersion)
	require.NoError(t, err)
	w.registered = b.GRN
	w.instance = instancesOf(t, w.pool, connectorIn(t, w.pool, name), 1)[0]
	w.declared = declareClusterBot(t, w.registrationWorld, w.instance, "decl-"+name+"-one")
	w.second = declareClusterBot(t, w.registrationWorld, w.instance, "decl-"+name+"-two")

	other := w.registrationWorld
	other.org = grnOf("org", name+"-other")
	there := instancesOf(t, w.pool, connectorInstallation(t, w.pool, name+"-other"), 1)[0]
	w.foreign = declareClusterBot(t, other, there, "decl-"+name+"-other")
	return w
}

func (w mailWorld) waiting(t *testing.T, bot grn.GRN) []registration.Mail {
	t.Helper()
	mail, err := w.store.Waiting(context.Background(), bot, listfilter.Filter{Limit: registration.MaxMail})
	require.NoError(t, err)
	return mail
}

func (w mailWorld) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, w.pool.QueryRow(context.Background(), q, args...).Scan(&n))
	return n
}

// TestBotMailStore_BotsOfAnOrganizationMailEachOther holds ADR-0388
// against the schema: a declared bot and a registered one mail each
// other and answer once, each send is recorded with the bot's owner,
// and nothing is put in the queue that starts a task.
func TestBotMailStore_BotsOfAnOrganizationMailEachOther(t *testing.T) {
	w := newMailWorld(t, "botmail")
	ctx := audit.OnBehalfOf(context.Background(), w.org)

	sent, err := w.store.Send(ctx, w.registered, w.declared, "Ship it?")
	require.NoError(t, err)
	assert.Equal(t, w.declared, sent.Person)
	got := w.waiting(t, w.registered)
	require.Len(t, got, 1)
	assert.Equal(t, w.declared, got[0].Person)
	assert.Empty(t, w.waiting(t, w.declared), "its writer holds none of it")
	assert.Empty(t, w.waiting(t, w.second), "nor does another bot")

	require.NoError(t, w.store.Take(ctx, w.registered, sent.ID))
	assert.Empty(t, w.waiting(t, w.registered))
	answer, err := w.store.Reply(ctx, w.registered, sent.ID, "Yes.")
	require.NoError(t, err, "mail that was taken is answered")
	assert.Equal(t, w.registered, answer.Person)
	got = w.waiting(t, w.declared)
	require.Len(t, got, 1)
	assert.Equal(t, sent.ID, got[0].InReplyTo)
	_, err = w.store.Reply(ctx, w.registered, sent.ID, "Again.")
	assert.ErrorIs(t, err, registration.ErrAnswered)
	_, err = w.store.Reply(ctx, w.second, sent.ID, "Mine?")
	assert.ErrorIs(t, err, registration.ErrMailNotFound, "another bot's mail")
	back, err := w.store.Reply(ctx, w.declared, answer.ID, "Thanks.")
	require.NoError(t, err, "an answer is answered")
	assert.Equal(t, answer.ID, back.InReplyTo)

	_, err = w.store.Send(ctx, w.second, w.declared, "Between declared bots.")
	require.NoError(t, err)
	fromPerson, err := w.store.Send(context.Background(), w.declared, w.sender, "From a member.")
	require.NoError(t, err, "a member writes to a declared bot")
	_, err = w.store.Reply(ctx, w.declared, fromPerson.ID, "To a member.")
	require.NoError(t, err)
	replies, err := w.store.Replies(ctx, w.sender, listfilter.Filter{})
	require.NoError(t, err)
	require.Len(t, replies, 1)
	assert.Equal(t, w.declared, replies[0].Bot)

	assert.Equal(t, 4, w.count(t, `SELECT count(*) FROM audit_send_events WHERE owner_grn = $1 AND decision = 'authorized'`, w.org.String()),
		"each send of a bot is recorded with its owner")
	assert.Zero(t, w.count(t, `SELECT count(*) FROM messages`), "no bot is woken")
}

func TestBotMailStore_ABotThatIsGoneOrElsewhereHoldsNoMail(t *testing.T) {
	w := newMailWorld(t, "botgone")
	ctx := context.Background()

	_, err := w.store.Send(ctx, w.registered, w.foreign, "From elsewhere.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)
	_, err = w.store.Send(ctx, w.foreign, w.declared, "To elsewhere.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)
	_, err = w.store.Send(ctx, scopedGRN("botgone", "bot", "decl-none"), w.declared, "To nobody.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bot_mail`))
	assert.Zero(t, w.count(t, `SELECT count(*) FROM audit_send_events`), "a send that stored nothing is not recorded")

	for range registration.MaxWaiting {
		_, err = w.store.Send(ctx, w.second, w.declared, "One more.")
		require.NoError(t, err)
	}
	_, err = w.store.Send(ctx, w.second, w.declared, "One too many.")
	assert.ErrorIs(t, err, registration.ErrMailboxFull)

	_, err = w.store.Send(ctx, w.registered, w.declared, "Before it goes.")
	require.NoError(t, err)
	_, err = botpg.New(w.pool, keySpace(t, w.pool)).Tombstone(ctx, w.instance, w.declared.Identifier)
	require.NoError(t, err)
	assert.Zero(t, w.count(t, `SELECT count(*) FROM registered_bot_mail`), "its mail goes with it, both ways")
	_, err = w.store.Send(ctx, w.registered, w.declared, "After.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "it writes none")
	for bot, want := range map[grn.GRN]bool{
		w.registered: true, w.second: true, w.declared: false, scopedGRN("botgone", "bot", "decl-none"): false,
	} {
		holds, err := registrationpg.New(w.pool, keySpace(t, w.pool)).HoldsMail(ctx, bot)
		require.NoError(t, err)
		assert.Equal(t, want, holds, bot.String())
	}
	_, err = w.store.Send(ctx, w.declared, w.second, "To it.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound, "and is written none")

	require.NoError(t, w.store.End(ctx, w.registered))
	_, err = w.store.Send(ctx, w.registered, w.second, "To one that ended.")
	assert.ErrorIs(t, err, registration.ErrNotActive)
	_, err = w.store.Send(ctx, w.second, w.registered, "From one that ended.")
	assert.ErrorIs(t, err, registration.ErrBotNotFound)
}

// TestMigration000189_MailOfMembersStaysBothWays holds that the mail
// members and registered bots wrote is kept by the upgrade and by the
// way back, which drops the mail the version before cannot hold.
func TestMigration000189_MailOfMembersStaysBothWays(t *testing.T) {
	ctx := t.Context()
	databaseURL := isolatedSchema(t, pool(t), "migrate_000189")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(188))
	p, err := pgxpool.New(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	users, orgs := userpg.New(p), orgpg.New(p)
	space, ada := grn.Org("mig189"), grnOf("user", "ada")
	require.NoError(t, users.Create(ctx, user.New(ada, "Ada")))
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(space, "mig189")))
	execSQL(t, p, `INSERT INTO org_members (org_grn, user_grn, role, created_at) VALUES ($1, $2, 'member', now())`, space.String(), ada.String())
	var bots []grn.GRN
	for _, id := range []string{"reg-first", "reg-second"} {
		bot := registration.NewBotGRN(space, id)
		execSQL(t, p, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
			VALUES ($1, $2, $3, 'Bot', 'active', 'on_this_pc', 'Reads.', 1)`, bot.String(), space.String(), ada.String())
		bots = append(bots, bot)
	}
	execSQL(t, p, `INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body) VALUES ($1, $2, 'in', 'kept')`, bots[0].String(), ada.String())
	bodies := func() []string {
		rows, err := p.Query(ctx, `SELECT body FROM registered_bot_mail ORDER BY body`)
		require.NoError(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var body string
			require.NoError(t, rows.Scan(&body))
			out = append(out, body)
		}
		require.NoError(t, rows.Err())
		return out
	}

	require.NoError(t, m.Migrate(189))
	assert.Equal(t, []string{"kept"}, bodies())
	execSQL(t, p, `INSERT INTO registered_bot_mail (bot_grn, from_bot_grn, direction, body) VALUES ($1, $2, 'in', 'between bots')`, bots[0].String(), bots[1].String())
	assert.Equal(t, []string{"between bots", "kept"}, bodies())
	require.NoError(t, m.Migrate(188))
	assert.Equal(t, []string{"kept"}, bodies())
	execSQL(t, p, `DELETE FROM registered_bots WHERE grn = $1`, bots[0].String())
	assert.Empty(t, bodies(), "the reference is back")
	require.NoError(t, m.Migrate(189), "and up again")
}
