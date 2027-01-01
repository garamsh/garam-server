package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/app"
	apppg "github.com/garamsh/garam-server/platform/internal/app/postgres"
	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam/lib/grn"
)

// chatBots is an organization with two bots placed on a cluster of its
// own, and a way to take one away.
type chatBots struct {
	world      registrationWorld
	store      *chatpg.Store
	helper, qa grn.GRN
	ada, bob   string
	removeHelp func()
}

func newChatBots(t *testing.T, name string) chatBots {
	t.Helper()
	ctx := context.Background()
	w := newRegistrationWorld(t, name)
	slug := w.org.Identifier
	apps := apppg.New(w.pool)
	connector, err := apps.GetApp(ctx, grn.New(grn.RootOwner, app.AppType, connectorSlug))
	require.NoError(t, err)
	installation, err := app.NewInstallation(w.org, connector, scopedGRN(slug, "user", "ada"), app.Scope{})
	require.NoError(t, err)
	installed, err := apps.CreateInstallation(ctx, installation)
	require.NoError(t, err)
	instance := instancesOf(t, w.pool, installed, 1)[0].String()
	place := func(id, shown string) grn.GRN {
		_, err := w.pool.Exec(ctx, `INSERT INTO bot_declaration_ids (id) VALUES ($1)`, id)
		require.NoError(t, err)
		_, err = w.pool.Exec(ctx, `INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name, object, last_seq, tombstoned, created_at, updated_at)
			VALUES ($1, $2, 1, 'Bot', 'org', $3, '{}', 1, false, now(), now())`, id, instance, shown)
		require.NoError(t, err)
		return grn.New(slug, "bot", id)
	}
	c := chatBots{
		world: w, store: chatpg.New(w.pool, keySpace(t, w.pool)), ada: w.owner.String(), bob: w.sender.String(),
		helper: place("decl-"+name+"-helper", "Helper"), qa: place("decl-"+name+"-qa", "Qa"),
	}
	c.removeHelp = func() {
		_, err := w.pool.Exec(ctx, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, c.helper.Identifier)
		require.NoError(t, err)
	}
	return c
}

// say keeps a message from sender to to.
func (c chatBots) say(t *testing.T, sender, to, body string) chat.Message {
	t.Helper()
	m, err := c.store.Post(context.Background(), c.world.org, sender, false, chat.Draft{To: to, Body: body})
	require.NoError(t, err)
	return m
}

// of is who's conversations by whom they are with.
func (c chatBots) of(t *testing.T, who string) (map[string]chat.Conversation, int) {
	t.Helper()
	page, err := c.store.Conversations(context.Background(), c.world.org, who, firstChatPage)
	require.NoError(t, err)
	out := map[string]chat.Conversation{}
	for _, v := range page.Conversations {
		out[v.With] = v
	}
	return out, page.Unread
}

func set(name string, archived bool) chat.Settings {
	return chat.Settings{Name: &name, Archived: &archived}
}

// TestChatStore_ANameAndAnArchivingArePersonsOwnAndAMessageBringsTheChatBack
// holds ADR-0413 decision 2: nobody else is shown either, an archived
// chat's messages are not counted unread, and a message of the person
// or the bot unarchives where a notice of garam's does not.
func TestChatStore_ANameAndAnArchivingArePersonsOwnAndAMessageBringsTheChatBack(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatset")
	helper := c.helper.String()
	c.say(t, c.ada, helper, "one")
	c.say(t, c.bob, helper, "mine")
	c.say(t, helper, c.ada, "answer")

	assert.ErrorIs(t, c.store.SetSettings(ctx, c.world.org, c.ada, c.qa.String(), set("x", true)), chat.ErrNoChat, "no chat")
	assert.ErrorIs(t, c.store.SetSettings(ctx, grnOf("org", "someone-else"), c.ada, helper, set("x", true)), chat.ErrNoChat)

	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Release", true)))
	got, unread := c.of(t, c.ada)
	assert.Equal(t, "Release", got[helper].Name)
	assert.True(t, got[helper].Archived)
	assert.Zero(t, unread, "an archived chat counts nothing")
	theirs, _ := c.of(t, c.bob)
	assert.Empty(t, theirs[helper].Name)
	assert.False(t, theirs[helper].Archived)

	// A field left out stays.
	off := false
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, chat.Settings{Archived: &off}))
	got, unread = c.of(t, c.ada)
	assert.Equal(t, "Release", got[helper].Name)
	assert.False(t, got[helper].Archived)
	assert.Equal(t, 1, unread)

	for _, sender := range []string{c.ada, helper} {
		require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("", true)))
		to := helper
		if sender == helper {
			to = c.ada
		}
		c.say(t, sender, to, "again")
		got, _ = c.of(t, c.ada)
		assert.False(t, got[helper].Archived, sender)
		assert.Empty(t, got[helper].Name)
	}

	// The bot's answer to a turn unarchives; garam's notice does not.
	turn, err := c.store.ClaimTurn(ctx, c.helper, "holder")
	require.NoError(t, err)
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, turn.Sender, helper, set("", true)))
	require.NoError(t, c.store.RefuseTurn(ctx, c.helper, turn.ID))
	got, _ = c.of(t, turn.Sender)
	assert.True(t, got[helper].Archived, "a notice")
	_, _, err = c.store.ReplyTurn(ctx, c.helper, turn.ID, "", chat.Answer{Body: "late answer"})
	require.NoError(t, err)
	got, _ = c.of(t, turn.Sender)
	assert.False(t, got[helper].Archived, "the bot's answer")
}

