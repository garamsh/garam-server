package integration_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrecord"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	webhookpg "github.com/garamsh/garam-server/platform/internal/webhook/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// automation is an identifier as a PC draws one, that ends with last.
func automation(last string) string { return strings.Repeat("A", 26-len(last)) + last }

// hookWorld is a person with a personal bot on deskPC and a webhook to
// it.
type hookWorld struct {
	t     *testing.T
	pool  *pgxpool.Pool
	users *userpg.Store
	bots  *botrecordpg.Store
	docs  *documentpg.Store
	hooks *webhookpg.Store
	log   *lockedBuffer
	owner grn.GRN
	bot   grn.GRN
	hook  webhook.Webhook
}

const hookSecret = secret + " key"

func newHookWorld(t *testing.T, name string) hookWorld {
	t.Helper()
	w := hookWorld{t: t, pool: pool(t), log: &lockedBuffer{}}
	w.users, w.bots = userpg.New(w.pool), botrecordpg.New(w.pool)
	w.docs = documentpg.New(w.pool, yjsEngine(t), spaceKeys(t))
	w.hooks = webhookpg.New(w.pool, w.docs, slog.New(slog.NewJSONHandler(w.log, nil)))
	w.owner = createPerson(t, w.users, name)
	w.bot = w.declare(w.owner, "Reviewer", deskPC)
	w.hook = w.put(automation("A"))
	return w
}

func (w hookWorld) declare(owner grn.GRN, name, pc string) grn.GRN {
	w.t.Helper()
	b, _, err := botrecord.DeclarePersonal(context.Background(), w.bots, owner, botrecord.Declaration{Name: name, PC: pc})
	require.NoError(w.t, err)
	return b.GRN
}

func (w hookWorld) put(automation string) webhook.Webhook {
	w.t.Helper()
	hook, made, err := w.hooks.Put(context.Background(), w.owner, w.bot, automation, hookSecret)
	require.NoError(w.t, err)
	require.True(w.t, made)
	return hook
}

func sentTo(signature string) webhook.Delivery {
	return webhook.Delivery{Signature: []byte(signature), Event: "issues", Body: []byte(secret + " body of " + signature)}
}

func (w hookWorld) keep(signature string) error {
	w.t.Helper()
	return w.hooks.Keep(context.Background(), w.hook.ID, hookSecret, sentTo(signature))
}

func (w hookWorld) waiting() []webhook.Request {
	w.t.Helper()
	got, err := w.hooks.Waiting(context.Background(), w.owner, deskPC)
	require.NoError(w.t, err)
	return got
}

// rows counts the requests kept of the world's webhook, by whether they
// still say anything.
func (w hookWorld) rows() (held, forgotten int) {
	w.t.Helper()
	count := func(is string) int {
		return countRows(w.t, w.pool, `SELECT count(*) FROM webhook_requests WHERE webhook_id::text = $1 AND body_sealed IS `+is,
			w.id())
	}
	return count("NOT NULL"), count("NULL")
}

func (w hookWorld) id() string {
	w.t.Helper()
	var id string
	require.NoError(w.t, w.pool.QueryRow(context.Background(), `SELECT id::text FROM webhooks WHERE bot_grn = $1 AND automation = $2`,
		w.hook.Bot.String(), w.hook.Automation).Scan(&id))
	return id
}

func TestWebhook_APersonsAreTheirsAloneAndOfThePCOfTheirBot(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookowner")
	ben := createPerson(t, w.users, "hookben")
	bens := w.declare(ben, "Ben's", deskPC)
	require.NoError(t, w.keep("s1"))

	listed, err := w.hooks.List(ctx, w.owner, deskPC)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, w.hook, listed[0])
	other, err := w.hooks.List(ctx, w.owner, lapPC)
	require.NoError(t, err)
	assert.Empty(t, other, "another PC's list has none of it")

	_, _, err = w.hooks.Put(ctx, ben, w.bot, automation("A"), "x")
	require.ErrorIs(t, err, webhook.ErrBotNotFound, "another person makes none to the bot")
	theirs, made, err := w.hooks.Put(ctx, ben, bens, automation("A"), "x")
	require.NoError(t, err)
	assert.True(t, made, "an automation of the same identifier is the other person's own")
	assert.NotEqual(t, w.hook.ID, theirs.ID)

	require.NoError(t, w.hooks.Delete(ctx, ben, automation("A")))
	require.ErrorIs(t, w.hooks.ReplaceSecret(ctx, ben, automation("A"), "y"), webhook.ErrNotFound)
	waiting, err := w.hooks.Waiting(ctx, ben, deskPC)
	require.NoError(t, err)
	assert.Empty(t, waiting)
	require.NoError(t, w.hooks.Take(ctx, ben, w.waiting()[0].ID))
	require.Len(t, w.waiting(), 1, "none of it reached the first person's")

	require.NoError(t, w.hooks.Take(ctx, w.owner, w.waiting()[0].ID))
	assert.Empty(t, w.waiting())
	require.NoError(t, w.hooks.Delete(ctx, w.owner, automation("A")))
	require.NoError(t, w.hooks.Delete(ctx, w.owner, automation("A")), "one that is gone is deleted")
	_, err = w.hooks.Receiver(ctx, w.hook.ID)
	require.ErrorIs(t, err, webhook.ErrNotFound)
}

