package integration_test

import (
	"bytes"
	"context"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// sealedChat is a chat of a person with a bot placed on a cluster, and
// the store that seals and unseals its rows.
type sealedChat struct {
	registrationWorld
	t     *testing.T
	chats *chatpg.Store
	docs  *documentpg.Store
	bot   grn.GRN
	ada   string
}

func newSealedChat(t *testing.T, name string) sealedChat {
	t.Helper()
	w := sealedChat{registrationWorld: newRegistrationWorld(t, name), t: t}
	w.docs = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.chats = chatpg.New(w.pool, w.docs)
	w.bot = placeClusterBot(t, w.registrationWorld, "decl-"+name)
	w.ada = w.owner.String()
	return w
}

// says posts body from the person, or from the bot, in answer to the
// message repliedTo, and answers its identifier.
func (w sealedChat) says(byBot bool, body, repliedTo string) string {
	w.t.Helper()
	from, to := w.ada, w.bot.String()
	if byBot {
		from, to = to, from
	}
	m, err := w.chats.Post(context.Background(), w.org, from, false, chat.Draft{To: to, Body: body, RepliedTo: repliedTo})
	require.NoError(w.t, err)
	return m.ID
}

func (w sealedChat) read() []chat.Message {
	w.t.Helper()
	return conversation(w.t, w.registrationWorld, w.chats, w.ada, w.bot.String())
}

func (w sealedChat) claims(store *chatpg.Store) (chat.Turn, error) {
	return store.ClaimTurn(context.Background(), w.bot, "key-1")
}

// bodies are the messages as their rows hold them, by identifier.
func (w sealedChat) bodies() map[string]string {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT id::text, body FROM org_messages WHERE org_grn = $1`, w.org.String())
	require.NoError(w.t, err)
	out := map[string]string{}
	var id, body string
	_, err = pgx.ForEachRow(rows, []any{&id, &body}, func() error { out[id] = body; return nil })
	require.NoError(w.t, err)
	return out
}

// TestChatSealing_AMixOfPlainAndSealedRowsReadsAsOne reads a chat whose
// rows are plaintext, sealed and both, each quoting the other: every
// message, quote and cut is the same in each state, and the plaintext
// comes back to the byte.
func TestChatSealing_AMixOfPlainAndSealedRowsReadsAsOne(t *testing.T) {
	ctx := context.Background()
	w := newSealedChat(t, "chatmix")
	long := strings.Repeat("가나다 🙂e\u0301 ", 40)
	asked := w.says(true, long, "")
	first := w.says(false, "again?", asked)
	last := first
	for range 40 {
		last = w.says(false, "again?", last)
	}
	other := w.says(false, "and this", last)
	require.NoError(t, w.docs.Unseal(ctx))
	plain := w.bodies()
	require.Equal(t, long, plain[asked])
	var cut string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT left(body, 200) FROM org_messages WHERE id = $1`, asked).Scan(&cut))

	holds := func(state string) []chat.Message {
		t.Helper()
		got := w.read()
		by := map[string]chat.Message{}
		for _, m := range got {
			require.Equal(t, plain[m.ID], m.Body, state)
			by[m.ID] = m
		}
		assert.Equal(t, &chat.Quote{Sender: w.bot.String(), Body: cut}, by[first].Quoted, state)
		assert.Equal(t, &chat.Quote{
			Sender: w.ada, Body: "again?", Again: true, Quoted: &chat.Said{Sender: w.bot.String(), Body: cut},
		}, by[last].Quoted, "%s: the bot's message is behind all forty", state)
		assert.Equal(t, &chat.Quote{Sender: w.ada, Body: "again?"}, by[other].Quoted, state)
		return got
	}
	was := holds("plaintext")
	// Every other message goes under the key, so a row of each form
	// quotes one of the other.
	execSQL(t, w.pool, `CREATE TABLE chat_kept AS SELECT id, body FROM org_messages`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP TABLE IF EXISTS chat_kept`) })
	require.NoError(t, w.docs.Seal(ctx))
	assert.Zero(t, underVersion(t, w.pool, "org_messages", 0))
	assert.Equal(t, was, holds("sealed"))
	execSQL(t, w.pool, `UPDATE org_messages m SET body = k.body, body_sealed = NULL, key_version = 0
		FROM chat_kept k WHERE k.id = m.id AND m.seq % 2 = 0`)
	require.Positive(t, underVersion(t, w.pool, "org_messages", 0))
	require.Positive(t, underVersion(t, w.pool, "org_messages", 1))
	assert.Equal(t, was, holds("a mix"))

	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now() WHERE message_id NOT IN ($1, $2)`, first, last)
	turn, err := w.claims(w.chats)
	require.NoError(t, err)
	assert.Equal(t, &chat.Quote{Sender: w.bot.String(), Body: long}, turn.Quoted, "a turn quotes the whole")
	require.NoError(t, w.chats.CompleteTurn(ctx, w.bot, turn.Cursor))
	turn, err = w.claims(w.chats)
	require.NoError(t, err)
	assert.Equal(t, last, turn.Message)
	assert.Equal(t, &chat.Quote{Sender: w.bot.String(), Body: long}, turn.Quoted, "and what is behind one said again")

	require.NoError(t, w.docs.Unseal(ctx))
	back := w.bodies()
	for id, body := range plain {
		assert.Equal(t, body, back[id])
	}
}