// TestChatStore_DeletingAChatRemovesItAllAndTellsTheBotToForget holds
// ADR-0413 decisions 3 to 6: the person's chat with that bot goes whole
// and nobody else's, a turn taken is answered no more, and the
// conversation's name is kept until the bot acknowledges it, while the
// next turn has another.
func TestChatStore_DeletingAChatRemovesItAllAndTellsTheBotToForget(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatdel")
	helper, qa := c.helper.String(), c.qa.String()

	c.say(t, c.ada, helper, "one")
	first, err := c.store.ClaimTurn(ctx, c.helper, "holder")
	require.NoError(t, err)
	_, _, err = c.store.ReplyTurn(ctx, c.helper, first.ID, "", chat.Answer{Body: "answer"})
	require.NoError(t, err)
	require.NoError(t, c.store.CompleteTurn(ctx, c.helper, first.Cursor))
	c.say(t, c.ada, helper, "two")
	open, err := c.store.ClaimTurn(ctx, c.helper, "holder")
	require.NoError(t, err)
	require.Equal(t, first.Context, open.Context)
	c.say(t, c.ada, qa, "other bot")
	bobs := c.say(t, c.bob, helper, "bob's")
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Release", false)))
	require.NoError(t, c.store.Read(ctx, c.world.org, c.ada, helper, false, open.Message))

	assert.ErrorIs(t, c.store.Delete(ctx, c.world.org, c.bob, qa), chat.ErrNoChat, "another's chat")
	assert.ErrorIs(t, c.store.Delete(ctx, grnOf("org", "someone-else"), c.ada, helper), chat.ErrNoChat)
	require.NoError(t, c.store.Delete(ctx, c.world.org, c.ada, helper))
	assert.ErrorIs(t, c.store.Delete(ctx, c.world.org, c.ada, helper), chat.ErrNoChat, "done already")

	got, _ := c.of(t, c.ada)
	assert.NotContains(t, got, helper)
	assert.Contains(t, got, qa)
	kept, _ := c.of(t, c.bob)
	assert.Equal(t, bobs.Body, kept[helper].Last.Body)
	var left int
	require.NoError(t, c.world.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM org_messages WHERE $1 IN (sender_grn, recipient_grn) AND $2 IN (sender_grn, recipient_grn))
		+ (SELECT count(*) FROM org_chat_reads WHERE reader_grn = $1 AND conversation = $2)
		+ (SELECT count(*) FROM org_chat_settings WHERE owner_grn = $1 AND conversation = $2)
		+ (SELECT count(*) FROM bot_chat_contexts WHERE person_grn = $1 AND bot_grn = $2)`, c.ada, helper).Scan(&left))
	assert.Zero(t, left)

	_, _, err = c.store.ReplyTurn(ctx, c.helper, open.ID, "", chat.Answer{Body: "too late"})
	assert.ErrorIs(t, err, chat.ErrNoTurn)

	page := listfilter.Page{Size: chat.ForgetPageSize}
	names, next, err := c.store.Forgets(ctx, c.helper, page)
	require.NoError(t, err)
	assert.Equal(t, []string{first.Context}, names)
	assert.Nil(t, next)
	require.NoError(t, c.store.Forgot(ctx, c.qa, first.Context))
	names, _, err = c.store.Forgets(ctx, c.helper, page)
	require.NoError(t, err)
	assert.Len(t, names, 1, "another bot's acknowledgement takes nothing off")

	c.say(t, c.ada, helper, "anew")
	var anew chat.Turn
	for anew.Body != "anew" {
		anew, err = c.store.ClaimTurn(ctx, c.helper, "holder")
		require.NoError(t, err)
	}
	assert.NotEqual(t, first.Context, anew.Context)
	assert.False(t, anew.Continued, "nothing of the deleted conversation is continued")

	require.NoError(t, c.store.Forgot(ctx, c.helper, first.Context))
	require.NoError(t, c.store.Forgot(ctx, c.helper, first.Context))
	names, _, err = c.store.Forgets(ctx, c.helper, page)
	require.NoError(t, err)
	assert.Empty(t, names)
}

// TestChatStore_AGoneBotsChatKeepsItsNameAndIsStillDeleted holds
// ADR-0413 decisions 10 and 11, and that the names kept for a bot that
// asks no more are dropped.
func TestChatStore_AGoneBotsChatKeepsItsNameAndIsStillDeleted(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatgone")
	helper, qa := c.helper.String(), c.qa.String()
	c.say(t, c.ada, helper, "one")
	c.say(t, c.bob, helper, "one")
	c.say(t, c.ada, qa, "one")
	_, err := c.store.ClaimTurn(ctx, c.helper, "holder")
	require.NoError(t, err)

	parties, err := c.store.Parties(ctx, c.world.org, []string{helper, qa})
	require.NoError(t, err)
	assert.False(t, parties[helper].Gone)

	c.removeHelp()
	parties, err = c.store.Parties(ctx, c.world.org, []string{helper, qa})
	require.NoError(t, err)
	assert.Equal(t, chat.Party{Name: "Helper", Gone: true}, parties[helper])
	assert.Equal(t, chat.Party{Name: "Qa"}, parties[qa])

	require.NoError(t, c.store.Delete(ctx, c.world.org, c.ada, helper))
	got, _ := c.of(t, c.bob)
	assert.Contains(t, got, helper, "another's chat stays")

	var kept int
	count := `SELECT count(*) FROM bot_chat_forgets WHERE bot_grn = $1`
	require.NoError(t, c.world.pool.QueryRow(ctx, count, helper).Scan(&kept))
	require.Equal(t, 1, kept)
	require.NoError(t, c.store.EndOrphanedTurns(ctx))
	require.NoError(t, c.world.pool.QueryRow(ctx, count, helper).Scan(&kept))
	assert.Zero(t, kept)
}

// TestChatStore_ADeletionWaitsForATurnBeingTaken holds ADR-0413
// decision 5: a name drawn by a claim in flight is moved with the chat
// and does not outlive it.
func TestChatStore_ADeletionWaitsForATurnBeingTaken(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatrace")
	helper := c.helper.String()
	m := c.say(t, c.ada, helper, "one")

	claim, err := c.world.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = claim.Rollback(ctx) }()
	_, err = claim.Exec(ctx, `UPDATE bot_chat_turns SET attempts = 1 WHERE message_id = $1`, m.ID)
	require.NoError(t, err)
	_, err = claim.Exec(ctx, `INSERT INTO bot_chat_contexts (org_grn, bot_grn, person_grn) VALUES ($1, $2, $3)`, c.world.org.String(), helper, c.ada)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- c.store.Delete(ctx, c.world.org, c.ada, helper) }()
	select {
	case err := <-done:
		t.Fatalf("deleted past a turn being taken: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	require.NoError(t, claim.Commit(ctx))
	require.NoError(t, <-done)

	names, _, err := c.store.Forgets(ctx, c.helper, listfilter.Page{Size: chat.ForgetPageSize})
	require.NoError(t, err)
	assert.Len(t, names, 1)
}

// TestChatStore_ADeletionAndTheEndOfATurnLockInOneOrder holds that a
// turn posted while a deletion waits for the organization's chat, and
// answered or acknowledged meanwhile, is a deadlock with neither: both
// are made, and the chat goes with that turn.
func TestChatStore_ADeletionAndTheEndOfATurnLockInOneOrder(t *testing.T) {
	ends := map[string]func(ctx context.Context, c chatBots, store *chatpg.Store, turn, cursor string) error{
		"answered": func(ctx context.Context, c chatBots, store *chatpg.Store, turn, _ string) error {
			_, _, err := store.ReplyTurn(ctx, c.helper, turn, "", chat.Answer{Body: "an answer"})
			return err
		},
		"acknowledged": func(ctx context.Context, c chatBots, store *chatpg.Store, _, cursor string) error {
			return store.CompleteTurn(ctx, c.helper, cursor)
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c := newChatBots(t, "chatlock")
			helper, org := c.helper.String(), c.world.org.String()
			c.say(t, c.ada, helper, "one")
			seen := &deadlocks{}
			store := chatpg.New(connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
				cfg.ConnConfig.Tracer = seen
				cfg.ConnConfig.RuntimeParams["deadlock_timeout"] = "50ms"
			}), keySpace(t, c.world.pool))

			// Holds the deletion where it has locked the turns and not yet the chat.
			hold, err := c.world.pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = hold.Rollback(ctx) }()
			_, err = hold.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, org)
			require.NoError(t, err)
			waiting := func(n int) {
				t.Helper()
				require.Eventually(t, func() bool {
					var got int
					err := c.world.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
						AND (classid::bigint << 32 | objid::bigint) = hashtextextended($1, 0)`, org).Scan(&got)
					return err == nil && got == n
				}, 5*time.Second, 10*time.Millisecond)
			}
			deleted := make(chan error, 1)
			go func() { deleted <- store.Delete(ctx, c.world.org, c.ada, helper) }()
			waiting(1)

			// A message and its turn, handed out, that the deletion did not
			// see, written without the chat's lock as this test holds it.
			var message, turn, cursor string
			require.NoError(t, c.world.pool.QueryRow(ctx, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
				VALUES ($1, $2, $3, false, 'late') RETURNING id::text`, org, c.ada, helper).Scan(&message))
			require.NoError(t, c.world.pool.QueryRow(ctx, `INSERT INTO bot_chat_turns
					(org_grn, bot_grn, message_id, message_seq, attempts, claim_id, claim_holder, claim_expires_at)
				SELECT org_grn, recipient_grn, id, seq, 1, gen_random_uuid(), 'holder', now() + interval '1 minute' FROM org_messages WHERE id = $1
				RETURNING id::text, claim_id::text`, message).Scan(&turn, &cursor))
			ended := make(chan error, 1)
			go func() { ended <- end(ctx, c, store, turn, cursor) }()
			waiting(2)

			require.NoError(t, hold.Commit(ctx))
			assert.NoError(t, <-ended)
			assert.NoError(t, <-deleted)
			assert.Zero(t, seen.seen.Load(), "deadlocks")
			assert.Zero(t, countRows(t, c.world.pool, `SELECT count(*) FROM bot_chat_turns WHERE bot_grn = $1`, helper))
			got, _ := c.of(t, c.ada)
			assert.NotContains(t, got, helper)
		})
	}
}

// TestChatStore_SuggestionsAreOnUntilThePersonStopsThem holds ADR-0423:
// the person's own setting says whether their turn asks and whether an
// answer's suggestion is passed on, and one passed on reaches another
// process with no row.
func TestChatStore_SuggestionsAreOnUntilThePersonStopsThem(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatsuggest")
	helper := c.helper.String()
	off, on := false, true

	c.say(t, c.ada, helper, "one")
	c.say(t, c.bob, helper, "two")
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.bob, helper, chat.Settings{Suggest: &off}))

	asked := map[string]bool{}
	answered := map[string]*chat.Dialogue{}
	for range 2 {
		turn, err := c.store.ClaimTurn(ctx, c.helper, "holder")
		require.NoError(t, err)
		asked[turn.Sender] = turn.Suggest
		reply, _, err := c.store.ReplyTurn(ctx, c.helper, turn.ID, "", chat.Answer{Body: "answer"})
		require.NoError(t, err)
		answered[turn.Sender] = reply.Suggests
		require.NoError(t, c.store.CompleteTurn(ctx, c.helper, turn.Cursor))
	}
	assert.Equal(t, map[string]bool{c.ada: true, c.bob: false}, asked)
	assert.Equal(t, &chat.Dialogue{Org: c.world.org.String(), Person: c.ada, Bot: helper}, answered[c.ada])
	assert.Nil(t, answered[c.bob])

	// A field left out stays.
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.bob, helper, set("Release", false)))
	still, err := c.store.Suggests(ctx, c.world.org, c.bob, helper)
	require.NoError(t, err)
	assert.False(t, still)
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.bob, helper, chat.Settings{Suggest: &on}))
	again, err := c.store.Suggests(ctx, c.world.org, c.bob, helper)
	require.NoError(t, err)
	assert.True(t, again)
}

func TestChatSuggestions_ReachAListeningProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	require.NoError(t, err)
	relay := chatpg.NewSuggestions(pool, sealer)
	wire, err := pool.Acquire(ctx)
	require.NoError(t, err)
	defer wire.Release()
	_, err = wire.Exec(ctx, "LISTEN "+chatpg.SuggestionChannel)
	require.NoError(t, err)
	heard := make(chan chat.Suggestion, 16)
	go func() {
		_ = pglisten.Listen(ctx, pool, relay.Listening(func(s chat.Suggestion) { heard <- s }))
	}()
	said := chat.Suggestion{
		Dialogue: chat.Dialogue{Org: "grn:a/iam/org/a", Person: "person", Bot: "bot"}, After: uuid.NewString(), Text: "로그도 보여 줘",
	}

	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		require.NoError(collect, relay.Announce(ctx, said))
		select {
		case got := <-heard:
			assert.Equal(collect, said, got)
		case <-time.After(100 * time.Millisecond):
			collect.Errorf("nothing heard yet")
		}
	}, 10*time.Second, 100*time.Millisecond)

	// What the database carries says nothing of who or what.
	carried, err := wire.Conn().WaitForNotification(ctx)
	require.NoError(t, err)
	opened, err := base64.StdEncoding.DecodeString(carried.Payload)
	require.NoError(t, err)
	assert.NotContains(t, string(opened), said.Text)
	assert.NotContains(t, string(opened), said.Person)
}

// TestChatStore_StoppedSuggestionsOutliveTheChat holds that a person
// stops them before the first message, and that deleting the chat leaves
// them stopped and nothing else of its settings.
func TestChatStore_StoppedSuggestionsOutliveTheChat(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatstopped")
	helper := c.helper.String()
	off := false

	require.ErrorIs(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Release", false)), chat.ErrNoChat)
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, chat.Settings{Suggest: &off}))
	c.say(t, c.ada, helper, "one")
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Release", true)))
	require.NoError(t, c.store.Delete(ctx, c.world.org, c.ada, helper))

	on, err := c.store.Suggests(ctx, c.world.org, c.ada, helper)
	require.NoError(t, err)
	assert.False(t, on)
	var named, archived bool
	require.NoError(t, c.world.pool.QueryRow(ctx,
		`SELECT name <> '' OR name_sealed IS NOT NULL, archived FROM org_chat_settings WHERE org_grn = $1 AND owner_grn = $2 AND conversation = $3`,
		c.world.org.String(), c.ada, helper).Scan(&named, &archived))
	assert.False(t, named)
	assert.False(t, archived)
}

// TestChatSettings_StayWhenTheBotGoes holds that whichever way a bot
// goes, the name and the archiving a person set on their chat with it
// stay, and that they still set them anew.
func TestChatSettings_StayWhenTheBotGoes(t *testing.T) {
	ctx := context.Background()
	c := newChatBots(t, "chatbotgone")
	org, pool := c.world.org.String(), c.world.pool
	helper := c.helper.String()
	registered := grn.New(c.world.org.Identifier, "bot", "registered-gone").String()
	personal := "grn:root/iam/bot/personal-gone"
	execSQL(t, pool, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, 'Reviewer', 'active', 'on_this_pc', 'Reads.', 1)`, registered, org, c.ada)
	execSQL(t, pool, `INSERT INTO personal_bots (grn, owner_grn, name) VALUES ($1, $2, 'Mine')`, personal, c.ada)
	c.say(t, c.ada, helper, "one")
	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Release", true)))
	for _, bot := range []string{registered, personal} {
		execSQL(t, pool, `INSERT INTO org_chat_settings (org_grn, owner_grn, conversation, name, archived)
			VALUES ($1, $2, $3, 'Release', true)`, org, c.ada, bot)
	}

	c.removeHelp()
	execSQL(t, pool, `DELETE FROM registered_bots WHERE grn = $1`, registered)
	execSQL(t, pool, `DELETE FROM personal_bots WHERE grn = $1`, personal)

	for _, bot := range []string{helper, registered, personal} {
		assert.Equal(t, 1, countRows(t, pool,
			`SELECT count(*) FROM org_chat_settings WHERE conversation = $1 AND (name = 'Release' OR name_sealed IS NOT NULL) AND archived`, bot), bot)
	}
	got, _ := c.of(t, c.ada)
	assert.Equal(t, "Release", got[helper].Name)
	assert.True(t, got[helper].Archived)

	require.NoError(t, c.store.SetSettings(ctx, c.world.org, c.ada, helper, set("Old release", false)))
	got, _ = c.of(t, c.ada)
	assert.Equal(t, "Old release", got[helper].Name)
	assert.False(t, got[helper].Archived)
}