func TestWebhook_AnAutomationHasOneWhicheverBotItIsOf(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookmove")
	second := w.declare(w.owner, "Second", lapPC)

	moved, made, err := w.hooks.Put(ctx, w.owner, second, automation("A"), "not read")
	require.NoError(t, err)
	assert.False(t, made)
	assert.Equal(t, w.hook.ID, moved.ID, "the address stays")
	assert.Equal(t, second, moved.Bot)
	at, err := w.hooks.Receiver(ctx, w.hook.ID)
	require.NoError(t, err)
	assert.Equal(t, webhook.Receiver{Secret: hookSecret}, at, "and the secret")

	for i := range webhook.MaxWebhooks - 1 {
		w.put(automation(string(rune('B' + i))))
	}
	_, _, err = w.hooks.Put(ctx, w.owner, w.bot, automation("ZZ"), "x")
	require.ErrorIs(t, err, webhook.ErrTooMany)
	_, made, err = w.hooks.Put(ctx, w.owner, w.bot, automation("A"), "x")
	require.NoError(t, err)
	assert.False(t, made, "one that is there may change its bot at the bound")
}

func TestWebhook_IsStoredSealedAndAValueMovedElsewhereDoesNotOpen(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookseal")
	d := sentTo("s1")
	d.Event = strings.ReplaceAll(strings.ToLower(secret), " ", "_")
	require.NoError(t, w.hooks.Keep(ctx, w.hook.ID, hookSecret, d))

	got := w.waiting()
	require.Len(t, got, 1)
	assert.Equal(t, string(d.Body), got[0].Body)
	assert.Equal(t, d.Event, got[0].Event)
	assert.Equal(t, w.hook.Automation, got[0].Automation)
	assert.Empty(t, found(t, w.pool, secret), "no table holds a word of it")
	assert.Empty(t, found(t, w.pool, d.Event))

	require.NoError(t, w.keep("s2"))
	require.NoError(t, w.keep("s3"))
	// Another row of the column, and another column of the row.
	execSQL(t, w.pool, `UPDATE webhook_requests a SET body_sealed = b.body_sealed FROM webhook_requests b WHERE a.signature = 's1' AND b.signature = 's2'`)
	execSQL(t, w.pool, `UPDATE webhook_requests SET body_sealed = event_sealed WHERE signature = 's2'`)
	got = w.waiting()
	require.Len(t, got, 1, "neither opens, and neither holds up the next")
	assert.Equal(t, string(sentTo("s3").Body), got[0].Body)
	held, emptied := w.rows()
	assert.Equal(t, []int{1, 2}, []int{held, emptied})
	assert.NotContains(t, w.log.String(), secret)
	assert.NotContains(t, w.log.String(), w.id(), "no log names the webhook")

	execSQL(t, w.pool, `UPDATE webhooks SET secret_sealed = (SELECT body_sealed FROM webhook_requests WHERE signature = 's3') WHERE id::text = $1`, w.id())
	_, err := w.hooks.Receiver(ctx, w.hook.ID)
	require.ErrorIs(t, err, webhook.ErrUnopened)
	assert.NotContains(t, err.Error(), w.id())
}