// TestChatSealing_OneThatDoesNotOpenHoldsBackNoOther damages a message
// and a name: the rest of the chat is read, the turn of the damaged one
// is ended with a notice, and the turn after it is handed out, without
// the quote that does not open.
func TestChatSealing_OneThatDoesNotOpenHoldsBackNoOther(t *testing.T) {
	ctx := context.Background()
	w := newSealedChat(t, "chatbroken")
	broken := w.says(false, "broken", "")
	next := w.says(false, "next", broken)
	name := "Release"
	require.NoError(t, w.chats.SetSettings(ctx, w.org, w.ada, w.bot.String(), chat.Settings{Name: &name}))
	execSQL(t, w.pool, `UPDATE org_messages SET body_sealed = set_byte(body_sealed, 20, get_byte(body_sealed, 20) # 1) WHERE id = $1`, broken)

	got := w.read()
	require.Len(t, got, 2)
	assert.Empty(t, got[0].Body)
	assert.Equal(t, broken, got[0].ID)
	assert.Equal(t, "next", got[1].Body)
	assert.Nil(t, got[1].Quoted)
	assert.Equal(t, broken, got[1].RepliedTo)

	turn, err := w.claims(w.chats)
	require.NoError(t, err)
	assert.Equal(t, next, turn.Message)
	assert.Equal(t, "next", turn.Body)
	assert.Nil(t, turn.Quoted)
	got = w.read()
	require.Len(t, got, 3)
	assert.Equal(t, chat.NoticeUnanswered, got[2].Body)
	assert.Equal(t, broken, got[2].RepliedTo)
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_turns WHERE message_id = $1 AND completed_at IS NULL`, broken))

	// A name moved to another chat's row does not open there.
	other := registerBotRow(t, w.registrationWorld, "other")
	_, err = w.chats.Post(ctx, w.org, w.ada, false, chat.Draft{To: other, Body: "hello"})
	require.NoError(t, err)
	require.NoError(t, w.chats.SetSettings(ctx, w.org, w.ada, other, chat.Settings{Name: &name}))
	execSQL(t, w.pool, `UPDATE org_chat_settings s SET name_sealed = o.name_sealed FROM org_chat_settings o WHERE s.conversation = $1 AND o.conversation = $2`,
		other, w.bot.String())
	page, err := w.chats.Conversations(ctx, w.org, w.ada, firstChatPage)
	require.NoError(t, err)
	require.Len(t, page.Conversations, 2)
	assert.Empty(t, page.Conversations[0].Name)
	assert.Equal(t, "hello", page.Conversations[0].Last.Body)
	assert.Equal(t, name, page.Conversations[1].Name)
}

// registerBotRow registers a bot named name with the organization of w.
func registerBotRow(t *testing.T, w registrationWorld, name string) string {
	t.Helper()
	bot := grn.New(w.org.Identifier, "bot", name).String()
	execSQL(t, w.pool, `INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_version)
		VALUES ($1, $2, $3, $4, 'active', 'on_this_pc', 'Reads.', 1)`, bot, w.org.String(), w.owner.String(), name)
	return bot
}

// TestChatSealing_WithoutItsKeyNothingIsStoredAndATurnWaits takes the
// root key away from a process that has not opened the organization's
// key. What needs the key answers unavailable and leaves every row and
// the turn's attempts as they were, what needs none goes on, and once
// the key is back so does the turn.
func TestChatSealing_WithoutItsKeyNothingIsStoredAndATurnWaits(t *testing.T) {
	ctx := context.Background()
	w := newSealedChat(t, "chatoutage")
	asked := w.says(false, "ping", "")
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	closed := chatpg.New(w.pool, sealpg.NewKeySpace(w.pool, seal.NewKeyring(root)))
	bot := w.bot.String()
	answered := w.says(false, "earlier", "")
	var turn string
	require.NoError(t, w.pool.QueryRow(ctx, `UPDATE bot_chat_turns SET attempts = 1 WHERE message_id = $1 RETURNING id::text`, answered).Scan(&turn))

	name, away := secret, true
	for what, call := range map[string]func() error{
		"post": func() error {
			_, err := closed.Post(ctx, w.org, w.ada, false, chat.Draft{To: bot, Body: secret})
			return err
		},
		"read": func() error {
			_, err := closed.Messages(ctx, w.org, w.ada, bot, false, firstChatPage)
			return err
		},
		"list":  func() error { _, err := closed.Conversations(ctx, w.org, w.ada, firstChatPage); return err },
		"name":  func() error { return closed.SetSettings(ctx, w.org, w.ada, bot, chat.Settings{Name: &name}) },
		"claim": func() error { _, err := w.claims(closed); return err },
		"reply": func() error {
			_, _, err := closed.ReplyTurn(ctx, w.bot, turn, "", chat.Answer{Body: secret})
			return err
		},
		"refuse": func() error { return closed.RefuseTurn(ctx, w.bot, turn) },
	} {
		err := call()
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%s: %v", what, err)
	}
	assert.Len(t, w.bodies(), 2, "nothing was stored")
	assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_chat_settings WHERE org_grn = $1`, w.org.String()))
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_turns WHERE message_id = $1 AND attempts = 0 AND claim_id IS NULL AND completed_at IS NULL`, asked),
		"the turn spent no attempt")
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_turns WHERE id = $1::uuid AND completed_at IS NULL AND reply_id IS NULL`, turn))

	require.NoError(t, closed.SetSettings(ctx, w.org, w.ada, bot, chat.Settings{Archived: &away}), "to archive asks for no key")
	require.NoError(t, closed.Read(ctx, w.org, w.ada, bot, false, asked))

	root.down.Store(false)
	var got chat.Turn
	require.Eventually(t, func() bool {
		var err error
		got, err = w.claims(closed)
		return err == nil
	}, 15*time.Second, 200*time.Millisecond)
	assert.Equal(t, asked, got.Message)
	assert.Equal(t, 1, got.Attempt)

	root.down.Store(true)
	require.NoError(t, chatpg.New(w.pool, sealpg.NewKeySpace(w.pool, seal.NewKeyring(root))).Delete(ctx, w.org, w.ada, bot),
		"and neither does the deletion")
	assert.Empty(t, w.bodies())
}