func TestWebhook_WithoutTheKeyNothingIsKept(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookkeyless")
	root := &watchedRoot{Root: fileRoot(t)}
	root.down.Store(true)
	down := webhookpg.New(w.pool, documentpg.New(w.pool, yjsEngine(t), seal.NewKeyring(root)), slog.New(slog.DiscardHandler))

	_, _, err := down.Put(ctx, w.owner, w.bot, automation("B"), "x")
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(down.ReplaceSecret(ctx, w.owner, automation("A"), "x")))
	require.NoError(t, w.keep("s0"))
	_, err = down.Waiting(ctx, w.owner, deskPC)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
	require.Len(t, w.waiting(), 1, "what waited is there when the key is again")
	_, err = down.Receiver(ctx, w.hook.ID)
	require.ErrorIs(t, err, webhook.ErrUnopened)
	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(down.Keep(ctx, w.hook.ID, hookSecret, sentTo("s1"))))

	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM webhooks WHERE bot_grn = $1`, w.bot.String()))
	require.NoError(t, w.keep("s1"), "with the key it is")
}

func TestWebhook_ARotatedKeySealsItAgainAndUnsealingLeavesItSealed(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookrotate")
	require.NoError(t, w.keep("taken"))
	require.NoError(t, w.hooks.Take(ctx, w.owner, w.waiting()[0].ID))
	require.NoError(t, w.keep("s1"))
	versions := func() (out []sealpg.SpaceKey) {
		all, err := w.docs.SpaceKeys(ctx)
		require.NoError(t, err)
		for _, k := range all {
			if k.Owner == w.owner.String() {
				out = append(out, k)
			}
		}
		return out
	}
	under := func(table, join string, version int) int {
		return countRows(t, w.pool, `SELECT count(*) FROM `+table+` t `+join+` WHERE w.bot_grn = $1 AND t.key_version = $2`, w.bot.String(), version)
	}
	hooks := func(v int) int { return under("webhooks", "JOIN webhooks w ON w.id = t.id", v) }
	requests := func(v int) int { return under("webhook_requests", "JOIN webhooks w ON w.id = t.webhook_id", v) }

	require.Len(t, versions(), 1)
	_, err := w.docs.Rotate(ctx, versions()[0])
	require.NoError(t, err)
	require.Len(t, w.waiting(), 1, "the old version reads")
	require.Equal(t, []int{1, 2}, []int{hooks(1), requests(1)})

	execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE owner_grn = $1`, w.owner.String())
	require.NoError(t, w.docs.Seal(ctx))
	assert.Equal(t, []int{1, 2}, []int{hooks(2), requests(2)}, "the sealing moves them, one that says nothing any more among them")
	require.Len(t, versions(), 2, "the pass that moved a row keeps the version")

	check := func(when string) {
		t.Helper()
		at, err := w.hooks.Receiver(ctx, w.hook.ID)
		require.NoError(t, err)
		assert.Equal(t, hookSecret, at.Secret, when)
		require.Len(t, w.waiting(), 1)
		assert.Equal(t, string(sentTo("s1").Body), w.waiting()[0].Body, when)
		assert.Equal(t, "issues", w.waiting()[0].Event, when)
	}
	check("after the sealing")
	require.NoError(t, w.docs.Unseal(ctx))
	assert.Empty(t, found(t, w.pool, secret), "it is never in plaintext")
	check("after the unsealing")
}

// A version of the key stays while a row that no pass can move is under
// it.
func TestWebhook_AnOldKeyStaysWhileARowIsUnderIt(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookretire")
	var latest sealpg.SpaceKey
	all, err := w.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range all {
		if k.Owner == w.owner.String() {
			latest = k
		}
	}
	_, err = w.docs.Rotate(ctx, latest)
	require.NoError(t, err)
	execSQL(t, w.pool, `UPDATE webhooks SET secret_sealed = secret_sealed || '\x00' WHERE id::text = $1`, w.id())
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(w.log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })

	for range 2 {
		require.NoError(t, documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Seal(ctx))
		execSQL(t, w.pool, `UPDATE cowork_space_keys SET emptied_at = emptied_at - interval '11 minutes' WHERE owner_grn = $1`, w.owner.String())
	}

	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM cowork_space_keys WHERE owner_grn = $1`, w.owner.String()))
	assert.Contains(t, w.log.String(), "a sealed row does not open")
	assert.NotContains(t, w.log.String(), w.id(), "the log does not name the webhook")
}

func TestWebhook_ANewSecretTakesTheRequestsWithIt(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hooksecret")
	require.NoError(t, w.keep("s1"))
	require.NoError(t, w.hooks.Take(ctx, w.owner, w.waiting()[0].ID))
	require.NoError(t, w.keep("s2"))
	held, forgotten := w.rows()
	require.Equal(t, []int{1, 1}, []int{held, forgotten})

	require.NoError(t, w.hooks.ReplaceSecret(ctx, w.owner, automation("A"), "next"))

	held, forgotten = w.rows()
	assert.Equal(t, []int{0, 0}, []int{held, forgotten})
	require.ErrorIs(t, w.keep("s3"), webhook.ErrNotFound, "one checked against the secret before is not kept")
	require.NoError(t, w.hooks.Keep(ctx, w.hook.ID, "next", sentTo("s1")), "a body of before is taken anew")
}

func TestWebhook_GoesWithItsBotAndItsPerson(t *testing.T) {
	ctx := context.Background()
	for name, gone := range map[string]func(w hookWorld) error{
		"bot":    func(w hookWorld) error { return w.bots.DeletePersonal(ctx, w.owner, w.bot, deskPC) },
		"person": func(w hookWorld) error { return w.users.Delete(ctx, w.owner) },
	} {
		w := newHookWorld(t, "hookgone"+name)
		require.NoError(t, w.keep("s1"))
		id := w.id()
		rows := func() int {
			return countRows(t, w.pool, `SELECT (SELECT count(*) FROM webhooks WHERE id::text = $1) + (SELECT count(*) FROM webhook_requests WHERE webhook_id::text = $1)`, id)
		}
		require.Equal(t, 2, rows())

		require.NoError(t, gone(w))

		assert.Zero(t, rows(), name)
	}
}

func TestWebhook_ASignatureIsTakenOnceAlsoWhenItsRequestIsForgotten(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookonce")
	errs := make([]error, 8)
	var wait sync.WaitGroup
	for i := range errs {
		wait.Go(func() { errs[i] = w.hooks.Keep(ctx, w.hook.ID, hookSecret, sentTo("s1")) })
	}
	wait.Wait()
	require.NoError(t, errors.Join(errs...))
	held, forgotten := w.rows()
	require.Equal(t, []int{1, 0}, []int{held, forgotten})

	age := func(d string) {
		execSQL(t, w.pool, `UPDATE webhook_requests SET received_at = now() - $1::interval WHERE webhook_id::text = $2`, d, w.id())
		require.NoError(t, w.hooks.Forget(ctx))
	}
	age("6 days 23 hours")
	require.Len(t, w.waiting(), 1)
	age("7 days 1 minute")
	assert.Empty(t, w.waiting())
	require.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM webhook_requests WHERE webhook_id::text = $1 AND event_sealed IS NOT NULL`, w.id()))

	require.NoError(t, w.keep("s1"))
	held, forgotten = w.rows()
	assert.Equal(t, []int{0, 1}, []int{held, forgotten})
}