// TestChatSealing_AnotherRootKeyEndsNoTurn names the wrong root key, as
// a deployment's settings may: it opens no message, which is not to say
// that one is damaged, so every turn waits for a process with the right
// one.
func TestChatSealing_AnotherRootKeyEndsNoTurn(t *testing.T) {
	ctx := context.Background()
	w := newSealedChat(t, "chatwrongkey")
	w.says(false, "ping", "")
	w.says(false, "ping again", "")
	wrong, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{8}, ca.KeySize))
	require.NoError(t, err)
	store := chatpg.New(w.pool, sealpg.NewKeySpace(w.pool, seal.NewKeyring(seal.NewFileRoot(wrong))))
	for range 3 {
		_, err := chat.PollTurn(ctx, store, w.bot, "key-1", "", 0, time.Millisecond, admitAll)
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	}
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM bot_chat_turns
		WHERE bot_grn = $1 AND attempts = 0 AND completed_at IS NULL AND reply_id IS NULL`, w.bot.String()))
	turn, err := w.claims(w.chats)
	require.NoError(t, err)
	assert.Equal(t, "ping", turn.Body)
	assert.Equal(t, 1, turn.Attempt)
}

// TestChatSealing_AnOrphanWithoutItsKeyHoldsBackNoOther sweeps the turns
// of two bots that went, of two organizations, while the key of the one
// asked first opens nothing: the other's is ended, and the first's is
// once its key opens.
func TestChatSealing_AnOrphanWithoutItsKeyHoldsBackNoOther(t *testing.T) {
	ctx := context.Background()
	first := newSealedChat(t, "orphanfirst")
	second := first
	second.org = grnOf("org", "orphansecond")
	require.NoError(t, first.orgs.CreateOrg(ctx, org.NewOrganization(second.org, "orphansecond")))
	require.NoError(t, first.orgs.AddMember(ctx, org.NewMembership(second.org, first.owner, org.RoleMember)))
	second.bot = placeClusterBot(t, second.registrationWorld, "decl-orphansecond")
	for _, w := range []sealedChat{first, second} {
		w.says(false, "ping", "")
		execSQL(t, w.pool, `UPDATE bot_declarations SET tombstoned = true, object = NULL WHERE id = $1`, w.bot.Identifier)
	}
	open := func(w sealedChat) int {
		return countRows(t, w.pool, `SELECT count(*) FROM bot_chat_turns WHERE bot_grn = $1 AND completed_at IS NULL`, w.bot.String())
	}
	var good string
	require.NoError(t, first.pool.QueryRow(ctx, `SELECT wrapped FROM cowork_space_keys WHERE owner_grn = $1`, first.org.String()).Scan(&good))
	const swap = `UPDATE cowork_space_keys SET wrapped = $1 WHERE owner_grn = $2`
	execSQL(t, first.pool, swap, good[:len(good)-8]+"AAAAAAA=", first.org.String())

	store := chatpg.New(first.pool, keySpace(t, first.pool))
	assert.Error(t, store.EndOrphanedTurns(ctx), "the one left is told of")
	assert.Equal(t, 1, open(first))
	assert.Zero(t, open(second))

	execSQL(t, first.pool, swap, good, first.org.String())
	require.NoError(t, chatpg.New(first.pool, keySpace(t, first.pool)).EndOrphanedTurns(ctx))
	assert.Zero(t, open(first))
}

// TestChatSealing_MeetsNoEmptyTextAndNoDeadlockBesideThePass rotates
// the key and seals, while the chat is posted to, read, named, handed
// out, answered and deleted.
func TestChatSealing_MeetsNoEmptyTextAndNoDeadlockBesideThePass(t *testing.T) {
	ctx := context.Background()
	w := newSealedChat(t, "chatbeside")
	// The chat deleted is of a bot with no turns: a deletion and a reply
	// to a turn posted meanwhile can meet one of their own (Store.Delete).
	other, gone := registerBotRow(t, w.registrationWorld, "beside"), registerBotRow(t, w.registrationWorld, "gone")
	execSQL(t, w.pool, `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body)
		SELECT $1, $2, $3, false, 'old ' || n FROM generate_series(1, 300) n`, w.org.String(), w.ada, other)
	stop, done := make(chan struct{}), sync.WaitGroup{}
	again := func(what string, do func() error) {
		done.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := do(); err != nil && !errorx.IsKind(err, errorx.KindNotFound) && !errorx.IsKind(err, errorx.KindFailedPrecondition) {
					t.Errorf("%s beside the sealing: %v", what, err)
					return
				}
			}
		})
	}
	name := "Named"
	again("a post", func() error {
		_, err := w.chats.Post(ctx, w.org, w.ada, false, chat.Draft{To: []string{other, gone, w.bot.String()}[rand.IntN(3)], Body: "new"})
		return err
	})
	again("a read", func() error {
		page, err := w.chats.Messages(ctx, w.org, w.ada, other, false, firstChatPage)
		for _, m := range page.Messages {
			assert.NotEmpty(t, m.Body)
		}
		return err
	})
	again("a list", func() error {
		page, err := w.chats.Conversations(ctx, w.org, w.ada, firstChatPage)
		for _, c := range page.Conversations {
			assert.NotEmpty(t, c.Last.Body)
		}
		return err
	})
	again("a name", func() error { return w.chats.SetSettings(ctx, w.org, w.ada, other, chat.Settings{Name: &name}) })
	again("a turn", func() error {
		turn, err := w.claims(w.chats)
		if err != nil {
			return err
		}
		assert.Equal(t, "new", turn.Body)
		if _, _, err := w.chats.ReplyTurn(ctx, w.bot, turn.ID, "", chat.Answer{Body: "answer"}); err != nil {
			return err
		}
		return w.chats.CompleteTurn(ctx, w.bot, turn.Cursor)
	})
	again("a deletion", func() error {
		time.Sleep(20 * time.Millisecond)
		return w.chats.Delete(ctx, w.org, w.ada, gone)
	})
	for range 8 {
		keys, err := w.docs.SpaceKeys(ctx)
		require.NoError(t, err)
		for _, k := range keys {
			if k.Owner == w.org.String() && k.Latest {
				_, err = w.docs.Rotate(ctx, k)
				require.NoError(t, err)
			}
		}
		require.NoError(t, w.docs.Seal(ctx))
	}
	close(stop)
	done.Wait()
	require.NoError(t, w.docs.Seal(ctx))
	assert.Zero(t, underVersion(t, w.pool, "org_messages", 0))
	assert.Equal(t, 300, countRows(t, w.pool, `SELECT count(*) FROM org_messages WHERE recipient_grn = $1 AND body_sealed IS NOT NULL AND octet_length(body_sealed) BETWEEN 38 AND 40`, other))
}