func TestWebhook_TakesNoMoreThanItsLimitsHoweverManyComeAtOnce(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hooklimit")
	errs := make([]error, 30)
	var wait sync.WaitGroup
	for i := range errs {
		wait.Go(func() { errs[i] = w.hooks.Keep(ctx, w.hook.ID, hookSecret, sentTo(fmt.Sprint("s", i))) })
	}
	wait.Wait()
	refused := 0
	for _, err := range errs {
		var full *webhook.Full
		if errors.As(err, &full) {
			refused++
			assert.Equal(t, time.Minute, full.Retry)
			continue
		}
		require.NoError(t, err)
	}
	assert.Equal(t, 10, refused)
	held, _ := w.rows()
	assert.Equal(t, webhook.MaxWaiting, held)

	first := w.waiting()[0]
	require.NoError(t, w.hooks.Take(ctx, w.owner, first.ID))
	require.NoError(t, w.keep("later"), "one the PC took leaves room")
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM webhook_requests WHERE id::text = $1`, first.ID))

	// The day counts every webhook of the person.
	second := w.put(automation("B"))
	execSQL(t, w.pool, `INSERT INTO webhook_requests (id, webhook_id, signature, received_at, key_version, cut)
		SELECT gen_random_uuid(), $1::uuid, convert_to('day ' || n, 'UTF8'), now() - interval '23 hours', 1, false FROM generate_series(1, $2::int) n`,
		w.id(), webhook.MaxInDay-webhook.MaxWaiting-1)
	var full *webhook.Full
	require.ErrorAs(t, w.hooks.Keep(ctx, second.ID, hookSecret, sentTo("d")), &full)
	assert.InDelta(t, time.Hour.Seconds(), full.Retry.Seconds(), 5)
	execSQL(t, w.pool, `UPDATE webhook_requests SET received_at = received_at - interval '2 hours' WHERE webhook_id::text = $1 AND signature = 'day 1'`, w.id())
	require.NoError(t, w.hooks.Keep(ctx, second.ID, hookSecret, sentTo("d")))
}

func TestWebhook_TakesNothingWhereItsBotIsOffOrItsPersonLeaves(t *testing.T) {
	ctx := context.Background()
	w := newHookWorld(t, "hookclosed")
	closed := func() bool {
		at, err := w.hooks.Receiver(ctx, w.hook.ID)
		require.NoError(t, err)
		return at.Closed
	}
	require.False(t, closed())

	_, err := w.bots.SwitchPersonal(ctx, w.owner, w.bot, true)
	require.NoError(t, err)
	assert.True(t, closed())
	require.ErrorIs(t, w.keep("s1"), webhook.ErrNotFound)

	_, err = w.bots.SwitchPersonal(ctx, w.owner, w.bot, false)
	require.NoError(t, err)
	require.False(t, closed())
	require.NoError(t, w.keep("s1"))
	execSQL(t, w.pool, `UPDATE users SET deletion_requested_at = now(), deletion_due_at = now() + interval '7 days' WHERE grn = $1`, w.owner.String())
	assert.True(t, closed())
	require.ErrorIs(t, w.keep("s2"), webhook.ErrNotFound)
}
